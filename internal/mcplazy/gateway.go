package mcplazy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/discovery"
)

// IdleTimeout ends a server that has not been called for this long.
const IdleTimeout = 10 * time.Minute

// Settings is what the user chose. It is read per launch, so a change applies
// to the next pane without restarting anything.
type Settings struct {
	// AlwaysEager switches the package off: Claude Code starts every server.
	AlwaysEager bool
	// Eager names servers Claude Code should go on starting by itself.
	Eager []string
}

// Options configures a Gateway.
type Options struct {
	// Dir holds the tool lists and the panes' config files.
	Dir string
	// Settings supplies the user's choice. Nil means the defaults.
	Settings func() Settings
}

// Gateway serves the MCP endpoints of every pane this process owns. It lives
// where the sessions live: in mtuid in daemon mode, else in the window.
type Gateway struct {
	settings func() Settings
	dir      string
	store    *store
	idle     time.Duration
	paths    func(env []string) claudePaths // replaced in tests

	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	ln     net.Listener
	host   string // "127.0.0.1:port", the only Host header accepted
	panes  map[string]*pane
	tokens map[[sha256.Size]byte]*pane
	closed bool
}

// pane is one launch of Claude Code: its own token, its own servers.
type pane struct {
	gw      *Gateway
	key     string
	cfgFile string
	digest  [sha256.Size]byte
	servers map[string]*server

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup // running starts
}

// DefaultDir is where the gateway keeps its files.
func DefaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".multiterminal", "mcp-lazy")
}

// New returns a gateway. It binds its port with the first pane that needs it.
func New(opts Options) *Gateway {
	if opts.Settings == nil {
		opts.Settings = func() Settings { return Settings{} }
	}
	g := &Gateway{
		settings: opts.Settings, dir: opts.Dir, idle: IdleTimeout, paths: defaultPaths,
		store:  newStore(filepath.Join(opts.Dir, "tools")),
		panes:  map[string]*pane{},
		tokens: map[[sha256.Size]byte]*pane{},
	}
	g.ctx, g.cancel = context.WithCancel(context.Background())
	return g
}

// listen binds the port once. The caller holds g.mu.
func (g *Gateway) listenLocked() error {
	if g.closed {
		return errPaneClosed
	}
	if g.ln != nil {
		return nil
	}
	// Port 0: a fixed one is machine-wide and would let another account's
	// MTUI answer (see CLAUDE.md, Local Listeners).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	g.ln, g.host = ln, ln.Addr().String()
	srv := &http.Server{Handler: g, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	g.sweep()
	log.Printf("[mcp-lazy] endpoint on %s", g.host)
	return nil
}

func (g *Gateway) paneDir() string { return filepath.Join(g.dir, "panes") }

// sweep removes the config files of processes that are gone. A crash leaves
// them behind, and one written for a profile holds the remote servers' keys.
func (g *Gateway) sweep() {
	entries, _ := os.ReadDir(g.paneDir())
	for _, e := range entries {
		pid, _, _ := strings.Cut(e.Name(), "-")
		if n, err := strconv.Atoi(pid); err == nil && !discovery.ProcessAlive(n) {
			_ = os.Remove(filepath.Join(g.paneDir(), e.Name()))
		}
	}
}

// register creates a pane for servers and writes its config file. other holds
// entries copied into that file as they are.
func (g *Gateway) register(key, dir string, env []string, servers []Server, other rawServers) (*pane, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(secret[:])
	p := &pane{gw: g, key: key, digest: sha256.Sum256([]byte(token)), servers: map[string]*server{}}
	p.ctx, p.cancel = context.WithCancel(g.ctx)

	g.mu.Lock()
	if err := g.listenLocked(); err != nil {
		g.mu.Unlock()
		return nil, err
	}
	host := g.host
	g.mu.Unlock()

	entries := map[string]any{}
	for name, raw := range other {
		entries[name] = raw
	}
	for _, s := range servers {
		cmd := s.resolve(dir, env)
		p.servers[s.Name] = &server{
			pane: p, name: s.Name, key: s.cacheKey(cmd), cmd: cmd, idle: g.idle,
			ownTimeout: len(s.Def.Timeout) > 0,
			initParams: defaultInit,
		}
		entries[s.Name] = endpointEntry(host, token, s, env)
	}
	p.cfgFile = filepath.Join(g.paneDir(), fmt.Sprintf("%d-%s-%s.json", os.Getpid(), key, token[:8]))
	if err := writePrivate(p.cfgFile, map[string]any{"mcpServers": entries}); err != nil {
		return nil, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		_ = os.Remove(p.cfgFile)
		return nil, errPaneClosed
	}
	g.panes[key], g.tokens[p.digest] = p, p
	return p, nil
}

// Release ends every server of a pane and forgets it. It returns once the
// processes are gone, and does nothing for a pane it does not know.
func (g *Gateway) Release(key string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	p := g.panes[key]
	if p != nil {
		delete(g.panes, key)
		delete(g.tokens, p.digest)
	}
	g.mu.Unlock()
	if p != nil {
		p.close()
	}
}

func (p *pane) close() {
	p.cancel()
	var wg sync.WaitGroup
	for _, s := range p.servers {
		wg.Go(s.close)
	}
	wg.Wait()
	p.wg.Wait()
	_ = os.Remove(p.cfgFile)
}

// Close ends every pane's servers and the endpoint.
func (g *Gateway) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.closed = true
	keys := make([]string, 0, len(g.panes))
	for k := range g.panes {
		keys = append(keys, k)
	}
	ln := g.ln
	g.mu.Unlock()
	g.cancel()
	var wg sync.WaitGroup
	for _, k := range keys {
		wg.Go(func() { g.Release(k) })
	}
	wg.Wait()
	g.store.wg.Wait() // ended with their last pane
	if ln != nil {
		_ = ln.Close()
	}
}

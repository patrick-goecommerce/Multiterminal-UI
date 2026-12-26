package mcplazy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"
)

// startTimeout is how long a server may take until it answers. Claude Code
// gives a stdio server 30 seconds; the first "npx -y" of a package downloads
// it, and here nobody is waiting at a start screen.
const startTimeout = 2 * time.Minute

var errPaneClosed = errors.New("das Terminal wurde geschlossen")

// server is one pane's use of one MCP server: at most one process, started by
// the first call and ended after a quiet time.
type server struct {
	pane *pane
	name string
	key  string // catalog key
	cmd  command
	idle time.Duration
	// ownTimeout says the user set a time limit for this server. Claude Code
	// enforces it, so the silence limit here stays out of the way.
	ownTimeout bool

	mu       sync.Mutex
	c        *conn
	starting *startOp
	inflight int
	pinned   bool // a resource subscription only lives as long as the process
	timer    *time.Timer
	closed   bool
	// initParams is what the client introduced itself with; the server gets
	// exactly that, so it sees the capabilities the client really has.
	initParams json.RawMessage
	logLevel   json.RawMessage
	streams    []*stream // open answers and listeners, newest last
}

type startOp struct {
	done chan struct{}
	c    *conn
	err  error
}

// acquire returns the running server, starting it if needed, and holds off the
// idle stop until release.
func (s *server) acquire(ctx context.Context) (*conn, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errPaneClosed
	}
	s.inflight++
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.c != nil && s.c.alive() {
		c := s.c
		s.mu.Unlock()
		return c, nil
	}
	op := s.starting
	if op == nil {
		op = &startOp{done: make(chan struct{})}
		s.starting = op
		s.pane.wg.Add(1)
		go s.start(op)
	}
	s.mu.Unlock()

	select {
	case <-op.done:
	case <-ctx.Done():
		op = &startOp{err: ctx.Err()}
	}
	if op.err != nil {
		s.release()
		return nil, op.err
	}
	return op.c, nil
}

func (s *server) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inflight--
	s.armLocked()
}

// armLocked starts the idle countdown if nothing is using the server.
func (s *server) armLocked() {
	if s.inflight > 0 || s.c == nil || s.pinned || s.closed {
		return
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	c := s.c
	s.timer = time.AfterFunc(s.idle, func() { s.stopIdle(c) })
}

func (s *server) stopIdle(c *conn) {
	s.mu.Lock()
	if s.c != c || s.inflight > 0 || s.pinned {
		s.mu.Unlock()
		return
	}
	s.c = nil
	s.mu.Unlock()
	log.Printf("[mcp-lazy] %s: %q idle for %s, stopping", s.pane.key, s.name, s.idle)
	c.close()
}

// start runs detached from the call that asked for it: a caller that gives up
// must not take down the start another one is waiting for.
func (s *server) start(op *startOp) {
	defer s.pane.wg.Done()
	begin := time.Now()
	ctx, cancel := context.WithTimeout(s.pane.ctx, startTimeout)
	defer cancel()
	s.mu.Lock()
	params, level := s.initParams, s.logLevel
	s.mu.Unlock()

	c, init, err := launchServer(ctx, s.cmd, params, s.fromServer)
	if err == nil && level != nil {
		_, _ = c.request(ctx, "logging/setLevel", level)
	}

	s.mu.Lock()
	s.starting = nil
	if err == nil && s.closed {
		err = errPaneClosed
	}
	if err == nil {
		s.c = c
		s.armLocked()
	}
	s.mu.Unlock()
	switch {
	case err == nil:
		log.Printf("[mcp-lazy] %s: %q started on demand in %s (pid %d)",
			s.pane.key, s.name, time.Since(begin).Round(time.Millisecond), c.cmd.Process.Pid)
		op.c = c
		go s.refresh(c, init)
	default:
		if c != nil {
			c.close()
		}
		// The reason goes to the pane; it can quote the server's own output,
		// which does not belong in the log.
		log.Printf("[mcp-lazy] %s: %q did not start", s.pane.key, s.name)
		op.err = fmt.Errorf("MTUI: MCP-Server %q konnte nicht gestartet werden: %w", s.name, err)
	}
	close(op.done)
}

// launchServer starts a process and does the handshake. On an error after the
// process started it is closed again.
func launchServer(ctx context.Context, cmd command, params json.RawMessage, inbound func(*conn, message)) (*conn, json.RawMessage, error) {
	var c *conn
	ready := make(chan struct{})
	c, err := startConn(cmd, func(m message) {
		<-ready
		inbound(c, m)
	})
	if err != nil {
		return nil, nil, errors.New(cmd.redact(err.Error()))
	}
	close(ready)
	init, err := handshake(ctx, c, params)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("keine Antwort nach %s", startTimeout)
		}
		c.close()
		if tail := c.stderr.String(); tail != "" {
			err = fmt.Errorf("%w: %s", err, cmd.redact(tail))
		}
		return nil, nil, err
	}
	return c, init, nil
}

// refresh compares the running server with its stored lists, and tells the
// client if they changed since.
func (s *server) refresh(c *conn, init json.RawMessage) {
	ctx, cancel := context.WithTimeout(s.pane.ctx, startTimeout)
	defer cancel()
	cat, err := readCatalog(ctx, c, init)
	if err != nil || !s.pane.gw.store.put(s.key, cat) {
		return
	}
	for _, m := range []string{"tools", "prompts", "resources"} {
		if _, ok := cat.Lists[m+"/list"]; ok {
			s.toClient(notification("notifications/"+m+"/list_changed", nil))
		}
	}
}

// catalog returns the server's lists, starting it once briefly if they are
// not known yet.
func (s *server) catalog(ctx context.Context) (*catalog, error) {
	s.mu.Lock()
	params := s.initParams
	s.mu.Unlock()
	return s.pane.gw.store.get(ctx, s.pane.ctx, s.key, func(ctx context.Context) (*catalog, error) {
		ctx, cancel := context.WithTimeout(ctx, startTimeout)
		defer cancel()
		c, init, err := launchServer(ctx, s.cmd, params, refuseInbound)
		if err != nil {
			return nil, fmt.Errorf("MTUI: MCP-Server %q konnte nicht gestartet werden: %w", s.name, err)
		}
		defer c.close()
		log.Printf("[mcp-lazy] reading the tool list of %q", s.name)
		return readCatalog(ctx, c, init)
	})
}

// refuseInbound answers a server that asks for something while only its lists
// are being read: there is no client on the other side yet.
func refuseInbound(c *conn, m message) {
	if m.isRequest() {
		go func() { _ = c.send(errorMessage(m.ID, codeNoMethod, "not available")) }()
	}
}

// running returns the process if there is one, without starting it.
func (s *server) running() *conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.c != nil && s.c.alive() {
		return s.c
	}
	return nil
}

func (s *server) close() {
	s.mu.Lock()
	s.closed = true
	c := s.c
	s.c = nil
	if s.timer != nil {
		s.timer.Stop()
	}
	streams := s.streams
	s.streams = nil
	s.mu.Unlock()
	for _, st := range streams {
		st.end()
	}
	if c != nil {
		c.close()
	}
}

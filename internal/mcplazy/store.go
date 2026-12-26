package mcplazy

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// catalogMaxAge forces a fresh look now and then. A changed configuration has
// a new key anyway and a used server refreshes its entry on every start; this
// is for "npx some-server@latest" that nobody has called in a while.
const catalogMaxAge = 7 * 24 * time.Hour

// fillLimit bounds how many servers run at once only to be asked for their
// lists. Claude Code starts its local servers in batches of three as well.
const fillLimit = 3

// store keeps catalogs in memory and on disk, and fills each one once.
type store struct {
	dir   string // empty keeps them in memory only
	slots chan struct{}

	retryAfter time.Duration

	wg sync.WaitGroup // running fills

	mu     sync.Mutex
	known  map[string]*catalog
	busy   map[string]*fill
	failed map[string]failedFill
}

// fill is one server being asked for its lists, for every pane that waits.
type fill struct {
	done   chan struct{}
	cancel context.CancelFunc
	owners int // panes still open that asked for it
	cat    *catalog
	err    error
}

// failedFill keeps a broken server from being started by every new pane.
type failedFill struct {
	err error
	at  time.Time
}

// failurePause is how long a server that did not answer is left alone. Claude
// Code skips a plugin server for the same time after a failed connection.
const failurePause = 15 * time.Minute

func newStore(dir string) *store {
	return &store{
		dir: dir, slots: make(chan struct{}, fillLimit),
		known: map[string]*catalog{}, busy: map[string]*fill{},
		failed: map[string]failedFill{}, retryAfter: failurePause,
	}
}

func (s *store) path(key string) string { return filepath.Join(s.dir, key+".json") }

// peek returns the stored catalog, or nil if there is none worth using.
func (s *store) peek(key string) *catalog {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peekLocked(key)
}

func (s *store) peekLocked(key string) *catalog {
	c := s.known[key]
	if c == nil && s.dir != "" {
		var onDisk catalog
		if readJSON(s.path(key), &onDisk) && len(onDisk.Init) > 0 {
			c = &onDisk
			s.known[key] = c
		}
	}
	if c == nil || time.Since(c.Filled) > catalogMaxAge {
		return nil
	}
	return c
}

// get returns the catalog, running fetch if there is none. Several panes that
// open at once share one fetch, and a request that gives up does not stop it:
// the next connect then finds the result. It stops when the last pane that
// asked is closed; pane is that pane's lifetime.
func (s *store) get(ctx, pane context.Context, key string, fetch func(context.Context) (*catalog, error)) (*catalog, error) {
	s.mu.Lock()
	if c := s.peekLocked(key); c != nil {
		s.mu.Unlock()
		return c, nil
	}
	if bad, ok := s.failed[key]; ok && time.Since(bad.at) < s.retryAfter {
		s.mu.Unlock()
		return nil, bad.err
	}
	f := s.busy[key]
	if f == nil {
		f = &fill{done: make(chan struct{})}
		var run context.Context
		run, f.cancel = context.WithCancel(context.Background())
		s.busy[key] = f
		s.wg.Go(func() { s.run(run, key, f, fetch) })
	}
	f.owners++
	s.mu.Unlock()
	context.AfterFunc(pane, func() { s.disown(key, f) })
	select {
	case <-f.done:
		return f.cat, f.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *store) run(ctx context.Context, key string, f *fill, fetch func(context.Context) (*catalog, error)) {
	defer f.cancel()
	select {
	case s.slots <- struct{}{}:
		f.cat, f.err = fetch(ctx)
		<-s.slots
	case <-ctx.Done():
		f.err = ctx.Err()
	}
	if f.err == nil {
		s.put(key, f.cat)
	}
	s.mu.Lock()
	delete(s.failed, key)
	if f.err != nil && ctx.Err() == nil {
		s.failed[key] = failedFill{err: f.err, at: time.Now()}
	}
	if s.busy[key] == f {
		delete(s.busy, key)
	}
	s.mu.Unlock()
	close(f.done)
}

// disown takes a closed pane off a fill and ends it with the last one.
func (s *store) disown(key string, f *fill) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.owners--; f.owners == 0 {
		if s.busy[key] == f {
			delete(s.busy, key) // a new pane starts afresh
		}
		f.cancel()
	}
}

// put stores a catalog and reports whether its lists differ from before.
func (s *store) put(key string, c *catalog) (changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.known[key]
	changed = old == nil || !sameLists(old.Lists, c.Lists)
	if c.empty() {
		// A server that lists nothing is usually one whose backend was not
		// reachable. Remembering that would hide its tools for good: without
		// a tool nothing ever calls it, and only a call refreshes the entry.
		delete(s.known, key)
		if s.dir != "" {
			_ = os.Remove(s.path(key))
		}
		return changed
	}
	s.known[key] = c
	if s.dir == "" {
		return changed
	}
	if err := writePrivate(s.path(key), c); err != nil {
		log.Printf("[mcp-lazy] tool list not stored: %v", err)
	}
	return changed
}

// writePrivate replaces a file in one step, readable for this user only.
func writePrivate(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // created 0600
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr == nil && cerr == nil {
		if err = os.Rename(tmp.Name(), path); err == nil {
			return nil
		}
	}
	_ = os.Remove(tmp.Name())
	return firstError(werr, cerr, err)
}

func firstError(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

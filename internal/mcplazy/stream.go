package mcplazy

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// keepAlive is how often a quiet stream carries a comment, so nothing between
// the two ends takes it for dead during a slow start or a long call.
const keepAlive = 15 * time.Second

// stream is one open event stream to the client: the answer to a call, or the
// listener the client keeps open for messages that belong to no call.
type stream struct {
	mu       sync.Mutex
	w        http.ResponseWriter
	over     bool
	done     chan struct{}
	once     sync.Once
	listener bool
}

func openStream(w http.ResponseWriter, listener bool) *stream {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	st := &stream{w: w, done: make(chan struct{}), listener: listener}
	st.raw(": open\n\n")
	return st
}

func (st *stream) raw(s string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.over {
		return false
	}
	if _, err := st.w.Write([]byte(s)); err != nil {
		return false
	}
	return http.NewResponseController(st.w).Flush() == nil
}

func (st *stream) send(m message) bool {
	data, err := json.Marshal(m)
	return err == nil && st.raw("event: message\ndata: "+string(data)+"\n\n")
}

// end makes the handler return. The writer must not be used after that, hence
// the flag under the same lock as every write.
func (st *stream) end() { st.once.Do(func() { close(st.done) }) }

func (st *stream) retire() {
	st.mu.Lock()
	st.over = true
	st.mu.Unlock()
}

// beat keeps the stream alive until stop is closed.
func (st *stream) beat(stop <-chan struct{}) {
	t := time.NewTicker(keepAlive)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			st.raw(": keepalive\n\n")
		case <-stop:
			return
		}
	}
}

func (s *server) addStream(st *stream) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.streams = append(s.streams, st)
	return true
}

func (s *server) dropStream(st *stream) {
	st.retire()
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.streams {
		if x == st {
			s.streams = append(s.streams[:i:i], s.streams[i+1:]...)
			return
		}
	}
}

// toClient delivers a message the server sent on its own. Progress and
// questions belong to a running call, so its stream comes first; a changed
// list belongs to no call and prefers the listener.
func (s *server) toClient(m message) bool {
	s.mu.Lock()
	streams := append([]*stream(nil), s.streams...)
	s.mu.Unlock()
	wantListener := strings.HasSuffix(m.Method, "/list_changed")
	for _, listener := range []bool{wantListener, !wantListener} {
		for i := len(streams) - 1; i >= 0; i-- {
			if streams[i].listener == listener && streams[i].send(m) {
				return true
			}
		}
	}
	return false
}

// fromServer handles what the running server sends on its own.
func (s *server) fromServer(c *conn, m message) {
	if strings.HasSuffix(m.Method, "/list_changed") {
		// The stored lists have to be new before the client asks again.
		go func() {
			if cat := s.pane.gw.store.peek(s.key); cat != nil {
				s.refresh(c, cat.Init)
			}
		}()
		return
	}
	if !s.toClient(m) && m.isRequest() {
		refuseInbound(c, m)
	}
}

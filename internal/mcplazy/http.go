package mcplazy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// maxBody bounds one request. Tool arguments can carry files.
const maxBody = 64 << 20

// silenceLimit ends a call the server has said nothing about for this long,
// the same limit Claude Code applies to a stdio server. A server the user gave
// its own timeout keeps that one, enforced by Claude Code.
const silenceLimit = 30 * time.Minute

// defaultInit introduces the client to a server before a client has done so.
var defaultInit = json.RawMessage(
	`{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"mtui","version":"1"}}`)

// ServeHTTP is the endpoint. Reaching the port is not enough: the token is
// different for every pane and only names that pane's servers.
//
// Refusals are 403 and never 401, which would send Claude Code looking for a
// sign-in page.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s := g.authorize(r)
	if s == nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch r.Method {
	case http.MethodPost:
		s.handlePost(w, r)
	case http.MethodGet:
		s.handleListen(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// authorize returns the server a request may talk to, or nil.
func (g *Gateway) authorize(r *http.Request) *server {
	// A web page can make a browser call a loopback port. It cannot help
	// sending an Origin, and with DNS rebinding its Host is its own name.
	if len(r.Header.Values("Origin")) > 0 {
		return nil
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil
	}
	// Looking up the digest, not the token, leaves nothing to time.
	digest := sha256.Sum256([]byte(token))
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.Host != g.host {
		return nil
	}
	p := g.tokens[digest]
	if p == nil {
		return nil
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/mcp/")
	if !ok {
		return nil
	}
	return p.servers[name]
}

// handleListen holds the client's stream for messages that belong to no call.
func (s *server) handleListen(w http.ResponseWriter, r *http.Request) {
	st := openStream(w, true)
	defer s.dropStream(st)
	if !s.addStream(st) {
		return
	}
	stop := make(chan struct{})
	defer close(stop)
	go st.beat(stop)
	select {
	case <-r.Context().Done():
	case <-st.done:
	}
}

func (s *server) handlePost(w http.ResponseWriter, r *http.Request) {
	var m message
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&m); err != nil {
		writeJSON(w, http.StatusBadRequest, errorMessage(json.RawMessage("null"), codeInvalidRequest, "invalid message"))
		return
	}
	if !m.isRequest() {
		s.passOn(m)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if answer, ok := s.answerHere(r.Context(), m); ok {
		writeJSON(w, http.StatusOK, answer)
		return
	}
	s.serveCall(w, r, m)
}

// passOn forwards a notification or an answer to a server's question. Without
// a running server there is nobody it could concern.
func (s *server) passOn(m message) {
	c := s.running()
	switch {
	case c == nil, m.Method == "notifications/initialized":
	case m.Method == "notifications/cancelled":
		c.cancel(m.Params)
	default:
		m.JSONRPC = "2.0"
		_ = c.send(m)
	}
}

// startsServer lists the requests that need the real server. Everything else
// is answered here or refused, so that nothing a client asks while connecting
// can start a process.
var startsServer = map[string]bool{
	"tools/call": true, "prompts/get": true, "completion/complete": true,
	"resources/read": true, "resources/subscribe": true, "resources/unsubscribe": true,
}

// answerHere handles the requests that need no running server.
func (s *server) answerHere(ctx context.Context, m message) (message, bool) {
	if startsServer[m.Method] {
		return message{}, false
	}
	switch m.Method {
	case "ping":
		return resultMessage(m.ID, struct{}{}), true
	case "initialize":
		if hasID(m.Params) {
			s.mu.Lock()
			s.initParams = m.Params
			s.mu.Unlock()
		}
		cat, err := s.catalog(ctx)
		if err != nil {
			return failure(m, err), true
		}
		return resultMessage(m.ID, advertise(cat.Init)), true
	case "logging/setLevel":
		s.mu.Lock()
		s.logLevel = m.Params
		s.mu.Unlock()
		if s.running() == nil {
			return resultMessage(m.ID, struct{}{}), true
		}
		return message{}, false
	}
	if _, ok := listMethods[m.Method]; ok {
		cat, err := s.catalog(ctx)
		if err != nil {
			return failure(m, err), true
		}
		if res, ok := cat.Lists[m.Method]; ok {
			return resultMessage(m.ID, res), true
		}
	}
	return errorMessage(m.ID, codeNoMethod, "method not found"), true
}

// advertise adjusts a server's introduction to what this endpoint does: the
// tool list can change when the real server turns out to be newer than the
// cache, and background tasks would not survive the idle stop.
func advertise(init json.RawMessage) json.RawMessage {
	var r, caps map[string]json.RawMessage
	if json.Unmarshal(init, &r) != nil || json.Unmarshal(r["capabilities"], &caps) != nil {
		return init
	}
	delete(caps, "tasks")
	if _, ok := caps["tools"]; ok {
		caps["tools"] = json.RawMessage(`{"listChanged":true}`)
	}
	r["capabilities"], _ = json.Marshal(caps)
	out, err := json.Marshal(r)
	if err != nil {
		return init
	}
	return out
}

// serveCall runs a request on the real server. The answer is a stream from the
// first moment on: a plain one is given up after 60 seconds, and a cold start
// plus the call itself can take longer.
func (s *server) serveCall(w http.ResponseWriter, r *http.Request, m message) {
	st := openStream(w, false)
	defer s.dropStream(st)
	if !s.addStream(st) {
		st.send(failure(m, errPaneClosed))
		return
	}
	stop := make(chan struct{})
	defer close(stop)
	go st.beat(stop)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		select {
		case <-st.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	st.send(s.call(ctx, m))
}

func (s *server) call(ctx context.Context, m message) message {
	c, err := s.acquire(ctx)
	if err != nil {
		return failure(m, err)
	}
	defer s.release()
	if !s.ownTimeout {
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		go watchSilence(ctx, c, cancel)
	}
	answer, err := c.call(ctx, m)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			err = cause
		}
		return failure(m, fmt.Errorf("MTUI: MCP-Server %q: %w", s.name, err))
	}
	if m.Method == "resources/subscribe" && len(answer.Error) == 0 {
		s.mu.Lock()
		s.pinned = true
		s.mu.Unlock()
	}
	return answer
}

func watchSilence(ctx context.Context, c *conn, cancel context.CancelCauseFunc) {
	begin := time.Now().UnixNano()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if now.UnixNano()-max(begin, c.lastSeen.Load()) > int64(silenceLimit) {
				cancel(fmt.Errorf("keine Rückmeldung seit %s", silenceLimit))
				return
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, m message) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(m)
}

package backend

import (
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"path/filepath"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
	"github.com/patrick-goecommerce/Multiterminal-UI/internal/terminal"
)

// printArgv is a command that writes a marker to the terminal and exits.
func printArgv(text string) []string {
	if runtime.GOOS == "windows" {
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		return []string{comspec, "/c", "echo " + text}
	}
	return []string{"/bin/sh", "-c", "printf '%s' " + text}
}

// sleepArgvForTest is a command that stays alive without producing output.
func sleepArgvForTest() []string {
	if runtime.GOOS == "windows" {
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		return []string{comspec, "/c", "ping -n 60 127.0.0.1 > nul"}
	}
	return []string{"/bin/sh", "-c", "sleep 60"}
}

// drainBatcher swaps the batcher until it has seen want, or the deadline
// passes. The batch loop that normally does this needs a Wails app.
func drainBatcher(t *testing.T, a *AppService, id int, want string) string {
	t.Helper()
	var got strings.Builder
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for sid, data := range a.outputBatch().swap() {
			if sid == id {
				got.Write(data)
			}
		}
		if strings.Contains(got.String(), want) {
			return got.String()
		}
		time.Sleep(10 * time.Millisecond)
	}
	return got.String()
}

// createSession has to end with the session's output in the batcher, which is
// what the frontend reads. The path changed from a channel the backend drained
// itself to a subscription on the host, so this is the one that must not
// regress.
func TestCreateSession_OutputReachesTheBatcher(t *testing.T) {
	a := newTestApp()
	t.Cleanup(a.host.Release)

	id := a.createSession(printArgv("batcher-marker"), t.TempDir(), 24, 80, "shell")
	if id <= 0 {
		t.Fatalf("CreateSession returned %d", id)
	}

	if got := drainBatcher(t, a, id, "batcher-marker"); !strings.Contains(got, "batcher-marker") {
		t.Errorf("batched output = %q, want the marker", got)
	}
}

// The ID the caller gets back must be the one the environment was built
// around, or the hook and the statusline shim report against a session nobody
// knows.
func TestCreateSession_UsesTheReservedID(t *testing.T) {
	a := newTestApp()
	t.Cleanup(a.host.Release)

	id := a.createSession(printArgv("x"), t.TempDir(), 24, 80, "shell")
	if id <= 0 {
		t.Fatalf("CreateSession returned %d", id)
	}
	summary, err := a.host.Get(id)
	if err != nil {
		t.Fatalf("the host does not know session %d: %v", id, err)
	}
	if summary.ID != id {
		t.Errorf("host session id = %d, want %d", summary.ID, id)
	}
}

// A failed launch must not leave a half-registered session behind.
//
// The trigger is a working directory that does not exist, not a command that
// does not exist. On Windows a bare command name keeps the COMSPEC wrapper
// (CLAUDE.md, Platform Gotchas), so the process that starts is cmd.exe, which
// starts perfectly well and only then reports that it cannot find the command.
// "A command that cannot start" is therefore a Unix-only idea, and the test
// asserted it on every platform. A chdir into a directory that is not there
// fails before any process exists, everywhere.
func TestCreateSession_FailedLaunchIsNotRegistered(t *testing.T) {
	a := newTestApp()
	t.Cleanup(a.host.Release)

	missing := filepath.Join(t.TempDir(), "dieses-verzeichnis-gibt-es-nicht")
	id := a.createSession([]string{"definitely-not-a-real-binary-mtui"}, missing, 24, 80, "shell")
	if id != -1 {
		t.Fatalf("CreateSession returned %d for a command that cannot start, want -1", id)
	}
	if n := len(a.host.List()); n != 0 {
		t.Errorf("host holds %d sessions after a failed launch, want 0", n)
	}
	a.mu.Lock()
	launches := len(a.launches)
	a.mu.Unlock()
	if launches != 0 {
		t.Errorf("%d launch specs remembered after a failed launch, want 0", launches)
	}
}

// closeSession must end the process and forget it, so a later lookup does not
// hand out a dead session.
func TestCloseSession_ForgetsTheSession(t *testing.T) {
	a := newTestApp()
	t.Cleanup(a.host.Release)

	id := a.createSession(sleepArgvForTest(), t.TempDir(), 24, 80, "shell")
	if id <= 0 {
		t.Fatalf("CreateSession returned %d", id)
	}

	a.closeSession(id)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if !a.hasSession(id) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the session is still there after CloseSession")
}

// flakyHost wraps a Host so a test can make Get or Close fail the way the
// daemon link does when the connection resets or a request times out.
// closeErrs is consumed one call at a time; nil means the call reaches the
// wrapped host.
type flakyHost struct {
	hub.Host
	getErr error

	mu         sync.Mutex
	closeErrs  []error
	closeCalls int
}

func (h *flakyHost) Get(id int) (hub.SessionSummary, error) {
	if h.getErr != nil {
		return hub.SessionSummary{}, h.getErr
	}
	return h.Host.Get(id)
}

func (h *flakyHost) Close(id int) error {
	h.mu.Lock()
	h.closeCalls++
	var err error
	if len(h.closeErrs) > 0 {
		err = h.closeErrs[0]
		h.closeErrs = h.closeErrs[1:]
	}
	h.mu.Unlock()
	if err != nil {
		return err
	}
	return h.Host.Close(id)
}

func (h *flakyHost) calls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closeCalls
}

func waitForSessionGone(t *testing.T, h hub.Host, id int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := h.Get(id); errors.Is(err, hub.ErrNoSession) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session %d still exists after closeSession", id)
}

// A transport error from Get is not "session gone": in daemon mode a timeout
// or reset connection still leaves the session running on the far side, and
// skipping Close orphans it until the next start adopts it (#206).
func TestCloseSession_TransportErrorOnLookupStillCloses(t *testing.T) {
	a := newTestApp()
	emb := a.host.(*hub.Embedded)
	t.Cleanup(emb.Release)

	id, err := emb.Create(hub.CreateSpec{Argv: sleepArgvForTest(), Dir: sessionDir(t)})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	fh := &flakyHost{Host: emb, getErr: errors.New("dial tcp 127.0.0.1:1: connect: connection refused")}
	a.host = fh

	a.closeSession(id)

	waitForSessionGone(t, emb, id)
	if n := fh.calls(); n != 1 {
		t.Errorf("Close called %d times, want 1", n)
	}
}

// The absent-session answer still short-circuits, so closing a pane whose
// session is already gone does not fire a DELETE at the daemon.
func TestCloseSession_UnknownSessionDoesNotCallClose(t *testing.T) {
	a := newTestApp()
	emb := a.host.(*hub.Embedded)
	t.Cleanup(emb.Release)
	fh := &flakyHost{Host: emb}
	a.host = fh

	a.closeSession(42)

	time.Sleep(100 * time.Millisecond)
	if n := fh.calls(); n != 0 {
		t.Errorf("Close called %d times for an unknown session, want 0", n)
	}
}

// A Close that fails on transport is retried once instead of being discarded;
// the first attempt can lose the connection before the daemon answers.
func TestCloseSession_RetriesATransportCloseOnce(t *testing.T) {
	a := newTestApp()
	emb := a.host.(*hub.Embedded)
	t.Cleanup(emb.Release)

	id, err := emb.Create(hub.CreateSpec{Argv: sleepArgvForTest(), Dir: sessionDir(t)})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	fh := &flakyHost{
		Host:      emb,
		closeErrs: []error{errors.New("dial tcp 127.0.0.1:1: i/o timeout")},
	}
	a.host = fh

	a.closeSession(id)

	waitForSessionGone(t, emb, id)
	if n := fh.calls(); n != 2 {
		t.Errorf("Close called %d times, want 2 (initial + one retry)", n)
	}
}

// Both failures together: the lookup times out and the first Close fails, so
// the retry is what ends the session.
func TestCloseSession_RetriesCloseAfterAFailedLookup(t *testing.T) {
	a := newTestApp()
	emb := a.host.(*hub.Embedded)
	t.Cleanup(emb.Release)

	id, err := emb.Create(hub.CreateSpec{Argv: sleepArgvForTest(), Dir: sessionDir(t)})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	fh := &flakyHost{
		Host:      emb,
		getErr:    errors.New("context deadline exceeded"),
		closeErrs: []error{errors.New("connection reset by peer")},
	}
	a.host = fh

	a.closeSession(id)

	waitForSessionGone(t, emb, id)
	if n := fh.calls(); n != 2 {
		t.Errorf("Close called %d times, want 2 (initial + one retry)", n)
	}
}

// A truncated chunk means the ring dropped bytes. Appending across that gap
// leaves the pane garbled, so the pump has to repaint first.
func TestPumpToBatcher_TruncationTriggersARepaint(t *testing.T) {
	a := newTestApp()
	t.Cleanup(a.host.Release)

	sess := newResyncTestSession(t, 1, "mirror line")
	adopt(t, a, 1, sess)

	ch := make(chan hub.Chunk, 2)
	ch <- hub.Chunk{Offset: 100, Data: []byte("after the gap"), Truncated: true}
	close(ch)
	a.pumpToBatcher(1, hub.NewSubscriptionForTest(ch))

	got := string(a.outputBatch().swap()[1])
	if !strings.Contains(got, "mirror line") {
		t.Errorf("batched output = %q, want it to start from a repaint of the mirror", got)
	}
	if !strings.Contains(got, "after the gap") {
		t.Errorf("batched output = %q, want the chunk itself as well", got)
	}
}

// An exit or a suspend reported by the daemon arrives as JSON, not as a
// struct. The handler used to type-assert, so in daemon mode none of these
// events reached the UI at all.
func TestOnHostEvent_HandlesAJSONPayloadFromTheDaemon(t *testing.T) {
	const id = 5
	cleanupActivityTracking(id)
	a := newTestApp()
	t.Cleanup(a.host.Release)
	adopt(t, a, id, terminal.NewSession(id, 24, 80))

	raw, err := json.Marshal(hub.SessionSuspended{ID: id, ResumeID: "uuid"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	a.onHostEvent(hub.EventSessionSuspended, json.RawMessage(raw))

	state, _ := confirmedOf(a, id)
	if state != "sleeping" {
		t.Errorf("activity after a JSON suspend event = %q, want %q", state, "sleeping")
	}
}

// The in-process host hands over the struct itself; both shapes must work.
func TestOnHostEvent_HandlesAStructPayloadFromTheEmbeddedHost(t *testing.T) {
	const id = 6
	cleanupActivityTracking(id)
	a := newTestApp()
	t.Cleanup(a.host.Release)
	adopt(t, a, id, terminal.NewSession(id, 24, 80))

	a.onHostEvent(hub.EventSessionResumed, hub.SessionResumed{ID: id, ResumeID: "uuid"})

	state, _ := confirmedOf(a, id)
	if state != "resuming" {
		t.Errorf("activity after a struct resume event = %q, want %q", state, "resuming")
	}
}

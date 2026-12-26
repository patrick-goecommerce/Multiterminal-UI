package hub

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/terminal"
)

// mcpRecorder stands in for internal/mcplazy and writes down who it was
// called for.
type mcpRecorder struct {
	mu    sync.Mutex
	calls []string
	env   []string
	argv  func(argv []string) []string
	// slowRelease stands for servers that take a moment to end.
	slowRelease time.Duration
}

func (r *mcpRecorder) PrepareSession(id int, mode string, argv []string, dir string, env []string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, fmt.Sprintf("prepare %d %s", id, mode))
	r.env = env
	if r.argv != nil {
		return r.argv(argv)
	}
	return argv
}

func (r *mcpRecorder) ReleaseSession(id int) {
	time.Sleep(r.slowRelease)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, fmt.Sprintf("release %d", id))
}

func (r *mcpRecorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

func (r *mcpRecorder) waitFor(t *testing.T, call string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if slices.Contains(r.list(), call) {
			return
		}
	}
	t.Fatalf("no %q in %v", call, r.list())
}

func TestMCP_SessionStartsWithThePreparedCommand(t *testing.T) {
	rec := &mcpRecorder{argv: func([]string) []string { return printArgv("prepared-marker") }}
	h := NewEmbedded(Options{MCP: rec})
	t.Cleanup(h.Release)
	id, err := h.Create(CreateSpec{Argv: sleepArgv(), Dir: sessionDir(t), Mode: "claude", Env: []string{"MTUI_PORT=1"}})
	if err != nil {
		t.Fatal(err)
	}
	// The process ended by itself: nobody closes the pane, and its servers
	// have to go all the same.
	rec.waitFor(t, fmt.Sprintf("release %d", id))
	if !slices.Contains(rec.env, "MTUI_PORT=1") || !slices.ContainsFunc(rec.env, func(e string) bool { return strings.EqualFold(strings.SplitN(e, "=", 2)[0], "PATH") }) {
		t.Error("the servers do not get the pane's complete environment")
	}
	// A wake builds on the caller's command line, not on the prepared one.
	m, _ := h.lookup(id)
	if !slices.Equal(m.spec.Argv, sleepArgv()) {
		t.Errorf("spec argv = %v", m.spec.Argv)
	}
}

func TestMCP_CloseReleases(t *testing.T) {
	rec := &mcpRecorder{}
	h := NewEmbedded(Options{MCP: rec})
	t.Cleanup(h.Release)
	id, err := h.Create(CreateSpec{Argv: sleepArgv(), Dir: sessionDir(t), Mode: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	_ = h.Close(id)
	if !slices.Contains(rec.list(), fmt.Sprintf("release %d", id)) {
		t.Fatalf("calls = %v", rec.list())
	}
}

func TestMCP_SuspendReleasesAndOneWakePrepares(t *testing.T) {
	// Slow enough for the other wakes to arrive in the middle of it.
	rec := &mcpRecorder{argv: func(argv []string) []string { time.Sleep(200 * time.Millisecond); return argv }}
	h := NewEmbedded(Options{MCP: rec})
	t.Cleanup(h.Release)
	sess := terminal.NewSession(5, 24, 80)
	started := make(chan []string, 4)
	sess.SetSpawnForTest(func(argv []string, _ string, _ []string) error { started <- argv; return nil })
	sess.SetResumeID("conv")
	sess.Activity = terminal.ActivityDone
	h.AdoptForTest(5, sess)

	if err := h.Suspend(5); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, "release 5")
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if err := h.Resume(5, []string{"claude"}, "", nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	prepared := 0
	for _, c := range rec.list() {
		if strings.HasPrefix(c, "prepare") {
			prepared++
		}
	}
	if prepared != 1 || len(started) != 1 {
		t.Fatalf("three wakes prepared %d times and started %d processes", prepared, len(started))
	}
}

// A click can arrive while the pane is still falling asleep. Cleaning up after
// the old process must not take the servers of the new one.
func TestMCP_WakeDuringSuspendKeepsItsServers(t *testing.T) {
	rec := &mcpRecorder{slowRelease: 300 * time.Millisecond}
	h := NewEmbedded(Options{MCP: rec})
	t.Cleanup(h.Release)
	sess := terminal.NewSession(5, 24, 80)
	sess.SetSpawnForTest(func([]string, string, []string) error { return nil })
	sess.SetResumeID("conv")
	sess.Activity = terminal.ActivityDone
	h.AdoptForTest(5, sess)
	if err := h.Suspend(5); err != nil {
		t.Fatal(err)
	}
	for !sess.IsSuspended() {
		time.Sleep(time.Millisecond)
	}
	if err := h.Resume(5, []string{"claude"}, "", nil); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, "release 5")
	if calls := rec.list(); !strings.HasPrefix(calls[len(calls)-1], "prepare") {
		t.Fatalf("the woken pane lost its servers: %v", calls)
	}
}

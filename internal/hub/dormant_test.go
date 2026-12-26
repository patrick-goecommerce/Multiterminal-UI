package hub

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

// fakeLauncher records what a wake asks for. ResumeArgv marks its result, so a
// test can tell "started as launched" from "resumed".
type fakeLauncher struct{}

func (fakeLauncher) Argv(tool, _ string) ([]string, error) { return []string{tool}, nil }
func (fakeLauncher) Env(int, string, string) []string      { return []string{"FRESH=1"} }
func (fakeLauncher) ResumeArgv(argv []string, id string) []string {
	return append(append([]string(nil), argv...), "RESUMED", id)
}

var errSpawn = errors.New("spawn failed")

type spawns struct {
	mu   sync.Mutex
	argv [][]string
	env  [][]string
}

func (s *spawns) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.argv)
}

// asleepSession creates a never-started session whose spawn is recorded
// instead of run.
func asleepSession(t *testing.T, h *Embedded, spec CreateSpec) (int, *spawns) {
	t.Helper()
	spec.Asleep = true
	id, err := h.Create(spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	m, err := h.lookup(id)
	if err != nil {
		t.Fatal(err)
	}
	rec := &spawns{}
	m.sess.SetSpawnForTest(func(argv []string, _ string, env []string) error {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		rec.argv, rec.env = append(rec.argv, argv), append(rec.env, env)
		return nil
	})
	return id, rec
}

func launcherHost(t *testing.T, sink EventSink) *Embedded {
	t.Helper()
	h := NewEmbedded(Options{Sink: sink, Launcher: fakeLauncher{}})
	t.Cleanup(h.Release)
	return h
}

// The issue's first criterion at the layer that owns the processes: ten saved
// panes, five tabs, two of them on screen.
func TestAsleep_OnlyTheVisibleTabHasProcesses(t *testing.T) {
	h := launcherHost(t, nil)
	for i := 0; i < 10; i++ {
		// A command that does not exist fails to start, so an asleep Create
		// that spawned anything would error here.
		spec := CreateSpec{Argv: []string{"no-such-agent-cli"}, Mode: "claude", Asleep: true}
		if i < 2 {
			spec = CreateSpec{Argv: sleepArgv(), Mode: "claude"}
		}
		if _, err := h.Create(spec); err != nil {
			t.Fatalf("pane %d: %v", i, err)
		}
	}
	running, asleep := 0, 0
	for _, s := range h.List() {
		if s.PID != 0 {
			running++
		}
		if s.Status == StatusSuspended && s.NeverStarted && s.PID == 0 {
			asleep++
		}
	}
	if running != 2 || asleep != 8 {
		t.Fatalf("running=%d asleep=%d, want 2 and 8", running, asleep)
	}
}

// A conversation that never began cannot be resumed: claude --resume with an
// ID it has no transcript for ends at once. A shell has no ID at all.
func TestAsleep_FirstWakeStartsTheOriginalCommand(t *testing.T) {
	for _, argv := range [][]string{
		{"claude", "--session-id", "u-1"},
		{"claude", "--resume", "u-1"},
		{"pwsh"},
		nil,
	} {
		h := launcherHost(t, nil)
		id, rec := asleepSession(t, h, CreateSpec{Argv: argv, Mode: "claude", Env: []string{"STALE=1"}})
		if err := h.Wake(id); err != nil {
			t.Fatalf("Wake(%v): %v", argv, err)
		}
		if err := h.Wake(id); err != nil {
			t.Fatalf("second Wake(%v): %v", argv, err)
		}
		if rec.count() != 1 {
			t.Fatalf("%v: %d starts, want 1", argv, rec.count())
		}
		if len(rec.argv[0]) != len(argv) || (len(argv) > 0 && !reflect.DeepEqual(rec.argv[0], argv)) {
			t.Errorf("started %v, want the launch command %v", rec.argv[0], argv)
		}
		if !reflect.DeepEqual(rec.env[0], []string{"FRESH=1"}) {
			t.Errorf("env = %v, want a fresh one", rec.env[0])
		}
		s, _ := h.Get(id)
		if s.NeverStarted || s.Status != StatusRunning {
			t.Errorf("after the wake: never_started=%v status=%s", s.NeverStarted, s.Status)
		}
	}
}

// A start that failed did not happen: the next try must not resume.
func TestAsleep_FailedStartStaysNeverStarted(t *testing.T) {
	h := launcherHost(t, nil)
	id, err := h.Create(CreateSpec{Argv: []string{"no-such-agent-cli-xyz"}, Dir: "/no/such/dir", Mode: "claude", Asleep: true})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := h.lookup(id)
	m.sess.SetSpawnForTest(func([]string, string, []string) error { return errSpawn })
	if err := h.Wake(id); err == nil {
		t.Fatal("Wake succeeded although the start failed")
	}
	if s, _ := h.Get(id); !s.NeverStarted || s.Status != StatusSuspended {
		t.Errorf("never_started=%v status=%s, want still asleep and never started", s.NeverStarted, s.Status)
	}
}

func TestAsleep_NoExitIsReportedAndCloseReturns(t *testing.T) {
	sink := newSink()
	h := launcherHost(t, sink)
	id, _ := asleepSession(t, h, CreateSpec{Argv: []string{"claude"}, Mode: "claude"})
	done := make(chan error, 1)
	go func() { done <- h.Close(id) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs on a session that never ran")
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	for _, e := range sink.events {
		if e == EventSessionExited {
			t.Fatal("a pane that never ran was reported as exited")
		}
	}
}

// A prompt queued for such a pane is a reason to start it, and it stays queued
// until the agent is ready.
func TestAsleep_QueuedPromptStartsThePaneAndIsKept(t *testing.T) {
	h := launcherHost(t, nil)
	id, rec := asleepSession(t, h, CreateSpec{Argv: []string{"claude"}, Mode: "claude"})
	if _, err := h.QueueAdd(id, "weiter"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for rec.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rec.count() != 1 {
		t.Fatalf("starts = %d, want 1", rec.count())
	}
	if got := statuses(h.QueueList(id)); got != "["+QueuePending+"]" {
		t.Errorf("queue = %q, want the prompt still pending", got)
	}
}

// The duration a pane had before the restart belongs to the state it wakes
// into, however long it slept in between.
func TestAsleep_SeededDurationSurvivesTheWake(t *testing.T) {
	h := launcherHost(t, nil)
	id, _ := asleepSession(t, h, CreateSpec{Argv: []string{"claude"}, Mode: "claude"})
	at := time.Now().Add(-3 * time.Hour)
	if state, _ := h.ConfirmedActivity(id); state != ActivitySleeping {
		t.Fatalf("state = %q, want sleeping", state)
	}
	if err := h.SeedActivity(id, ActivityDone, at); err != nil {
		t.Fatal(err)
	}
	if _, since := h.ConfirmedActivity(id); since.Equal(at) {
		t.Error("the sleeping state took over the seeded start")
	}
	now := time.Now()
	_ = h.ForceActivity(id, ActivityResuming, now)
	h.activity.confirm(id, ActivityDone, now)
	_, state, began := h.activity.confirm(id, ActivityDone, now.Add(debounceWindow))
	if state != ActivityDone || !began.Equal(at) {
		t.Errorf("state %q since %v, want done since %v", state, began, at)
	}
}

func TestAsleep_CrossesTheWire(t *testing.T) {
	addr, _ := serveHost(t, launcherHost(t, nil))
	r := dialTest(t, addr, nil)
	id, err := r.Create(CreateSpec{Argv: []string{"no-such-agent-cli"}, Mode: "claude", Asleep: true})
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Get(id)
	if err != nil || !s.NeverStarted || s.Status != StatusSuspended {
		t.Fatalf("remote summary: never_started=%v status=%s err=%v", s.NeverStarted, s.Status, err)
	}
}

// A pane nobody opened must not hold MCP servers either: they are prepared
// with its first process, once.
func TestAsleep_MCPServersComeWithTheFirstWake(t *testing.T) {
	rec := &mcpRecorder{argv: func(argv []string) []string { return append(append([]string(nil), argv...), "PREPARED") }}
	h := NewEmbedded(Options{MCP: rec, Launcher: fakeLauncher{}})
	t.Cleanup(h.Release)
	id, starts := asleepSession(t, h, CreateSpec{Argv: []string{"claude", "--session-id", "u-1"}, Mode: "claude"})
	if got := rec.list(); len(got) != 0 {
		t.Fatalf("before the first look: %v", got)
	}
	for i := 0; i < 2; i++ {
		if err := h.Wake(id); err != nil {
			t.Fatal(err)
		}
	}
	if got := rec.list(); !reflect.DeepEqual(got, []string{fmt.Sprintf("prepare %d claude", id)}) {
		t.Errorf("calls = %v, want one prepare", got)
	}
	if want := []string{"claude", "--session-id", "u-1", "PREPARED"}; !reflect.DeepEqual(starts.argv[0], want) {
		t.Errorf("started %v, want %v", starts.argv[0], want)
	}
}

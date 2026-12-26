package backend

import (
	"strings"
	"testing"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/config"
	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
	"github.com/patrick-goecommerce/Multiterminal-UI/internal/terminal"
)

// readyToSuspend builds an app plus session that passes every gate, so each
// test can break exactly one condition and see it caught.
func readyToSuspend(t *testing.T) (*AppService, *terminal.Session, int, time.Time) {
	t.Helper()

	a := newTestApp()
	enabled := true
	a.cfg.IdleSuspend = config.IdleSuspendSettings{Enabled: &enabled, TimeoutMinutes: 30}

	const id = 1
	sess := terminal.NewSession(id, 24, 80)
	sess.SetHookActivity(terminal.ActivityDone) // sets hasHookData
	sess.SetResumeID("11111111-2222-3333-4444-555555555555")

	a.mu.Lock()
	adopt(t, a, id, sess)
	a.sessionMode[id] = "claude"
	a.mu.Unlock()

	now := time.Now()
	setConfirmedSince(t, a, id, "done", now.Add(-45*time.Minute))

	return a, sess, id, now
}

// blockerFor asks the host for the session's current summary and runs the gate
// against it, so a test can break a condition on the session object and still
// see what the gate sees.
func blockerFor(t *testing.T, a *AppService, id int, timeout time.Duration, now time.Time) string {
	t.Helper()
	summary, err := a.host.Get(id)
	if err != nil {
		return "no session"
	}
	return a.suspendBlocker(id, summary, timeout, now)
}

func TestSuspendBlocker_AllowsAnIdleFinishedPane(t *testing.T) {
	a, _, id, now := readyToSuspend(t)
	if reason := blockerFor(t, a, id, 30*time.Minute, now); reason != "" {
		t.Fatalf("a pane idle for 45 minutes was blocked: %s", reason)
	}
}

// Every one of these blocks a real way to lose work.
func TestSuspendBlocker_Blocks(t *testing.T) {
	tests := []struct {
		name   string
		break_ func(a *AppService, sess *terminal.Session, id int)
		want   string
	}{
		{
			name: "a shell pane has no conversation to resume",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				a.mu.Lock()
				a.sessionMode[id] = "shell"
				a.mu.Unlock()
			},
			want: "not a claude pane",
		},
		{
			name: "codex has no verified resume path",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				a.mu.Lock()
				a.sessionMode[id] = "codex"
				a.mu.Unlock()
			},
			want: "not a claude pane",
		},
		{
			name: "without a resume id there is nothing to come back to",
			break_: func(_ *AppService, sess *terminal.Session, _ int) {
				sess.SetResumeID("")
			},
			want: "no resume id",
		},
		{
			// One item is enough: the queue sends it straight away, so it is
			// in flight, which is the state a sleeping pane must not be in.
			name: "a queued prompt is still being worked on",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				if _, err := a.host.QueueAdd(id, "x"); err != nil {
					t.Fatalf("QueueAdd: %v", err)
				}
			},
			want: "queued prompts waiting",
		},
		{
			name: "a finish flow is mid-merge",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				a.mu.Lock()
				a.finishStates[id] = &finishState{Phase: "preparing"}
				a.mu.Unlock()
			},
			want: "worktree finish in progress",
		},
		{
			name: "an agent-control session belongs to another agent",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				a.host.(*hub.Embedded).SetOriginForTest(id, hub.OriginAgent)
			},
			want: "agent-control session",
		},
		{
			name: "a working pane must never be touched",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				setConfirmed(t, a, id, "active")
			},
			want: "state is active",
		},
		{
			name: "a pane waiting for the user is deliberately left open",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				setConfirmed(t, a, id, "waitingPermission")
			},
			want: "state is waitingPermission",
		},
		{
			// "idle" means the classifier did not recognise the screen — a pager,
			// a TUI, a running npm script (issue #188). Killing that is the worst
			// case this gate exists for.
			name: "an unrecognised screen is not a finished one",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				setConfirmed(t, a, id, "idle")
			},
			want: "state is idle",
		},
		{
			name: "an error state still needs the user's eyes",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				setConfirmed(t, a, id, "error")
			},
			want: "state is error",
		},
		{
			name: "a pane that finished a minute ago is not idle",
			break_: func(a *AppService, _ *terminal.Session, id int) {
				setConfirmedSince(t, a, id, currentStateForTest(a, id), time.Now().Add(-time.Minute))
			},
			want: "idle for",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, sess, id, now := readyToSuspend(t)
			tt.break_(a, sess, id)

			reason := blockerFor(t, a, id, 30*time.Minute, now)
			if reason == "" {
				t.Fatalf("pane was allowed to suspend, expected a block containing %q", tt.want)
			}
			if len(tt.want) > 0 && !strings.Contains(reason, tt.want) {
				t.Errorf("blocked with %q, want something containing %q", reason, tt.want)
			}
		})
	}
}

func TestSuspendBlocker_DisabledFeatureBlocksEverything(t *testing.T) {
	a, _, id, now := readyToSuspend(t)
	if reason := blockerFor(t, a, id, 0, now); reason != "feature disabled" {
		t.Errorf("blocker = %q, want %q", reason, "feature disabled")
	}
}

func TestIdleSuspendTimeout_OnUnlessDisabled(t *testing.T) {
	a := newTestApp()

	a.cfg.IdleSuspend = config.IdleSuspendSettings{Enabled: nil, TimeoutMinutes: 30}
	if got := a.idleSuspendTimeout(); got != 30*time.Minute {
		t.Errorf("unset Enabled yielded %v, want 30m", got)
	}

	// A settings save can hand over a zero value without passing config.Load.
	a.cfg.IdleSuspend = config.IdleSuspendSettings{}
	if got := a.idleSuspendTimeout(); got != 30*time.Minute {
		t.Errorf("zero settings yielded %v, want 30m", got)
	}

	off := false
	a.cfg.IdleSuspend = config.IdleSuspendSettings{Enabled: &off, TimeoutMinutes: 30}
	if got := a.idleSuspendTimeout(); got != 0 {
		t.Errorf("disabled yielded %v, want 0", got)
	}

	on := true
	a.cfg.IdleSuspend = config.IdleSuspendSettings{Enabled: &on, TimeoutMinutes: 30}
	if got := a.idleSuspendTimeout(); got != 30*time.Minute {
		t.Errorf("enabled yielded %v, want 30m", got)
	}
}

// A pane suspended once must not be picked up again on the next tick.
func TestSuspendBlocker_SkipsAnAlreadySuspendedPane(t *testing.T) {
	a, sess, id, now := readyToSuspend(t)
	if !sess.TrySuspend() {
		t.Fatal("TrySuspend refused a done session")
	}
	if reason := blockerFor(t, a, id, 30*time.Minute, now); reason != "already suspended" {
		t.Errorf("blocker = %q, want %q", reason, "already suspended")
	}
}

package backend

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
)

// echoArgv prints its own flags, so the output shows the command that ran.
func echoArgv(flags ...string) []string {
	if runtime.GOOS == "windows" {
		return append([]string{os.Getenv("COMSPEC"), "/c", "echo", "ran"}, flags...)
	}
	return append([]string{"/bin/echo", "ran"}, flags...)
}

// The whole way a hidden tab takes after a restart, with a real PTY: created
// without a process, woken by ResumeSession, started exactly as launched.
func TestCreateSleepingSession_FirstWakeRunsTheLaunchCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		argv []string
		mode string
		want string
	}{
		"new conversation":   {echoArgv("--session-id", "u-1"), "claude", "ran --session-id u-1"},
		"saved conversation": {echoArgv("--resume", "u-2"), "claude", "ran --resume u-2"},
		"shell":              {echoArgv("shell"), "shell", "ran shell"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newSuspendTestService()
			t.Cleanup(a.host.Release)
			ref := a.CreateSleepingSession(tc.argv, t.TempDir(), 24, 80, tc.mode)
			id := a.local(ref)
			s, err := a.host.Get(id)
			if err != nil || s.PID != 0 || !s.NeverStarted || !a.IsSessionSuspended(ref) {
				t.Fatalf("not asleep: %+v, %v", s, err)
			}
			if err := a.ResumeSession(ref); err != nil {
				t.Fatalf("ResumeSession: %v", err)
			}
			waitFor(t, func() bool {
				text, _ := a.host.PlainText(id)
				return strings.Contains(text, tc.want)
			}, "the launch command never ran: "+tc.want)
		})
	}
}

// "Is there a Claude pane" stays true with every pane asleep, but a greeting
// needs one that runs.
func TestFirstClaudeSessionID_PrefersARunningPane(t *testing.T) {
	a := newSuspendTestService()
	t.Cleanup(a.host.Release)
	asleep := a.local(a.CreateSleepingSession([]string{"claude"}, t.TempDir(), 24, 80, "claude"))
	if got := a.firstClaudeSessionID(); got != asleep {
		t.Fatalf("only a sleeping pane: got %d, want %d", got, asleep)
	}
	awake := a.createSession(sleepArgvForTest(), sessionDir(t), 24, 80, "claude")
	if got := a.firstClaudeSessionID(); got != awake {
		t.Errorf("got %d, want the running %d", got, awake)
	}
}

func TestListLiveSessions_TellsNeverStarted(t *testing.T) {
	a := newSuspendTestService()
	t.Cleanup(a.host.Release)
	a.CreateSleepingSession([]string{"claude"}, t.TempDir(), 24, 80, "claude")
	got := a.ListLiveSessions()
	if len(got) != 1 || !got[0].NeverStarted || got[0].Running {
		t.Fatalf("live = %+v", got)
	}
	var _ hub.Ref = got[0].ID
}

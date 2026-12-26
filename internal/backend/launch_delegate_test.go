package backend

import (
	"testing"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/config"
	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
)

// The agent-control tools themselves are internal/mcpsrv now, and tested
// there. What is still this package's is the launch policy the window hands
// its host: which command each tool name resolves to.

func newTestAgentControlService() *AppService {
	return NewAppService(nil, config.DefaultConfig(), true)
}

func TestLaunchPolicyArgv(t *testing.T) {
	a := newTestAgentControlService()

	cases := []struct {
		name  string
		tool  string
		model string
		want  []string
	}{
		{"claude no model", "claude", "", []string{"claude"}},
		{"claude with model", "claude", "opus", []string{"claude", "--model", "opus"}},
		{"codex no model", "codex", "", []string{"codex"}},
		{"gemini with model", "gemini", "gemini-2.5-pro", []string{"gemini", "--model", "gemini-2.5-pro"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := a.launchPolicy().Argv(tc.tool, tc.model)
			if err != nil {
				t.Fatalf("Argv(%q, %q): %v", tc.tool, tc.model, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("Argv(%q, %q) = %v, want %v", tc.tool, tc.model, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("Argv(%q, %q) = %v, want %v", tc.tool, tc.model, got, tc.want)
				}
			}
		})
	}
}

func TestLaunchPolicyRejectsAnUnknownTool(t *testing.T) {
	a := newTestAgentControlService()
	if _, err := a.launchPolicy().Argv("bogus", ""); err == nil {
		t.Fatal("expected an error for an unsupported tool, got nil")
	}
}

func TestBriefingPolicyFromConfig(t *testing.T) {
	a := newTestAgentControlService()
	off := false
	a.cfg.Briefing = config.BriefingSettings{BigDiffFiles: 20, BigDiffLines: 800, CIWatch: &off}
	want := hub.BriefingPolicy{BigDiffFiles: 20, BigDiffLines: 800, CIWatch: false}
	if got := a.briefingPolicy(); got != want {
		t.Fatalf("briefingPolicy() = %+v, want %+v", got, want)
	}
}

// The window's host reads the policy per tick: the settings dialog switches the
// keep-alive on and off without a restart, and nothing set means off.
func TestKeepAlivePolicyFollowsTheSetting(t *testing.T) {
	a := newTestAgentControlService()
	if p := a.keepAlivePolicy(); p.Every != 0 || p.Message != "" {
		t.Errorf("default policy = %+v, want off", p)
	}
	on, off := true, false
	a.cfg.KeepAlive.Enabled = &on
	if p := a.keepAlivePolicy(); p.Every != time.Hour || p.Message != "Hi!" {
		t.Errorf("switched on: policy = %+v, want 1h and the message", p)
	}
	for name, v := range map[string]*bool{"false": &off, "nil": nil} {
		a.cfg.KeepAlive.Enabled = v
		if p := a.keepAlivePolicy(); p.Every != 0 || p.Message != "" {
			t.Errorf("%s: policy = %+v, want off", name, p)
		}
	}
}

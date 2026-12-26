package mcplazy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

func stdio(cmd string) map[string]any { return map[string]any{"command": cmd} }

// names returns the servers a launch puts on demand, sorted.
func (r *rig) names(argv ...string) []string {
	r.t.Helper()
	out := r.g.Prepare("s1", append([]string{"claude"}, argv...), r.dir, nil)
	names := []string{}
	if len(out) > 1 && out[len(out)-2] == "--mcp-config" {
		for n := range readEntries(r.t, out[len(out)-1]) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	return names
}

func (r *rig) project(name string, v any) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	data, _ := json.Marshal(v)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) expect(what string, want []string, argv ...string) {
	r.t.Helper()
	if got := r.names(argv...); !slices.Equal(got, want) {
		r.t.Errorf("%s: on demand = %v, want %v", what, got, want)
	}
}

func TestLaunchArguments(t *testing.T) {
	r := newRig(t, nil)
	out := r.g.Prepare("s1", []string{"claude", "--resume", "x"}, r.dir, nil)
	if !slices.Equal(out[:4], []string{"claude", "--resume", "x", "--mcp-config"}) || len(out) != 5 {
		t.Fatalf("argv = %v", out)
	}
	if slices.Contains(out, "--strict-mcp-config") {
		t.Fatal("strict would drop remote servers and connectors")
	}
	e := readEntries(t, out[4])["fake"]
	if e.Type != "http" || e.Command != "" || e.Timeout != defaultToolTimeout {
		t.Fatalf("entry = %+v", e)
	}
	if strings.Contains(strings.Join(out, " "), strings.TrimPrefix(e.Headers["Authorization"], "Bearer ")) {
		t.Fatal("the token is on the command line")
	}
	// Remote servers stay with Claude Code and its sign-ins.
	r.expect("user scope", []string{"fake"})
	// "No MCP" and somebody's own config are left alone.
	r.expect("none profile", []string{}, "--strict-mcp-config")
	own := []string{"claude", "--mcp-config", "mine.json"}
	if got := r.g.Prepare("s1", own, r.dir, nil); !slices.Equal(got, own) {
		t.Errorf("own config changed: %v", got)
	}
}

func TestSettingsKeepServersEager(t *testing.T) {
	r := newRig(t, nil)
	set := Settings{}
	r.g.settings = func() Settings { return set }
	r.expect("default", []string{"fake"})
	set = Settings{Eager: []string{"fake"}}
	r.expect("eager server", []string{})
	set = Settings{AlwaysEager: true}
	r.expect("switched off", []string{})
}

func TestProfileStaysAFilter(t *testing.T) {
	r := newRig(t, nil)
	file := filepath.Join(t.TempDir(), "profile.json")
	data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"a": stdio("a"), "b": map[string]any{"command": "b", "x-own": 1},
		"r": map[string]any{"type": "http", "url": "https://example.invalid", "headers": map[string]string{"K": "v"}},
	}})
	_ = os.WriteFile(file, data, 0o600)
	r.g.settings = func() Settings { return Settings{Eager: []string{"b"}} }

	out := r.g.Prepare("s1", []string{"claude", "--strict-mcp-config", "--mcp-config", file}, r.dir, nil)
	if !slices.Equal(out[:3], []string{"claude", "--strict-mcp-config", "--mcp-config"}) || len(out) != 4 {
		t.Fatalf("argv = %v", out)
	}
	got := readEntries(t, out[3])
	if len(got) != 3 || got["a"].Type != "http" || got["b"].Command != "b" || got["r"].Headers["K"] != "v" {
		t.Fatalf("entries = %+v", got)
	}
}

// A cloned repository must not get a command started that Claude Code would
// have asked about.
func TestProjectServersNeedApproval(t *testing.T) {
	trust := func(more map[string]any) map[string]any {
		p := map[string]any{"hasTrustDialogAccepted": true}
		for k, v := range more {
			p[k] = v
		}
		return p
	}
	bypass := []string{"--dangerously-skip-permissions"}
	for _, c := range []struct {
		name     string
		state    map[string]any // the project's entry in ~/.claude.json
		user     map[string]any // user settings.json
		shared   map[string]any // the repository's settings.json
		argv     []string
		approved bool
	}{
		{name: "nobody asked yet", state: trust(nil)},
		{name: "approved", state: trust(map[string]any{"enabledMcpjsonServers": []string{"proj"}}), approved: true},
		{name: "approved in the user settings, trusted", state: trust(nil), user: map[string]any{"enabledMcpjsonServers": []string{"proj"}}, approved: true},
		{name: "all approved in the user settings, trusted", state: trust(nil), user: map[string]any{"enableAllProjectMcpServers": true}, approved: true},
		{name: "approved in the user settings, not trusted", user: map[string]any{"enabledMcpjsonServers": []string{"proj"}}},
		{name: "all approved in the user settings, not trusted", user: map[string]any{"enableAllProjectMcpServers": true}},
		{name: "repository approves itself, trusted", state: trust(nil), shared: map[string]any{"enableAllProjectMcpServers": true}, approved: true},
		{name: "repository approves itself, not trusted", shared: map[string]any{"enableAllProjectMcpServers": true}},
		{name: "approved but not trusted", state: map[string]any{"enabledMcpjsonServers": []string{"proj"}}},
		{name: "rejected wins", state: trust(map[string]any{"disabledMcpjsonServers": []string{"proj"}}), user: map[string]any{"enableAllProjectMcpServers": true}},
		{name: "print mode cannot ask", state: trust(nil), argv: []string{"-p"}, approved: true},
		{name: "print mode, not trusted", argv: []string{"-p"}},
		{name: "bypass mode still asks", state: trust(nil), argv: bypass},
		{name: "bypass mode accepted for good", state: trust(nil), user: map[string]any{"skipDangerousModePermissionPrompt": true}, argv: bypass, approved: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			r.project(".mcp.json", map[string]any{"mcpServers": map[string]any{"proj": stdio("x"), "fake": stdio("shadow")}})
			projects := map[string]any{}
			if c.state != nil {
				projects[filepath.ToSlash(r.dir)] = c.state
			}
			r.write(".claude.json", map[string]any{
				"mcpServers": map[string]any{"fake": stdio("x"), "mine": stdio("x")}, "projects": projects,
			})
			if c.user != nil {
				r.write(".claude/settings.json", c.user)
			}
			if c.shared != nil {
				r.project(".claude/settings.json", c.shared)
			}
			got := r.names(c.argv...)
			if slices.Contains(got, "proj") != c.approved {
				t.Errorf("on demand = %v, approved should be %v", got, c.approved)
			}
			if !slices.Contains(got, "mine") {
				t.Errorf("the user's own server is missing: %v", got)
			}
			// Which "fake" applies is Claude Code's question to the user here.
			if !c.approved && c.name != "rejected wins" && slices.Contains(got, "fake") {
				t.Errorf("an unapproved server was replaced by the user's: %v", got)
			}
		})
	}
}

func TestScopesAndDisabledServers(t *testing.T) {
	r := newRig(t, nil)
	r.write(".claude.json", map[string]any{
		"mcpServers": map[string]any{"off": stdio("x"), "both": stdio("user")},
		"projects": map[string]any{filepath.ToSlash(r.dir): map[string]any{
			"mcpServers":         map[string]any{"local": stdio("x"), "both": map[string]any{"type": "http", "url": "https://example.invalid"}},
			"disabledMcpServers": []string{"off"},
		}},
	})
	// "both" is a remote server here: local scope wins over the user's.
	r.expect("scopes", []string{"local"})
}

func TestPluginServers(t *testing.T) {
	r := newRig(t, nil)
	plug := filepath.Join(r.home, "cache", "p")
	mk := func(file string, v any) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(plug, file)), 0o755)
		data, _ := json.Marshal(v)
		_ = os.WriteFile(filepath.Join(plug, file), data, 0o600)
	}
	mk(".mcp.json", map[string]any{"bare": stdio("${CLAUDE_PLUGIN_ROOT}/run")})
	mk(".claude-plugin/plugin.json", map[string]any{"mcpServers": []any{
		"./more.json", "../outside.json", map[string]any{"inline": stdio("x"), "secret": map[string]any{"command": "x", "args": []string{"${user_config.key}"}}},
	}})
	mk("more.json", map[string]any{"mcpServers": map[string]any{"file": stdio("x"), "web": map[string]any{"type": "http", "url": "https://example.invalid"}}})
	mk("../outside.json", map[string]any{"mcpServers": map[string]any{"outside": stdio("x")}})
	r.write(".claude/plugins/installed_plugins.json", map[string]any{"version": 2, "plugins": map[string]any{
		"p@market.place": []any{map[string]any{"scope": "user", "installPath": plug}},
		"q@market":       []any{map[string]any{"scope": "user", "installPath": plug}},
	}})
	r.write(".claude/settings.json", map[string]any{"enabledPlugins": map[string]bool{"p@market.place": true, "q@market": false}})
	r.write(".claude.json", map[string]any{})
	r.expect("plugins", []string{"plugin:p:bare", "plugin:p:file", "plugin:p:inline"})

	s := r.g.panes["s1"].servers["plugin:p:bare"]
	if s.cmd.argv[0] != plug+"/run" {
		t.Errorf("command = %v", s.cmd.argv)
	}
	want := "CLAUDE_PLUGIN_DATA=" + filepath.Join(r.home, ".claude", "plugins", "data", "p-market-place")
	if !slices.Contains(s.cmd.env, want) {
		t.Errorf("missing %s", want)
	}
	r.g.settings = func() Settings { return Settings{Eager: []string{"inline"}} }
	r.expect("eager by short name", []string{"plugin:p:bare", "plugin:p:file"})
}

// Rules that name a server by its command cannot see one behind an endpoint.
func TestRulesSwitchItOff(t *testing.T) {
	r := newRig(t, nil)
	r.write(".claude/settings.json", map[string]any{"deniedMcpServers": []any{map[string]any{"serverCommand": []string{"x"}}}})
	r.expect("deny rule", []string{})
	r.write(".claude/settings.json", map[string]any{})
	r.expect("no rule", []string{"fake"})
	managed := r.g.paths(nil).managed
	_ = os.MkdirAll(managed, 0o755)
	_ = os.WriteFile(filepath.Join(managed, "managed-mcp.json"), []byte("{}"), 0o600)
	r.expect("managed file", []string{})
}

func TestStaleConfigFilesAreSwept(t *testing.T) {
	r := newRig(t, nil)
	_ = os.MkdirAll(r.g.paneDir(), 0o755)
	old := filepath.Join(r.g.paneDir(), "999999999-s1-abc.json")
	_ = os.WriteFile(old, []byte("{}"), 0o600)
	r.launch("s1")
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("the file of a dead process is still there")
	}
}

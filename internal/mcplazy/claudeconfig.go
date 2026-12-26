package mcplazy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/gitx"
)

// What Claude Code has on disk about MCP servers. Read per launch and never
// written; a missing or malformed file counts as empty, which leaves its
// servers to Claude Code.

type rawServers map[string]json.RawMessage

// userState is the part of ~/.claude.json this package needs.
type userState struct {
	MCPServers rawServers              `json:"mcpServers"`
	Projects   map[string]projectState `json:"projects"`
}

type projectState struct {
	MCPServers  rawServers `json:"mcpServers"`
	Disabled    []string   `json:"disabledMcpServers"`
	JSONEnabled []string   `json:"enabledMcpjsonServers"`
	JSONReject  []string   `json:"disabledMcpjsonServers"`
	Trusted     bool       `json:"hasTrustDialogAccepted"`
}

// settingsFile is the part of a settings.json this package needs.
type settingsFile struct {
	Env            map[string]string `json:"env"`
	EnabledPlugins map[string]any    `json:"enabledPlugins"`
	EnableAllJSON  bool              `json:"enableAllProjectMcpServers"`
	JSONEnabled    []string          `json:"enabledMcpjsonServers"`
	JSONReject     []string          `json:"disabledMcpjsonServers"`
	SkipBypassAsk  bool              `json:"skipDangerousModePermissionPrompt"`
	Allowed        json.RawMessage   `json:"allowedMcpServers"`
	Denied         json.RawMessage   `json:"deniedMcpServers"`
}

func (s settingsFile) approves(name string) bool {
	return s.EnableAllJSON || contains(s.JSONEnabled, name)
}

// claudePaths says where Claude Code keeps its files.
type claudePaths struct {
	state   string // ~/.claude.json
	home    string // ~/.claude
	managed string // the administrator's directory
}

func defaultPaths(env []string) claudePaths {
	p := claudePaths{managed: managedDir()}
	if dir, ok := envLookup(env)("CLAUDE_CONFIG_DIR"); ok && dir != "" {
		p.home, p.state = dir, filepath.Join(dir, ".claude.json")
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	p.home, p.state = filepath.Join(home, ".claude"), filepath.Join(home, ".claude.json")
	return p
}

func managedDir() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(os.Getenv("ProgramFiles"), "ClaudeCode")
	case "darwin":
		return "/Library/Application Support/ClaudeCode"
	}
	return "/etc/claude-code"
}

func readJSON(path string, into any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, into) == nil
}

// view is everything the launch of one pane depends on.
type view struct {
	paths   claudePaths
	dir     string
	root    string // main checkout of dir's repository, else dir
	state   userState
	project []projectState // entries for dir, its work tree and its main checkout
	trusted bool
	user    settingsFile
	shared  settingsFile // .claude/settings.json
	local   settingsFile // .claude/settings.local.json
}

func loadView(paths claudePaths, dir string) view {
	v := view{paths: paths, dir: dir, root: dir}
	readJSON(paths.state, &v.state)
	readJSON(filepath.Join(paths.home, "settings.json"), &v.user)

	keys := []string{dir}
	if top, err := gitx.Toplevel(dir); err == nil {
		keys = append(keys, top)
	}
	if main, err := gitx.MainRepoRoot(dir); err == nil {
		keys = append(keys, main)
		v.root = main
	}
	seen := map[string]bool{}
	for _, k := range keys {
		n := normPath(k)
		if seen[n] {
			continue
		}
		seen[n] = true
		for key, ps := range v.state.Projects {
			if normPath(key) == n {
				v.project = append(v.project, ps)
			}
		}
	}
	v.trusted = v.isTrusted(keys)
	// A repository's own settings count only once its folder is trusted, like
	// in Claude Code: until then a clone could approve its own servers.
	if v.trusted {
		readJSON(filepath.Join(dir, ".claude", "settings.json"), &v.shared)
		readJSON(filepath.Join(dir, ".claude", "settings.local.json"), &v.local)
	}
	return v
}

// isTrusted reports whether the user accepted the trust dialog for one of the
// folders or a parent of it.
func (v view) isTrusted(dirs []string) bool {
	trusted := map[string]bool{}
	for key, ps := range v.state.Projects {
		if ps.Trusted {
			trusted[normPath(key)] = true
		}
	}
	for _, d := range dirs {
		for {
			if trusted[normPath(d)] {
				return true
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	return false
}

// policyInForce reports a setup in which replacing a server by an endpoint
// could step around a rule somebody else made: rules that match a server by
// its command no longer see one, and a managed file has exclusive control.
func (v view) policyInForce(env []string) bool {
	for _, f := range []settingsFile{v.user, v.shared, v.local} {
		if len(f.Allowed) > 0 || len(f.Denied) > 0 {
			return true
		}
	}
	for _, name := range []string{"managed-mcp.json", "managed-settings.json"} {
		if _, err := os.Stat(filepath.Join(v.paths.managed, name)); err == nil {
			return true
		}
	}
	lookup := envLookup(env)
	for _, name := range []string{"CLAUDE_CODE_MCP_ALLOWLIST_ENV", "CLAUDE_CODE_SUBPROCESS_ENV_SCRUB"} {
		if val, _ := lookup(name); val == "1" {
			return true
		}
	}
	return false
}

// settingsEnv is the "env" block of the settings files, which Claude Code
// applies to itself and so hands down to its servers.
func (v view) settingsEnv() []string {
	var out []string
	for _, f := range []settingsFile{v.user, v.shared, v.local} {
		for k, val := range f.Env {
			out = append(out, k+"="+val)
		}
	}
	return out
}

// normPath makes two spellings of a folder comparable. Claude Code writes
// forward slashes on Windows, everything else here uses the native ones.
func normPath(p string) string {
	p = filepath.ToSlash(filepath.Clean(p))
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

package mcplazy

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// servers returns the stdio servers Claude Code would start by itself in this
// directory, minus every one this package must not or cannot stand in for.
//
// unasked says Claude Code will not ask about .mcp.json servers in this pane
// (see approvalSkipped).
func (v view) servers(unasked bool) []Server {
	type entry struct {
		raw   json.RawMessage
		scope string
	}
	merged := map[string]entry{}
	for name, raw := range v.state.MCPServers {
		merged[name] = entry{raw: raw}
	}
	for name, raw := range v.projectFile() {
		if v.approved(name, unasked) {
			merged[name] = entry{raw: raw, scope: v.root}
		} else {
			// Claude Code asks about it, or was told no. A user server of the
			// same name must not take its place unasked either.
			delete(merged, name)
		}
	}
	for _, ps := range v.project {
		for name, raw := range ps.MCPServers {
			merged[name] = entry{raw: raw, scope: v.root}
		}
	}

	var out []Server
	for name, e := range merged {
		if def, ok := parseStdio(e.raw); ok {
			out = append(out, Server{Name: name, Def: def, Scope: e.scope})
		}
	}
	out = append(out, v.pluginServers()...)

	kept := out[:0]
	for _, s := range out {
		if !v.disabled(s.Name) {
			kept = append(kept, s)
		}
	}
	return kept
}

// projectFile collects .mcp.json from dir and its parents, the closest wins.
func (v view) projectFile() rawServers {
	out := rawServers{}
	for d := v.dir; ; {
		var f struct {
			MCPServers rawServers `json:"mcpServers"`
		}
		readJSON(filepath.Join(d, ".mcp.json"), &f)
		for name, raw := range f.MCPServers {
			if _, closer := out[name]; !closer {
				out[name] = raw
			}
		}
		parent := filepath.Dir(d)
		if parent == d {
			return out
		}
		d = parent
	}
}

// approved reports whether this .mcp.json server may start on demand.
//
// Trust in the folder comes first. The user's own settings can approve a
// server by name, or all of them, for every folder; in a repository that was
// just cloned that name can stand for any command. Such a server is left to
// Claude Code until the user has accepted its trust dialog.
func (v view) approved(name string, unasked bool) bool {
	files := []settingsFile{v.user, v.shared, v.local}
	for _, f := range files {
		if contains(f.JSONReject, name) {
			return false
		}
	}
	for _, ps := range v.project {
		if contains(ps.JSONReject, name) {
			return false
		}
	}
	if !v.trusted {
		return false
	}
	if unasked || v.user.approves(name) {
		return true
	}
	for _, ps := range v.project {
		if contains(ps.JSONEnabled, name) {
			return true
		}
	}
	return v.shared.approves(name) || v.local.approves(name)
}

func (v view) disabled(name string) bool {
	for _, ps := range v.project {
		if contains(ps.Disabled, name) {
			return true
		}
	}
	return false
}

// pluginServers returns the stdio servers of the enabled plugins, under the
// name Claude Code gives them: "plugin:<plugin>:<server>".
func (v view) pluginServers() []Server {
	enabled := map[string]bool{}
	for _, f := range []settingsFile{v.user, v.shared, v.local} {
		for id, on := range f.EnabledPlugins {
			b, isBool := on.(bool)
			enabled[id] = !isBool || b
		}
	}
	var reg struct {
		Plugins map[string][]pluginInstall `json:"plugins"`
	}
	readJSON(filepath.Join(v.paths.home, "plugins", "installed_plugins.json"), &reg)

	var out []Server
	for id, installs := range reg.Plugins {
		if !enabled[id] {
			continue
		}
		root := v.pickInstall(installs)
		if root == "" {
			continue
		}
		plugin, _, _ := strings.Cut(id, "@")
		vars := map[string]string{
			"CLAUDE_PLUGIN_ROOT": root,
			"CLAUDE_PLUGIN_DATA": filepath.Join(v.paths.home, "plugins", "data", dataDirName(id)),
		}
		for name, raw := range pluginFile(root) {
			// ${user_config.*} is filled from Claude Code's secret store, which
			// is none of this package's business.
			if strings.Contains(string(raw), "${user_config.") {
				continue
			}
			if def, ok := parseStdio(raw); ok {
				out = append(out, Server{Name: "plugin:" + plugin + ":" + name, Def: def, Vars: vars})
			}
		}
	}
	return out
}

type pluginInstall struct {
	Scope       string `json:"scope"`
	InstallPath string `json:"installPath"`
	ProjectPath string `json:"projectPath"`
}

// pickInstall prefers the copy installed for this project over the user's.
func (v view) pickInstall(installs []pluginInstall) string {
	user := ""
	for _, in := range installs {
		if in.ProjectPath == "" {
			user = in.InstallPath
			continue
		}
		if p := normPath(in.ProjectPath); p == normPath(v.dir) || p == normPath(v.root) {
			return in.InstallPath
		}
	}
	return user
}

// pluginFile reads a plugin's servers: .mcp.json at its root, plus whatever
// plugin.json declares inline or by file name.
func pluginFile(root string) rawServers {
	out := rawServers{}
	addFile := func(path string) {
		var wrapped struct {
			MCPServers rawServers `json:"mcpServers"`
		}
		if readJSON(path, &wrapped) && wrapped.MCPServers != nil {
			for n, r := range wrapped.MCPServers {
				out[n] = r
			}
			return
		}
		// Plugins may leave the wrapper out.
		var bare rawServers
		if readJSON(path, &bare) {
			for n, r := range bare {
				out[n] = r
			}
		}
	}
	addFile(filepath.Join(root, ".mcp.json"))

	var manifest struct {
		MCPServers json.RawMessage `json:"mcpServers"`
	}
	readJSON(filepath.Join(root, ".claude-plugin", "plugin.json"), &manifest)
	var addSpec func(raw json.RawMessage)
	addSpec = func(raw json.RawMessage) {
		var file string
		var list []json.RawMessage
		var inline rawServers
		switch {
		case json.Unmarshal(raw, &file) == nil:
			if filepath.IsLocal(file) && strings.HasSuffix(file, ".json") {
				addFile(filepath.Join(root, file))
			}
		case json.Unmarshal(raw, &list) == nil:
			for _, r := range list {
				addSpec(r)
			}
		case json.Unmarshal(raw, &inline) == nil:
			for n, r := range inline {
				out[n] = r
			}
		}
	}
	if len(manifest.MCPServers) > 0 {
		addSpec(manifest.MCPServers)
	}
	return out
}

// dataDirName is how Claude Code names a plugin's data directory:
// "seo@market-place" becomes "seo-market-place".
func dataDirName(id string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return '-'
	}, id)
}

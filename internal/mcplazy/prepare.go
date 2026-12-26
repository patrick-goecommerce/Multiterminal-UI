package mcplazy

import (
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Prepare returns the command line for a Claude Code process whose local MCP
// servers start on demand. env is the process's complete environment.
//
// It never fails: whatever goes wrong, the command line comes back unchanged
// and Claude Code starts its servers itself, as it always did. An earlier
// registration under the same key is ended first. A nil Gateway changes nothing.
func (g *Gateway) Prepare(key string, argv []string, dir string, env []string) []string {
	if g == nil {
		return argv
	}
	g.Release(key)
	set := g.settings()
	if set.AlwaysEager || dir == "" || g.dir == "" {
		return argv
	}
	v := loadView(g.paths(env), dir)
	if v.policyInForce(env) {
		log.Printf("[mcp-lazy] %s: MCP rules are in force, leaving the servers to claude", key)
		return argv
	}
	// Claude Code hands the "env" of its settings down to its servers.
	paneEnv := append(slices.Clone(env), v.settingsEnv()...)
	paneEnv = append(paneEnv, "CLAUDECODE=1", "CLAUDE_PROJECT_DIR="+dir)
	if id := sessionID(argv); id != "" {
		paneEnv = append(paneEnv, "CLAUDE_CODE_SESSION_ID="+id)
	}

	flags := readFlags(argv)
	var servers []Server
	var other rawServers
	switch {
	case flags.strict && len(flags.configs) == 0:
		return argv // "no MCP" stays exactly that
	case flags.strict:
		// A profile: only what its files list, remote servers included.
		servers, other = fromFiles(flags.configs, v.root)
		argv = flags.rest
	case len(flags.configs) > 0:
		return argv // somebody else's own arrangement
	default:
		servers = v.servers(v.approvalSkipped(argv))
	}
	servers = slices.DeleteFunc(servers, func(s Server) bool {
		if !slices.Contains(set.Eager, s.Name) && !slices.Contains(set.Eager, shortName(s.Name)) {
			return false
		}
		if other != nil {
			other[s.Name] = s.raw
		}
		return true
	})
	if len(servers) == 0 {
		return flags.argv
	}
	p, err := g.register(key, dir, paneEnv, servers, other)
	if err != nil {
		log.Printf("[mcp-lazy] %s: %v, leaving the servers to claude", key, err)
		return flags.argv
	}
	log.Printf("[mcp-lazy] %s: %d local MCP server(s) on demand", key, len(servers))
	out := slices.Clone(argv)
	return append(out, "--mcp-config", p.cfgFile)
}

// shortName is the server's own name without the plugin in front, which is
// what a user would type into the settings.
func shortName(name string) string {
	if rest, ok := strings.CutPrefix(name, "plugin:"); ok {
		_, short, _ := strings.Cut(rest, ":")
		return short
	}
	return name
}

// mcpFlags is the MCP part of a command line.
type mcpFlags struct {
	strict  bool
	configs []string
	argv    []string // the original
	rest    []string // without the --mcp-config values
}

func readFlags(argv []string) mcpFlags {
	f := mcpFlags{argv: argv}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--mcp-config":
			// Takes any number of values, up to the next flag.
			for i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
				i++
				f.configs = append(f.configs, argv[i])
			}
			continue
		case strings.HasPrefix(a, "--mcp-config="):
			f.configs = append(f.configs, strings.TrimPrefix(a, "--mcp-config="))
			continue
		case a == "--strict-mcp-config":
			f.strict = true
		}
		f.rest = append(f.rest, a)
	}
	return f
}

// approvalSkipped reports whether Claude Code loads .mcp.json servers without
// asking in this launch: it cannot ask in print mode, and does not in bypass
// mode once the user accepted that mode for good.
func (v view) approvalSkipped(argv []string) bool {
	for i, a := range argv {
		switch a {
		case "-p", "--print":
			return true
		case "--dangerously-skip-permissions":
			return v.user.SkipBypassAsk
		case "--permission-mode":
			if i+1 < len(argv) && argv[i+1] == "bypassPermissions" {
				return v.user.SkipBypassAsk
			}
		}
	}
	return false
}

func sessionID(argv []string) string {
	for i, a := range argv {
		if (a == "--session-id" || a == "--resume") && i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
			return argv[i+1]
		}
	}
	return ""
}

// fromFiles splits the servers of explicitly given config files into stdio
// servers and everything else.
func fromFiles(paths []string, scope string) ([]Server, rawServers) {
	merged := rawServers{}
	for _, path := range paths {
		var f struct {
			MCPServers rawServers `json:"mcpServers"`
		}
		readJSON(path, &f)
		for name, raw := range f.MCPServers {
			merged[name] = raw
		}
	}
	var servers []Server
	for name, raw := range merged {
		if def, ok := parseStdio(raw); ok {
			servers = append(servers, Server{Name: name, Def: def, Scope: scope, raw: raw})
			delete(merged, name)
		}
	}
	return servers, merged
}

// defaultToolTimeout is Claude Code's own limit for a tool call (100000000 ms,
// about 28 hours). An HTTP entry has to state it: without a "timeout" of its
// own a call that stays silent for five minutes is aborted, where the same
// server over stdio gets thirty.
const defaultToolTimeout = 100_000_000

// endpointEntry is what stands in for a stdio server in the pane's config.
func endpointEntry(host, token string, s Server, env []string) map[string]any {
	e := map[string]any{
		"type":    "http",
		"url":     "http://" + host + "/mcp/" + url.PathEscape(s.Name),
		"headers": map[string]string{"Authorization": "Bearer " + token},
		// The list is already cached here; a second cache in Claude Code
		// would only hold on to a port that is gone after a restart.
		"discoveryCache": false,
	}
	timeout := defaultToolTimeout
	if v, ok := envLookup(env)("MCP_TOOL_TIMEOUT"); ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1000 {
			timeout = n
		}
	}
	e["timeout"] = timeout
	if len(s.Def.Timeout) > 0 {
		e["timeout"] = s.Def.Timeout
	}
	if len(s.Def.AlwaysLoad) > 0 {
		e["alwaysLoad"] = s.Def.AlwaysLoad
	}
	return e
}

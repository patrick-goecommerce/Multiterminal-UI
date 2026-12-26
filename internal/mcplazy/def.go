package mcplazy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"runtime"
	"strings"
)

// Def is a stdio server as the user configured it, before any expansion.
type Def struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	// Timeout and AlwaysLoad are Claude Code's own fields; they are copied to
	// the endpoint entry, where they mean the same.
	Timeout    json.RawMessage `json:"timeout,omitempty"`
	AlwaysLoad json.RawMessage `json:"alwaysLoad,omitempty"`
}

// parseStdio returns the definition if raw describes a stdio server.
func parseStdio(raw json.RawMessage) (Def, bool) {
	var d Def
	if err := json.Unmarshal(raw, &d); err != nil {
		return Def{}, false
	}
	if d.Command == "" || (d.Type != "" && d.Type != "stdio") {
		return Def{}, false
	}
	return d, true
}

// Server is one stdio server a pane can use on demand.
type Server struct {
	Name string
	Def  Def
	// Vars are extra variables Claude Code sets for this server
	// (CLAUDE_PLUGIN_ROOT and friends). They are also usable as ${NAME}.
	Vars map[string]string
	// Scope separates the cached tool lists of servers that are defined
	// relative to a project: the same "node ./server.js" is a different server
	// in every repository. Empty for user and plugin servers.
	Scope string
	// raw is the untouched entry of a server read from an explicit file.
	raw json.RawMessage
}

var varRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-([^}]*))?\}`)

// expand replaces ${VAR} and ${VAR:-default} the way Claude Code does: an
// unset variable without a default keeps its literal text.
func expand(s string, lookup func(string) (string, bool)) string {
	if !strings.Contains(s, "${") {
		return s
	}
	return varRef.ReplaceAllStringFunc(s, func(m string) string {
		p := varRef.FindStringSubmatch(m)
		if v, ok := lookup(p[1]); ok {
			return v
		}
		if p[2] != "" {
			return p[3]
		}
		return m
	})
}

// envLookup reads a KEY=VALUE list, last entry wins, ignoring case on Windows.
func envLookup(env []string) func(string) (string, bool) {
	norm := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}
	m := make(map[string]string, len(env))
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok && k != "" {
			m[norm(k)] = v
		}
	}
	return func(k string) (string, bool) {
		v, ok := m[norm(k)]
		return v, ok
	}
}

// command is a server definition ready to run: everything expanded.
type command struct {
	argv    []string
	dir     string
	env     []string // the complete environment
	secrets []string // values that must not appear in a message or the log
}

// resolve expands the definition against a pane's environment.
func (s Server) resolve(dir string, paneEnv []string) command {
	env := append([]string{}, paneEnv...)
	for k, v := range s.Vars {
		env = append(env, k+"="+v)
	}
	lookup := envLookup(env)
	c := command{dir: dir, argv: []string{expand(s.Def.Command, lookup)}}
	for _, a := range s.Def.Args {
		a = expand(a, lookup)
		c.argv = append(c.argv, a)
		c.secrets = append(c.secrets, a)
		if _, v, ok := strings.Cut(a, "="); ok {
			c.secrets = append(c.secrets, v)
		}
	}
	for k, v := range s.Def.Env {
		v = expand(v, lookup)
		env = append(env, k+"="+v)
		c.secrets = append(c.secrets, v)
	}
	c.env = env
	return c
}

// cacheKey identifies the tool list of a server: it changes whenever the
// configuration does. Only the digest is ever written down.
func (s Server) cacheKey(c command) string {
	env := map[string]string{}
	lookup := envLookup(c.env)
	for k := range s.Def.Env {
		env[k], _ = lookup(k)
	}
	data, _ := json.Marshal(struct {
		Scope string
		Argv  []string
		Env   map[string]string
	}{s.Scope, c.argv, env})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// minSecretLen keeps redaction from eating ordinary short words: a value like
// "1" or "true" is not a secret and would blank half of every message.
const minSecretLen = 6

// redact removes every configured value from a server's own error text. The
// text goes to Claude and from there into the pane, and servers like to quote
// the key they were given.
func (c command) redact(s string) string {
	for _, v := range c.secrets {
		if len(v) >= minSecretLen {
			s = strings.ReplaceAll(s, v, "[…]")
		}
	}
	return s
}

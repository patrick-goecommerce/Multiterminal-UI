// Package config – when a pane's local MCP servers start.
package config

import "strings"

// MCPStartSettings is the way out of starting MCP servers on demand.
//
// By default a Claude pane starts none of its local servers; the first call
// of a tool starts the one server it belongs to, and ten minutes without a
// call end it again (see internal/mcplazy). The zero value is that default.
type MCPStartSettings struct {
	// AlwaysEager gives every server back to Claude Code, which starts all of
	// them with the pane.
	AlwaysEager bool `yaml:"always_eager" json:"always_eager"`
	// EagerServers do so for single servers, by name. It is for one that keeps
	// something in memory between calls and cannot take a restart.
	EagerServers []string `yaml:"eager_servers" json:"eager_servers"`
}

// normalizeMCPStart drops empty and repeated names.
func normalizeMCPStart(s *MCPStartSettings) {
	seen := map[string]bool{}
	names := []string{}
	for _, n := range s.EagerServers {
		if n = strings.TrimSpace(n); n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	s.EagerServers = names
}

package config

import (
	"slices"
	"testing"
)

func TestMCPStart_OnDemandUnlessChosenOtherwise(t *testing.T) {
	c := DefaultConfig()
	if c.MCPStart.AlwaysEager || len(c.MCPStart.EagerServers) != 0 {
		t.Fatalf("default = %+v, want everything on demand", c.MCPStart)
	}
	s := MCPStartSettings{AlwaysEager: true, EagerServers: []string{" a ", "", "a", "b"}}
	normalizeMCPStart(&s)
	if !s.AlwaysEager || !slices.Equal(s.EagerServers, []string{"a", "b"}) {
		t.Fatalf("normalized = %+v", s)
	}
}

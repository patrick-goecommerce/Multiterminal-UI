package hub

import "github.com/patrick-goecommerce/Multiterminal-UI/internal/terminal"

// A session's MCP servers.
//
// They start on demand as children of this host instead of all at once as
// children of the agent, so the host has to end them wherever the agent's own
// process ends: on close, on suspend and on an exit nobody asked for. One
// place for all launches (window, daemon, CLI, MCP, wake) is what makes the
// behaviour the same in every pane.

// prepareMCP returns the command line to start a session's process with.
func (h *Embedded) prepareMCP(id int, spec CreateSpec, argv, env []string) []string {
	if h.mcp == nil {
		return argv
	}
	return h.mcp.PrepareSession(id, spec.Mode, argv, spec.Dir, terminal.SessionEnv(env))
}

func (h *Embedded) releaseMCP(id int) {
	if h.mcp != nil {
		h.mcp.ReleaseSession(id)
	}
}

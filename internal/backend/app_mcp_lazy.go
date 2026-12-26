package backend

import (
	"fmt"
	"sync/atomic"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/mcplazy"
)

// MCP servers on demand (internal/mcplazy), the window's half.
//
// Whoever owns the sessions owns their MCP servers. In embedded mode that is
// this window, and its host uses the gateway below. In daemon mode mtuid has a
// gateway of its own, and this one is left with the chats, whose claude
// processes always belong to the window.

// lazyMCP is what the window keeps for it.
type lazyMCP struct {
	gw    *mcplazy.Gateway // nil only in tests that build an AppService by hand
	chats atomic.Int64     // numbers the chat processes
}

func (a *AppService) newMCPGateway() *mcplazy.Gateway {
	return mcplazy.New(mcplazy.Options{
		Dir: mcplazy.DefaultDir(),
		// Read per launch, so the settings dialog applies to the next pane.
		Settings: func() mcplazy.Settings {
			return mcplazy.Settings{
				AlwaysEager: a.cfg.MCPStart.AlwaysEager,
				Eager:       a.cfg.MCPStart.EagerServers,
			}
		},
	})
}

// prepareChatMCP rewrites a chat's command line and returns what to call once
// its process is gone. The key is new for every process: a chat that restarts
// can overlap with the one it replaces.
func (a *AppService) prepareChatMCP(path string, args []string, dir string, env []string) ([]string, func()) {
	if a.mcpLazy.gw == nil {
		return args, func() {}
	}
	key := fmt.Sprintf("chat%d", a.mcpLazy.chats.Add(1))
	argv := a.mcpLazy.gw.Prepare(key, append([]string{path}, args...), dir, env)
	return argv[1:], func() { a.mcpLazy.gw.Release(key) }
}

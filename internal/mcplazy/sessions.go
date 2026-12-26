package mcplazy

import (
	"strconv"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/launch"
)

// PrepareSession is Prepare for a session of the hub. Only the modes backed by
// the claude CLI understand the flag.
func (g *Gateway) PrepareSession(id int, mode string, argv []string, dir string, env []string) []string {
	if !launch.IsClaudeMode(mode) || len(argv) == 0 {
		return argv
	}
	return g.Prepare(sessionKey(id), argv, dir, env)
}

// ReleaseSession ends the servers of a session that exited, sleeps or closed.
func (g *Gateway) ReleaseSession(id int) { g.Release(sessionKey(id)) }

func sessionKey(id int) string { return "s" + strconv.Itoa(id) }

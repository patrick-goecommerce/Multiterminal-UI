//go:build !windows

package mcplazy

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// buildCmd resolves the program against the PATH the server gets, not the one
// this process has.
func buildCmd(c command) *exec.Cmd {
	name := c.argv[0]
	if !strings.Contains(name, "/") {
		path, _ := envLookup(c.env)("PATH")
		for _, dir := range filepath.SplitList(path) {
			if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
				name = p
				break
			}
		}
	}
	cmd := exec.Command(name, c.argv[1:]...)
	cmd.Dir, cmd.Env = c.dir, c.env
	return cmd
}

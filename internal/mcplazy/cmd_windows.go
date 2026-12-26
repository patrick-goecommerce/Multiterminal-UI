//go:build windows

package mcplazy

import (
	"os/exec"
	"regexp"
	"strings"
	"syscall"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/terminal"
)

// buildCmd starts a real executable directly and everything else (npx and the
// other .cmd shims) through COMSPEC, by the same rule as a pane's own command.
func buildCmd(c command) *exec.Cmd {
	argv, viaShell := terminal.ResolveWindowsArgv(c.argv, c.env)
	cmd := exec.Command(argv[0], argv[1:]...)
	if viaShell {
		// Go quotes for the C runtime, which cmd.exe does not follow: a "&" or
		// "%" in an argument would be read as syntax.
		cmd = exec.Command(argv[0])
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: shellLine(argv[0], argv[2:])}
	}
	cmd.Dir, cmd.Env = c.dir, c.env
	return cmd
}

var cmdMeta = regexp.MustCompile(`[()\][%!^"` + "`" + `<>&|;, *?]`)

// shellLine builds `cmd /d /s /c "program args"` with every argument quoted
// for the program and then escaped for cmd.exe.
func shellLine(comspec string, argv []string) string {
	parts := make([]string, len(argv))
	// A program name splits at a space even behind a caret, so it is quoted
	// for cmd.exe and left unescaped.
	parts[0] = `"` + argv[0] + `"`
	for i, a := range argv[1:] {
		parts[i+1] = cmdMeta.ReplaceAllString(quoteArg(a), "^$0")
	}
	return syscall.EscapeArg(comspec) + ` /d /s /c "` + strings.Join(parts, " ") + `"`
}

// quoteArg always quotes; syscall.EscapeArg leaves simple words bare, and a
// bare word followed by an escaped space would fall apart in cmd.exe.
func quoteArg(a string) string {
	if q := syscall.EscapeArg(a); strings.HasPrefix(q, `"`) {
		return q
	} else if strings.HasSuffix(a, `\`) {
		n := len(a) - len(strings.TrimRight(a, `\`))
		return `"` + q + strings.Repeat(`\`, n) + `"`
	} else {
		return `"` + q + `"`
	}
}

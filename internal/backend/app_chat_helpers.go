package backend

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/procs"
)

// wrapClaudeCmd wraps the claude path with COMSPEC on Windows (.cmd shim),
// otherwise runs it directly.
func wrapClaudeCmd(path string, args []string) *exec.Cmd {
	return wrapClaudeCmdContext(context.Background(), path, args)
}

// wrapChatCmd is wrapClaudeCmd for the chat argv. cmd.exe strips the outer
// quotes of everything after /c once more than one token is quoted, so a claude
// path and an --mcp-config path that both contain spaces would not start.
// Behind "call" the line does not begin with a quote and stays intact.
func wrapChatCmd(path string, args []string) *exec.Cmd {
	if runtime.GOOS == "windows" && strings.Contains(path, " ") && strings.Contains(strings.Join(args, ""), " ") {
		return wrapClaudeCmd("call", append([]string{path}, args...))
	}
	return wrapClaudeCmd(path, args)
}

// wrapClaudeCmdContext is wrapClaudeCmd bound to a context, so the caller can
// enforce a timeout / cancellation on the spawned process.
func wrapClaudeCmdContext(ctx context.Context, path string, args []string) *exec.Cmd {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			comspec = `C:\Windows\System32\cmd.exe`
		}
		full := append([]string{"/c", path}, args...)
		cmd = exec.CommandContext(ctx, comspec, full...)
	} else {
		cmd = exec.CommandContext(ctx, path, args...)
	}
	// Suppress the console window Windows would otherwise allocate for the
	// cmd.exe/claude child of this GUI app — chat sessions and pane-name
	// generation spawn claude outside the PTY. No-op on non-Windows; same
	// pattern every git/gh spawn in this package uses.
	hideConsole(cmd)
	// On a timeout or cancel, end claude and everything under it. The context
	// alone kills only cmd.exe, and the naming call's timeout then did
	// nothing: claude kept running and Wait kept waiting for it.
	procs.KillTreeOnCancel(cmd)
	return cmd
}

// jsonQuote returns a JSON-quoted string literal (with surrounding quotes).
func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

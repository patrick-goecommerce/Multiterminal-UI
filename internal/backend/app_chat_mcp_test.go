package backend

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/config"
)

// argRecorder is a stand-in claude that writes each argument on its own line.
// It sits in a directory with a space, like a user profile with a space in its
// name: that is where the cmd.exe wrapper used to break a quoted argument.
func argRecorder(t *testing.T) (shim, argsFile string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "with space")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	argsFile = filepath.Join(dir, "args.txt")
	name, body := "claude", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$0.tmp\" && mv \"$0.tmp\" \"$(dirname \"$0\")/args.txt\"\n"
	if runtime.GOOS == "windows" {
		name, body = "claude.cmd", strings.Join([]string{
			"@echo off",
			`set "D=%~dp0"`,
			":next",
			`if "%~1"=="" goto done`,
			`>>"%D%args.tmp" echo %~1`,
			"shift /1",
			"goto next",
			":done",
			`ren "%D%args.tmp" args.txt`,
			"",
		}, "\r\n")
	}
	shim = filepath.Join(dir, name)
	if err := os.WriteFile(shim, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return shim, argsFile
}

// startedChatArgs warms the conversation and returns what claude was given.
func startedChatArgs(t *testing.T, a *AppService, dir, convID, argsFile string) []string {
	t.Helper()
	if err := a.WarmChatSession(dir, convID); err != nil {
		t.Fatalf("WarmChatSession: %v", err)
	}
	defer a.CloseChatSession(convID)
	deadline := time.Now().Add(20 * time.Second)
	for {
		if data, err := os.ReadFile(argsFile); err == nil {
			return strings.Split(strings.TrimRight(strings.ReplaceAll(string(data), "\r", ""), "\n"), "\n")
		}
		if time.Now().After(deadline) {
			t.Fatal("claude stand-in never recorded its arguments")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func mcpFlags(args []string) []string {
	if i := slices.Index(args, "--strict-mcp-config"); i >= 0 {
		return args[i:]
	}
	return nil
}

func TestChatStartsWithItsMCPProfile(t *testing.T) {
	cfgFile := filepath.Join(t.TempDir(), "my servers.json")
	if err := os.WriteFile(cfgFile, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	named := []string{"--strict-mcp-config", "--mcp-config", cfgFile}
	strict := []string{"--strict-mcp-config"}
	cases := []struct {
		name, chosen, def string
		legacy            bool // conversation saved without a profile
		want              []string
	}{
		{name: "pane profile", chosen: "Web", want: named},
		{name: "pane chose none", chosen: "none", def: "Web", want: strict},
		{name: "pane chose all servers", chosen: "", def: "Web", want: nil},
		{name: "no recorded profile takes the default", legacy: true, def: "Web", want: named},
		{name: "no profile anywhere", legacy: true, want: nil},
		{name: "deleted profile loads nothing", chosen: "Gone", want: strict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shim, argsFile := argRecorder(t)
			a := newTestApp()
			a.resolvedClaudePath = shim
			a.cfg.MCPProfiles = []config.MCPProfile{{Name: "Web", ConfigPath: cfgFile}}
			a.cfg.DefaultMCPProfile = tc.def
			dir := t.TempDir()
			conv, err := a.CreateConversation("claude", "", dir, "plan", "", tc.chosen)
			if err != nil {
				t.Fatal(err)
			}
			if tc.legacy {
				conv.MCPProfile = nil
				if err := saveConversation(dir, conv); err != nil {
					t.Fatal(err)
				}
			}

			args := startedChatArgs(t, a, dir, conv.ID, argsFile)

			if got := mcpFlags(args); !slices.Equal(got, tc.want) {
				t.Errorf("MCP flags = %q, want %q", got, tc.want)
			}
			// Without a profile the call is exactly what it was before.
			if tc.want == nil {
				if base := buildChatArgs("", "plan", ""); !slices.Equal(args, base) {
					t.Errorf("args = %q, want %q", args, base)
				}
			}
		})
	}
}

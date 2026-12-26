//go:build windows

package mcplazy

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// npx and friends are .cmd files: cmd.exe reads the line before the program
// does, and must not see syntax in an argument.
func TestShimArgumentsSurviveCmd(t *testing.T) {
	dir := t.TempDir()
	// The shim hands its arguments to a real program, as npm's do.
	shim := "@echo off\r\n\"" + os.Args[0] + "\" -test.run=TestPrintArgs -- %*\r\n"
	if err := os.WriteFile(filepath.Join(dir, "my shim.cmd"), []byte(shim), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-y", "@scope/pkg", "two words", `C:\with space\`, "https://x.invalid/?a=1&b=2", "50%", `quo"te`}
	cmd := buildCmd(command{
		argv: append([]string{"my shim"}, args...), dir: dir,
		env: append(os.Environ(), "PATH="+dir, "PRINT_ARGS=1"),
	})
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, a := range args {
		if !strings.Contains(string(out), "<"+a+">") {
			t.Errorf("%q did not arrive in:\n%s", a, out)
		}
	}
}

func TestPrintArgs(t *testing.T) {
	if os.Getenv("PRINT_ARGS") == "" {
		t.Skip("helper")
	}
	for _, a := range os.Args {
		os.Stdout.WriteString("<" + a + ">\n")
	}
}

// The owner of the panes dies without any cleanup. The job object has to take
// the servers with it.
func TestCrashLeavesNoServer(t *testing.T) {
	r := newRig(t, map[string]string{"FAKE_STUBBORN": "1"})
	host := exec.Command(os.Args[0], "-test.run=TestCrashHost$")
	host.Env = append(os.Environ(), "CRASH_HOME="+r.home, "CRASH_DIR="+r.dir)
	out, _ := host.StdoutPipe()
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() && !strings.Contains(lines.Text(), "server is up") {
	}
	r.waitRunning(1)
	_ = host.Process.Kill()
	_ = host.Wait()
	r.waitRunning(0)
}

func TestCrashHost(t *testing.T) {
	home := os.Getenv("CRASH_HOME")
	if home == "" {
		t.Skip("helper")
	}
	g := New(Options{Dir: t.TempDir()})
	g.paths = func([]string) claudePaths {
		return claudePaths{home: filepath.Join(home, ".claude"), state: filepath.Join(home, ".claude.json"), managed: home}
	}
	argv := g.Prepare("s1", []string{"claude"}, os.Getenv("CRASH_DIR"), os.Environ())
	callTool(t, readEntries(t, argv[len(argv)-1])["fake"], "ping", nil)
	os.Stdout.WriteString("server is up\n")
	select {}
}

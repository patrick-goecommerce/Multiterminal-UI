//go:build windows

package terminal

import (
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// When the pane's root process ends by itself (claude /exit, a crash), whatever
// it left running has no owner and no window. That is the dev server an agent
// started, or an MCP server. They used to live until the pane was closed, which
// on a machine with a few dozen panes meant tens of gigabytes of dead weight.
func TestExitOfRootEndsOrphanedChildren(t *testing.T) {
	s := NewSession(4, 24, 80)
	// The first ping is started detached and outlives cmd.exe, which leaves it
	// without a parent. The second one keeps cmd.exe alive long enough to look
	// the first up.
	line := "start /b ping -n 61 127.0.0.1 >nul & ping -n 3 127.0.0.1 >nul"
	if err := s.Start([]string{"cmd.exe", "/c", line}, t.TempDir(), nil); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Close()

	orphan := childProcessOf(t, s.Pid())
	if orphan == 0 {
		t.Fatal("no child process found below the session process")
	}
	defer func() {
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(orphan), "/F").Run()
	}()

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		exited := s.Status == StatusExited
		s.mu.Unlock()
		if exited {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	gone := time.Now().Add(5 * time.Second)
	for time.Now().Before(gone) {
		if imageName(t, orphan) == "" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("orphaned child pid %d survived the exit of the session's root process", orphan)
}

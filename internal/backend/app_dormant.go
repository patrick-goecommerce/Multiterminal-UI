package backend

import "github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"

// Panes restored asleep (issue #228).
//
// After a restart only the visible tab's panes start. The others exist on the
// host without a process, so everything keyed by the session (queue, issue
// link, worktree state) works on them, and the first look at their tab wakes
// them through ResumeSession like any sleeping pane.

// createSession spawns a session and streams its output to the frontend.
func (a *AppService) createSession(argv []string, dir string, rows int, cols int, mode string) int {
	return a.openSession(argv, dir, rows, cols, mode, false)
}

// CreateSleepingSession prepares a session without starting its process and
// returns its ref, or the zero ref if the host refused it. ResumeSession
// starts it with argv as given.
func (a *AppService) CreateSleepingSession(argv []string, dir string, rows int, cols int, mode string) hub.Ref {
	return a.ref(a.openSession(argv, dir, rows, cols, mode, true))
}

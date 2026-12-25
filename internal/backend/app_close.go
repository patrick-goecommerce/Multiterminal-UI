package backend

import (
	"errors"
	"log"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
)

// closeSession terminates a session and removes it.
// The session is closed asynchronously but removed from the map only
// after Close() completes, ensuring streamOutput drains all buffered
// data before the session is gone.
func (a *AppService) closeSession(id int) {
	if a.host == nil {
		return
	}
	// Only ErrNoSession means the session is gone. hasSession folds every Get
	// failure into false, so over the daemon a timeout or reset connection
	// looked like an absent session and skipped the Close below, leaving an
	// agent running with no pane (#206).
	_, err := a.host.Get(id)
	if errors.Is(err, hub.ErrNoSession) {
		return
	}
	if err != nil {
		log.Printf("[close] session %d: lookup failed, closing anyway: %v", id, err)
	}
	// Report "close" progress before removing the issue link
	a.reportIssueProgress(id, progressClose, a.getSessionCost(id))

	go func() {
		a.closeOnHost(id)
		a.mu.Lock()
		delete(a.launches, id)
		delete(a.finishStates, id)
		delete(a.sessionIssues, id)
		delete(a.sessionMode, id)
		a.mu.Unlock()
		a.worktreeStateMu.Lock()
		delete(a.worktreeState, id)
		delete(a.lastProbedCwd, id)
		a.worktreeStateMu.Unlock()
		// Clean up per-session activity tracking to prevent memory leak
		cleanupActivityTracking(id)
		cleanupNameTracking(id)
	}()
}

// closeOnHost ends the session on the host, retrying a failed Close once.
//
// The host kills the whole process tree before closing and blocks until the
// process is gone, so the output pump has drained first. Killing the tree
// matters because Close only ends the root process; once it is gone taskkill
// /T can no longer reach its descendants (#185).
func (a *AppService) closeOnHost(id int) {
	err := a.host.Close(id)
	if err == nil || errors.Is(err, hub.ErrNoSession) {
		return // closed, or already gone on the host
	}
	log.Printf("[close] session %d: close failed, retrying once: %v", id, err)
	if retryErr := a.host.Close(id); retryErr != nil && !errors.Is(retryErr, hub.ErrNoSession) {
		log.Printf("[close] session %d: close failed again: %v", id, retryErr)
	}
}

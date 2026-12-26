package terminal

// StartAsleep puts a session that has never run into the suspended state, so
// its first process starts with Resume instead of Start.
//
// It is how a restore holds a pane whose tab nobody opened yet: identity,
// screen and output channel exist, the process does not. The state is the one
// FinishSuspend leaves behind (done closed, a wake channel armed, no cmd and
// no PTY), so Close, WaitAwake and Resume need no second case for it.
//
// It reports false when the session already ran or was closed.
func (s *Session) StartAsleep(dir string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sus.closed || s.cmd != nil || s.sus.gen != 0 || s.Status != StatusRunning {
		return false
	}
	s.Dir = dir
	s.Status = StatusSuspended
	s.sus.wake = make(chan struct{})
	close(s.done)
	return true
}

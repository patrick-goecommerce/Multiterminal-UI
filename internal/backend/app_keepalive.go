package backend

var claudeKeepAliveModes = map[string]bool{"claude": true, "claude-auto": true, "claude-yolo": true}

// firstClaudeSessionID returns the oldest still-running Claude session
// (mode claude/claude-auto/claude-yolo), or -1 if none exists. Session IDs
// are monotonically increasing, so the lowest ID among tracked sessions is
// the first one created. Unlike scanning a single window's local tab state,
// this looks across every session the backend knows about — including ones
// living in a detached secondary window — since AppService is shared by the
// whole process regardless of how many OS windows are open.
func (a *AppService) firstClaudeSessionID() int {
	a.mu.Lock()
	defer a.mu.Unlock()

	best, awake := -1, false
	for id, mode := range a.sessionMode {
		if !claudeKeepAliveModes[mode] {
			continue
		}
		s, err := a.host.Get(id)
		if err != nil {
			continue
		}
		// A pane without a process cannot take the greeting, so it only counts
		// while there is no other: it still means "a Claude pane exists".
		if up := !s.Asleep(); best == -1 || (up && !awake) || (up == awake && id < best) {
			best, awake = id, up
		}
	}
	return best
}

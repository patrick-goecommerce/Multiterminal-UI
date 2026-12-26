// Package config – session state persistence.
//
// Saves and restores the user's tab/pane layout between runs so they can
// pick up exactly where they left off.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// SessionState is the top-level structure serialised to disk.
type SessionState struct {
	ActiveTab int        `json:"active_tab"`
	Tabs      []SavedTab `json:"tabs"`
}

// SavedTab captures a single tab's layout.
type SavedTab struct {
	Name     string      `json:"name"`
	Dir      string      `json:"dir"`
	FocusIdx int         `json:"focus_idx"`
	Panes    []SavedPane `json:"panes"`
	// ColFractions/RowFractions are the pane-grid's relative column-width /
	// row-height weights (see PaneGrid.svelte resize handles). Only applied
	// on restore if their length matches the tab's derived grid shape;
	// otherwise the grid falls back to equal fractions.
	ColFractions []float64 `json:"col_fractions,omitempty"`
	RowFractions []float64 `json:"row_fractions,omitempty"`
	// FocusOrder is the focus layout's arrangement: indices into Panes, most
	// recently used first (0 and 1 are the big slots). Absent for a tab that
	// never had one; the frontend then falls back to the pane order.
	FocusOrder []int `json:"focus_order,omitempty"`
}

// SavedPane captures enough information to re-launch a single pane.
type SavedPane struct {
	Name            string `json:"name"`
	Mode            int    `json:"mode"`                        // integer index into frontend MODE_TO_INDEX / INDEX_TO_MODE (see frontend/src/lib/claude.ts)
	Model           string `json:"model"`                       // model label (empty for shell)
	IssueNumber     int    `json:"issue_number,omitempty"`      // linked GitHub issue number
	IssueBranch     string `json:"issue_branch,omitempty"`      // branch created for issue
	WorktreePath    string `json:"worktree_path,omitempty"`     // pane worktree CWD (restore MUST use this as session dir)
	WorktreeBranch  string `json:"worktree_branch,omitempty"`   // terminal/<name>
	TargetBranch    string `json:"target_branch,omitempty"`     // merge-back target
	ZoomDelta       int    `json:"zoom_delta,omitempty"`        // per-pane font zoom offset
	Display         string `json:"display,omitempty"`           // "chat" for chat panes; empty/"terminal" otherwise
	ConversationID  string `json:"conversation_id,omitempty"`   // chat conversation id (when Display=="chat")
	ClaudeSessionID string `json:"claude_session_id,omitempty"` // pinned claude session id; resumed on restore + terminal⇄chat toggle
	// ClaudeSessionNew: ClaudeSessionID was pinned for a pane that never ran, so
	// there is no conversation to resume and the start has to create it.
	ClaudeSessionNew bool   `json:"claude_session_new,omitempty"`
	UserRenamed      bool   `json:"user_renamed,omitempty"`   // true if the user manually named the pane (suppresses auto-naming)
	MCPProfile       string `json:"mcp_profile,omitempty"`    // MCP profile name chosen at launch ("" = all global servers, "none" = zero); see config.MCPProfile
	ActivitySince    int64  `json:"activity_since,omitempty"` // unix seconds when the current activity state began; survives a restart so the pane keeps its duration
	ActivityState    string `json:"activity_state,omitempty"` // the activity ActivitySince belongs to ("done", "idle", …); the seed is honoured on restore only if the pane confirms this same state first
	// SessionID is the pane's session as the frontend holds it, "hub:id". It
	// only means anything while that session is still alive, which is the
	// case exactly when the session daemon owns it (session_host: daemon): the
	// restore then re-attaches to the running agent instead of launching a
	// second one. With the in-process host the session died with the window
	// and the ref names nothing, which is why the restore checks it against
	// ListLiveSessions.
	SessionID PaneSessionRef `json:"session_id,omitempty"`
	// AutoName is the name MTUI generated from the first prompt, AgentName the
	// one the agent gave the session itself (Claude Code's session_name). Both
	// are kept so a restored pane is not back to its launch name until the
	// agent reports again.
	AutoName  string `json:"auto_name,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
}

// PaneSessionRef is a hub.Ref in its string form. It is a string here rather
// than the hub type because config sits below hub and should not pull in the
// PTY code to hold one field.
//
// Files written before refs carried a hub have a bare number in this field.
// It loads as that number in string form, which hub.ParseRef reads as a
// legacy ref without a hub.
type PaneSessionRef string

// UnmarshalJSON accepts the string form and the legacy number.
func (r *PaneSessionRef) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*r = PaneSessionRef(s)
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("session_id: want a string or a number, got %s", b)
	}
	*r = ""
	if n > 0 {
		*r = PaneSessionRef(strconv.Itoa(n))
	}
	return nil
}

// sessionPath returns the path to ~/.multiterminal-session.json.
func sessionPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".multiterminal-session.json")
}

// SaveSession writes the session state to disk.
func SaveSession(state SessionState) error {
	p := sessionPath()
	if p == "" {
		return nil
	}
	return saveSessionTo(p, state)
}

// LoadSession reads a previously saved session state from disk.
// Returns nil if no session file exists or it cannot be parsed.
func LoadSession() *SessionState {
	p := sessionPath()
	if p == "" {
		return nil
	}
	return loadSessionFrom(p)
}

// ClearSession removes the session file from disk.
func ClearSession() {
	p := sessionPath()
	if p != "" {
		os.Remove(p)
	}
}

// RemoveTab removes the first tab matching name from the session file.
// Returns (true, nil) if found and removed, (false, nil) if not found,
// or (false, err) on read/write failure.
func RemoveTab(name string) (bool, error) {
	return removeTabFrom(sessionPath(), name)
}

// removeTabFrom is the testable core, operating on an explicit path.
func removeTabFrom(path string, name string) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var state SessionState
	if err := json.Unmarshal(data, &state); err != nil {
		return false, err
	}

	idx := -1
	for i, t := range state.Tabs {
		if t.Name == name {
			idx = i
			break
		}
	}
	if idx == -1 {
		return false, nil
	}

	state.Tabs = append(state.Tabs[:idx], state.Tabs[idx+1:]...)
	if len(state.Tabs) == 0 {
		state.ActiveTab = 0
	} else if state.ActiveTab >= len(state.Tabs) {
		state.ActiveTab = len(state.Tabs) - 1
	}

	return true, saveSessionTo(path, state)
}

// saveSessionTo is the testable core for SaveSession.
func saveSessionTo(path string, state SessionState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// loadSessionFrom is the testable core for LoadSession.
func loadSessionFrom(path string) *SessionState {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var state SessionState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil
	}
	if len(state.Tabs) == 0 {
		return nil
	}
	return &state
}

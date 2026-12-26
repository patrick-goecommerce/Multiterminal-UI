package hub

import (
	"errors"
	"fmt"
	"log"
	"time"
)

// The keep-alive.
//
// An agent CLI that sits idle long enough stops being useful: its session goes
// cold. The keep-alive sends a short message after a stretch of silence, so
// the pane is warm when its owner comes back.
//
// It runs on the host, and that is the whole point. In a window it stops the
// moment the window closes, which is precisely the stretch it exists for: a
// daemon holding agents overnight with nobody watching is the case where a
// session goes cold unnoticed. It also has to see every session, not one
// window's, and the host is the only thing that does.
//
// What stays with the window: creating a pane when none exists. That adds a
// pane to a tab, which is a thing only a window has.

// KeepAlive is the policy for one tick, as the caller sees it now.
type KeepAlive struct {
	// Every is how long a session may be silent before it is nudged. Zero
	// turns the keep-alive off.
	Every time.Duration
	// Message is what gets typed. An empty message turns it off: sending a
	// bare Return into an agent is not a keep-alive, it is a stray keystroke.
	Message string
	// Modes are the session modes eligible for a nudge. It is data rather than
	// a rule this package knows, because which CLIs need one is launch policy
	// and the host has no opinion about agents.
	Modes []string
}

// off reports whether this policy does nothing.
func (k KeepAlive) off() bool {
	return k.Every <= 0 || k.Message == "" || len(k.Modes) == 0
}

// keepAlivePoll is how often the host looks, independent of the configured
// interval. Checking only once per interval would mean a pane crossing the
// threshold waits up to another full interval, which for a multi-hour setting
// is most of a working day.
const keepAlivePoll = time.Minute

// keepAliveLoop nudges an idle agent for as long as the host lives.
func (h *Embedded) keepAliveLoop() {
	ticker := time.NewTicker(keepAlivePoll)
	defer ticker.Stop()
	var lastPing time.Time
	for {
		select {
		case <-h.stop:
			return
		case now := <-ticker.C:
			if id, ok := h.keepAliveTarget(now, lastPing); ok {
				h.sendKeepAlive(id)
				lastPing = now
			}
		}
	}
}

// keepAliveTarget picks the session to nudge, if any.
//
// The oldest eligible session wins: IDs are handed out in order, so the lowest
// one is the pane that has been open longest, and nudging a different pane
// each time would scatter the message across a workspace.
func (h *Embedded) keepAliveTarget(now, lastPing time.Time) (int, bool) {
	policy := h.keepAlive()
	if policy.off() {
		return 0, false
	}
	// Do not nudge twice within one interval, whatever the sessions look like.
	if !lastPing.IsZero() && now.Sub(lastPing) < policy.Every {
		return 0, false
	}

	eligible := make(map[string]bool, len(policy.Modes))
	for _, m := range policy.Modes {
		eligible[m] = true
	}

	target := 0
	var newest time.Time
	for _, s := range h.List() {
		// Anything that produced output counts towards the silence, including
		// a shell: somebody working in the next pane is not idle.
		if s.LastOutputAt.After(newest) {
			newest = s.LastOutputAt
		}
		if s.Status != StatusRunning || !eligible[s.Mode] || !safeToNudge(s) {
			continue
		}
		if target == 0 || s.ID < target {
			target = s.ID
		}
	}
	if target == 0 {
		return 0, false
	}
	// Silence is measured across every session, not just the target's: a
	// message typed into a pane nobody left is noise.
	if !newest.IsZero() && now.Sub(newest) < policy.Every {
		return 0, false
	}
	return target, true
}

// safeToNudge reports whether typing into a session can only ever mean "hello".
//
// The message is followed by a Return, and a Return is an answer: a pane
// waiting on "Do you want to proceed? 1. Yes" takes it as the highlighted
// choice. A keep-alive fires after hours of silence, which is exactly how long
// an unanswered prompt sits there, so only a pane at rest qualifies.
//
// A session an agent opened is not the user's to greet either. Its owner reads
// its screen and waits on its state, and a stray turn lands in the middle of
// somebody else's conversation.
func safeToNudge(s SessionSummary) bool {
	if s.Origin == OriginAgent {
		return false
	}
	// A record that still waits for its owner (permission, question, unseen
	// error or done) would be overwritten as seen by the greeting's reply.
	if s.Attention.Rank <= RankDone {
		return false
	}
	return s.Activity == ActivityIdle || s.Activity == ActivityDone
}

// sendKeepAlive types the message and submits it, the same way the queue does
// and for the same reason: an agent's redraw can swallow a Return that arrives
// in the same write as the text.
func (h *Embedded) sendKeepAlive(id int) {
	policy := h.keepAlive()
	// Switched off since keepAliveTarget looked: without a message, nudge would
	// still submit a bare Return.
	if policy.off() {
		return
	}
	if err := h.nudge(id, policy.Message); err != nil {
		log.Printf("[keepalive] session %d: %v", id, err)
		return
	}
	log.Printf("[keepalive] nudged session %d after %s of silence", id, policy.Every)
}

// Nudge implements Host. The caller decides it is time, so safeToNudge is not
// consulted here.
func (h *Embedded) Nudge(id int) error {
	if _, err := h.lookup(id); err != nil {
		return err
	}
	msg := h.keepAlive().Message
	if msg == "" {
		return errors.New("keep-alive has no message")
	}
	return h.nudge(id, msg)
}

// nudge types the message and submits it, then marks the turn.
//
// The turn it starts is announced before the first keystroke: the agent's
// UserPromptSubmit can arrive before the write returns. A nudge that did not
// get through takes the announcement back, or the next real turn would be
// taken for the greeting's and get no briefing.
func (h *Embedded) nudge(id int, message string) error {
	h.desk.turns.expectKeepAlive(id)
	if err := h.Write(id, []byte(message)); err != nil {
		h.desk.turns.cancelKeepAlive(id)
		return err
	}
	time.Sleep(enterDelay)
	if err := h.Write(id, []byte("\r")); err != nil {
		h.desk.turns.cancelKeepAlive(id)
		return fmt.Errorf("submitting: %w", err)
	}
	// The reply to a greeting is not something to answer: it settles as done
	// and seen instead of an hourly question in every pane.
	h.attention.keepAlive(id)
	return nil
}

// keepAlive reads the current policy, or a zero value when none was
// configured. It is read per tick rather than captured once, so a setting
// changed in a running app applies without restarting anything.
func (h *Embedded) keepAlive() KeepAlive {
	if h.keepAliveFn == nil {
		return KeepAlive{}
	}
	return h.keepAliveFn()
}

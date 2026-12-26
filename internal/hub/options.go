package hub

import "context"

// How a host is configured.
//
// Split out of embedded.go for the file-size rule. Every field here answers
// the same question: which of the jobs that belong to whoever owns the
// sessions does this particular host do? A daemon says yes to all of them; a
// window says yes only while the sessions are its own; a test says no to all
// of them and drives the host by hand.

// Options configures an Embedded host.
type Options struct {
	// HubID identifies this host to clients. Pass a persisted value so a
	// restarted daemon keeps its identity; empty generates a fresh one.
	HubID string
	// Version is reported to clients, for the protocol/version check.
	Version string
	// RingBytes is the per-session replay buffer. Zero means DefaultRingBytes;
	// a negative value switches replay off while still counting offsets.
	RingBytes int
	// Scrollback says how many scrolled-off lines a replay reaches back beyond
	// the ring. It is read when a session starts and should be what a pane
	// keeps itself, or a rebuilt pane comes back with less than it had. Nil or
	// zero means DefaultScrollback.
	Scrollback func() int
	// Sink receives session events. Nil discards them.
	Sink EventSink
	// Scan turns on the host's own activity scan. It has to be on wherever
	// the sessions are: a host whose client has gone away still has agents
	// working, and their state has to keep being written down or the next
	// client finds yesterday's picture. Off by default so a caller that
	// drives the scan itself (or a test) is not surprised by a ticker.
	Scan bool
	// Shim turns on the loopback endpoints MTUI's helper binaries post to.
	// It belongs wherever the sessions are, because a session's environment
	// names that port for as long as the session lives.
	Shim bool
	// HooksDir turns on the lifecycle-hook reader over that directory. Like
	// Scan, it belongs wherever the sessions are: the hook events are how an
	// agent says what it is doing, and they keep arriving while no client is
	// connected. Empty leaves the reader off.
	HooksDir string
	// KillTree ends a process subtree before the session is closed. It is
	// injected rather than implemented here because it is platform code that
	// lives in the backend (killProcessTree); the hub must not grow a second
	// copy of it. Nil skips the step, which leaves the same orphans the
	// ordinary close path used to leave (#185).
	KillTree func(pid int)
	// Launcher lets this host start an agent from a tool name, working out
	// argv and environment itself. Without one, only a caller that already
	// knows both can create a session, which is what kept every client but
	// the window from starting anything. See CreateSpec.Launch.
	Launcher Launcher
	// KeepAlive supplies the keep-alive policy. It is a function rather than a
	// value because the policy comes from the config and the user can change
	// it while the host runs; it is read per tick. Nil leaves the keep-alive
	// off, and so does a policy that returns a zero interval or no message.
	KeepAlive func() KeepAlive
	// Briefing supplies the thresholds of a turn briefing. Like KeepAlive it
	// is read per build, so a changed setting applies to the next turn. Nil
	// means the defaults, with the CI watch off.
	Briefing func() BriefingPolicy
	// GH runs the GitHub CLI for the CI and PR watcher (ExecGH outside
	// tests). Like the scan it belongs wherever the sessions are: CI turns
	// red while no window is open. Nil leaves the watcher off; the policy's
	// CIWatch switches it off per poll.
	GH GHRunner
	// MCP puts a session's local MCP servers behind an endpoint that starts
	// them on demand. It belongs to whoever owns the sessions: the servers are
	// children of this process and have to end with their pane. Nil leaves
	// them to the agent, which starts all of them at once.
	MCP MCPGateway
}

// MCPGateway is what a host needs of internal/mcplazy.
type MCPGateway interface {
	// PrepareSession returns the command line to start a session with. env is
	// the complete environment of the process.
	PrepareSession(id int, mode string, argv []string, dir string, env []string) []string
	// ReleaseSession ends the session's MCP servers and returns once they are
	// gone.
	ReleaseSession(id int)
}

// GHRunner runs `gh` with args in dir and returns its stdout.
type GHRunner func(ctx context.Context, dir string, args ...string) ([]byte, error)

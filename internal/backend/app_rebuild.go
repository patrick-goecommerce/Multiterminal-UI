package backend

import (
	"log"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
)

// Rebuilding a pane's terminal (issue #228).
//
// A pane that stays hidden for long throws its xterm.js away, scrollback and
// all, and gets it back from the host when it is shown again. The replay goes
// through the output batcher like live output does, because only there "from
// here on" has a meaning: the frontend drops what arrives before the replay,
// and the batcher drops what the replay already contains.

// CanRebuildSession reports whether a pane may throw its terminal away. A
// daemon from before Replay existed could not give it back.
func (a *AppService) CanRebuildSession(r hub.Ref) bool {
	id := a.local(r)
	return id != 0 && a.hasSession(id) && a.host.Info().Replay
}

// RebuildSession queues everything a fresh terminal needs for this session. It
// returns false if the host has nothing to give; the pane then has only what
// arrives from now on.
func (a *AppService) RebuildSession(r hub.Ref) bool {
	id := a.local(r)
	if id == 0 {
		return false
	}
	err := a.outputBatch().rebuildWith(id, func() (hub.Replay, error) { return a.host.Replay(id) })
	if err != nil {
		log.Printf("[rebuild] session %d: %v", id, err)
	}
	return err == nil
}

// streamTail says that the last n pending bytes are the stream's bytes up to
// offset end. Anything before them is a repaint, which has no offset.
type streamTail struct {
	end int64
	n   int
}

// rebuildWith puts a replay in front of a session's output.
//
// Taking the replay can mean a request to the daemon, so it happens without
// the lock: the other panes go on. This session's bytes are held back in the
// meantime, because only the replay's end tells which of them it contains.
func (b *outputBatcher) rebuildWith(id int, take func() (hub.Replay, error)) error {
	b.mu.Lock()
	if b.held[id] {
		// A pane that got impatient. The replay on its way serves both; a
		// second one would let this session's bytes go too early.
		b.mu.Unlock()
		return nil
	}
	b.held[id] = true
	b.mu.Unlock()

	replay, err := take()

	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.held, id)
	defer b.signal() // for what was held back, too
	if err != nil {
		return err
	}
	raw, tail := b.pending[id], b.tails[id]
	if newer := int(tail.end - replay.End); newer <= tail.n {
		// All of it is in the replay but the last bytes.
		raw = raw[len(raw)-min(max(newer, 0), len(raw)):]
	}
	b.pending[id] = raw
	b.rebuilds[id] = replay.Segments
	b.replayed[id] = replay.End
	return nil
}

// addAt is add for bytes whose place in the stream is known: what a replay
// already carried is left out.
func (b *outputBatcher) addAt(id int, offset int64, data []byte) {
	b.mu.Lock()
	if known := b.replayed[id] - offset; known > 0 {
		skip := min(int(known), len(data))
		data, offset = data[skip:], offset+int64(skip)
	}
	if len(data) > 0 {
		b.pending[id] = append(b.pending[id], data...)
		tail := b.tails[id]
		if tail.end != offset {
			tail.n = 0
		}
		b.tails[id] = streamTail{end: offset + int64(len(data)), n: tail.n + len(data)}
	}
	b.mu.Unlock()
	b.signal()
}

// forgetReplay is for a session whose output is read from the front again.
func (b *outputBatcher) forgetReplay(id int) {
	b.mu.Lock()
	delete(b.replayed, id)
	delete(b.tails, id)
	b.mu.Unlock()
}

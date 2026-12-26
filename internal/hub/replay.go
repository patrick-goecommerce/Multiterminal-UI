package hub

import "github.com/patrick-goecommerce/Multiterminal-UI/internal/terminal"

// Rebuilding a viewer's terminal from nothing (issue #228).
//
// The ring alone is not enough for that. Once it wrapped, its oldest byte lies
// somewhere in the middle of the stream: the modes a program set at its start
// are gone, so are lines a viewer still had in its scrollback, and the first
// bytes may be the tail of an escape sequence. So the bytes that fall out are
// not thrown away but applied to a screen of their own. That screen is the
// exact state at the ring's first byte, and state plus ring is the stream.

// DefaultScrollback is the default scrollback of a pane
// (config.DefaultTerminalScrollback).
const DefaultScrollback = 5000

// Replay is a session's output for a viewer that starts from nothing.
type Replay struct {
	Segments []ReplaySegment `json:"segments" yaml:"segments"`
	// End is the stream offset the replay reaches. Output from there on
	// continues it without a gap or an overlap.
	End int64 `json:"end" yaml:"end"`
}

// ReplaySegment is a run of output drawn at one terminal size. A viewer takes
// the size first: lines wrap and cursors move by it. Zero means unknown.
type ReplaySegment struct {
	Rows int    `json:"rows" yaml:"rows"`
	Cols int    `json:"cols" yaml:"cols"`
	Data []byte `json:"data" yaml:"data"`
}

// sizeMark says that the bytes from off on were drawn at this size.
type sizeMark struct {
	off        int64
	rows, cols int
}

// replayBase is the state of the stream right before the ring's first byte.
type replayBase struct {
	lines      int              // how much scrollback to keep
	rows, cols int              // size at that point
	marks      []sizeMark       // later sizes, by offset
	screen     *terminal.Screen // nil until the first byte falls out
}

// NewReplayRing is NewRing for a session of the given size, with Replay able
// to reach back before the ring's first byte by up to lines of scrollback.
func NewReplayRing(size, rows, cols, lines int) *Ring {
	r := NewRing(size)
	r.base = &replayBase{rows: rows, cols: cols, lines: lines}
	return r
}

// newRing returns the ring for a new session on this host.
func (h *Embedded) newRing(rows, cols int) *Ring {
	lines := 0
	if h.scrollback != nil {
		lines = h.scrollback()
	}
	if lines <= 0 {
		lines = DefaultScrollback
	}
	return NewReplayRing(h.ringBytes, rows, cols, lines)
}

// NoteSize records that output from now on is drawn at a new size.
func (r *Ring) NoteSize(rows, cols int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.base
	if b == nil || rows <= 0 || cols <= 0 {
		return
	}
	if n := len(b.marks); n > 0 && b.marks[n-1].off == r.end {
		b.marks = b.marks[:n-1] // nothing was drawn at that one
	}
	lastRows, lastCols := b.rows, b.cols
	if n := len(b.marks); n > 0 {
		lastRows, lastCols = b.marks[n-1].rows, b.marks[n-1].cols
	}
	if rows != lastRows || cols != lastCols {
		b.marks = append(b.marks, sizeMark{r.end, rows, cols})
	}
}

// evictLocked applies the bytes a write of p is about to push out: the ring's
// oldest, and the head of p itself when p is larger than the ring.
func (r *Ring) evictLocked(p []byte) {
	size := len(r.buf)
	start := r.startLocked()
	held := int(r.end - start)
	out := held + len(p) - size
	if r.base == nil || out <= 0 {
		return
	}
	if n := min(out, held); n > 0 {
		idx := (r.w - held + size) % size
		first := min(n, size-idx)
		r.base.apply(start, r.buf[idx:idx+first])
		r.base.apply(start+int64(first), r.buf[:n-first])
	}
	if out > held {
		r.base.apply(r.end, p[:out-held])
	}
}

// apply feeds bytes starting at off, taking each size where it began.
func (b *replayBase) apply(off int64, p []byte) {
	for len(p) > 0 {
		b.takeSizes(off)
		n := len(p)
		if len(b.marks) > 0 {
			n = int(min(int64(n), b.marks[0].off-off))
		}
		if b.screen == nil {
			b.screen = terminal.NewScreen(b.rows, b.cols)
			b.screen.KeepHistory(b.lines)
		}
		_, _ = b.screen.Write(p[:n])
		off += int64(n)
		p = p[n:]
	}
}

// takeSizes applies the sizes that begin at or before off.
func (b *replayBase) takeSizes(off int64) {
	for len(b.marks) > 0 && b.marks[0].off <= off {
		b.rows, b.cols = b.marks[0].rows, b.marks[0].cols
		b.marks = b.marks[1:]
		if b.screen != nil {
			b.screen.Resize(b.rows, b.cols)
		}
	}
}

// Replay returns everything a new viewer needs, up to the current end.
func (r *Ring) Replay() Replay {
	r.mu.Lock()
	defer r.mu.Unlock()
	start := r.startLocked()
	data := r.lastLocked(int(r.end - start))
	if r.base == nil {
		return Replay{Segments: []ReplaySegment{{Data: data}}, End: r.end}
	}
	r.base.takeSizes(start)
	var head []byte
	if r.base.screen != nil {
		head = []byte(r.base.screen.Restore())
	}
	segs := []ReplaySegment{{Rows: r.base.rows, Cols: r.base.cols, Data: head}}
	at := start
	for _, m := range r.base.marks {
		n := int(m.off - at)
		last := &segs[len(segs)-1]
		last.Data = append(last.Data, data[:n]...)
		data, at = data[n:], m.off
		segs = append(segs, ReplaySegment{Rows: m.rows, Cols: m.cols})
	}
	last := &segs[len(segs)-1]
	last.Data = append(last.Data, data...)
	return Replay{Segments: segs, End: r.end}
}

// Replay implements Host.
func (h *Embedded) Replay(id int) (Replay, error) {
	m, err := h.lookup(id)
	if err != nil {
		return Replay{}, err
	}
	return m.ring.Replay(), nil
}

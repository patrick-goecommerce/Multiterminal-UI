package backend

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
)

// viewer does what the frontend does with the frames of one session: from the
// request on it drops everything until the replay arrives.
type viewer struct {
	waiting bool
	text    strings.Builder
}

func (v *viewer) take(b *outputBatcher, id int) {
	raw, ok := b.swap()[id]
	if !ok {
		return
	}
	if segs, ok := b.frameRebuilds[id]; ok {
		v.waiting = false
		v.text.Reset()
		for _, s := range segs {
			v.text.Write(s.Data)
		}
	}
	if !v.waiting {
		v.text.Write(raw)
	}
}

// Output written while the pane had no terminal, and output racing the
// rebuild, each arrive exactly once, wherever the frame boundaries fall.
func TestRebuild_NothingMissingNothingTwice(t *testing.T) {
	for frames := 0; frames < 16; frames++ {
		b, ring := newOutputBatcher(), hub.NewReplayRing(1<<16, 24, 80, 5000)
		v := &viewer{waiting: true}
		frame := func(bit int) {
			if frames&(1<<bit) != 0 {
				v.take(b, 1)
			}
		}
		write := func(s string) (int64, []byte) {
			off := ring.End()
			_, _ = ring.Write([]byte(s))
			return off, []byte(s)
		}

		off, data := write("eins ")
		b.addAt(1, off, data) // delivered before the rebuild
		frame(0)
		off, data = write("zwei ") // in the ring, its chunk still on the way
		if err := b.rebuildWith(1, func() (hub.Replay, error) { return ring.Replay(), nil }); err != nil {
			t.Fatal(err)
		}
		frame(1)
		both, more := data, "drei "
		_, d := write(more)
		b.addAt(1, off, append(append([]byte(nil), both...), d...)) // a chunk across the seam
		frame(2)
		off, data = write("vier")
		b.addAt(1, off, data)
		frame(3)
		v.take(b, 1)
		if got := v.text.String(); got != "eins zwei drei vier" {
			t.Errorf("frames %04b: %q", frames, got)
		}
	}
}

func TestRebuild_FailureLeavesTheStreamAlone(t *testing.T) {
	b := newOutputBatcher()
	b.addAt(1, 0, []byte("noch da"))
	if err := b.rebuildWith(1, func() (hub.Replay, error) { return hub.Replay{}, errors.New("weg") }); err == nil {
		t.Fatal("no error")
	}
	if got := string(b.swap()[1]); got != "noch da" {
		t.Errorf("pending = %q", got)
	}
}

// With a real session behind it: what it printed comes back through the
// replay, and a session the host does not have is refused.
func TestRebuildSession_BringsBackWhatThePaneShowed(t *testing.T) {
	a := newSuspendTestService()
	t.Cleanup(a.host.Release)
	ref := a.CreateSession(printArgv("aus-dem-ring"), t.TempDir(), 24, 80, "shell")
	id := a.local(ref)
	waitFor(t, func() bool {
		text, _ := a.host.PlainText(id)
		return strings.Contains(text, "aus-dem-ring")
	}, "no output")
	if !a.CanRebuildSession(ref) {
		t.Fatal("CanRebuildSession = false")
	}
	time.Sleep(50 * time.Millisecond)
	a.outputBatch().swap() // the frontend threw its terminal away

	if !a.RebuildSession(ref) {
		t.Fatal("RebuildSession = false")
	}
	v := &viewer{waiting: true}
	v.take(a.outputBatch(), id)
	if !strings.Contains(v.text.String(), "aus-dem-ring") {
		t.Errorf("replay = %q", v.text.String())
	}
	gone := a.ref(id + 100)
	if a.CanRebuildSession(gone) || a.RebuildSession(gone) || a.CanRebuildSession(hub.Ref{}) {
		t.Error("a session nobody has can be rebuilt")
	}
}

// The host may take its time with the replay (a daemon over HTTP). Output that
// arrives meanwhile, frames that go out meanwhile and other panes must not
// suffer, wherever the replay ends in that output.
func TestRebuild_OutputDuringTheRequest(t *testing.T) {
	const stream = "abcdefghij"
	for end := 0; end <= len(stream); end++ {
		for cut := 0; cut <= len(stream); cut++ {
			b, v := newOutputBatcher(), &viewer{waiting: true}
			b.addAt(1, 0, []byte(stream[:2]))
			_ = b.rebuildWith(1, func() (hub.Replay, error) {
				if cut > 2 {
					b.addAt(1, 2, []byte(stream[2:cut])) // deadlocks if the lock is held
				}
				b.add(2, []byte("anderes Pane"))
				frame := b.swap()
				if string(frame[2]) != "anderes Pane" {
					t.Error("another pane had to wait")
				}
				if _, early := frame[1]; early {
					t.Error("this pane's output went out ahead of its replay")
				}
				return hub.Replay{End: int64(end), Segments: []hub.ReplaySegment{{Data: []byte(stream[:end])}}}, nil
			})
			v.take(b, 1)
			if at := max(cut, 2); at < len(stream) {
				b.addAt(1, int64(at), []byte(stream[at:]))
			}
			v.take(b, 1)
			if got := v.text.String(); got != stream {
				t.Fatalf("replay to %d, %d bytes meanwhile: %q", end, cut, got)
			}
		}
	}
}

// A repaint that lands during the request has no place in the stream; the
// output after it stays whole.
func TestRebuild_RepaintDuringTheRequest(t *testing.T) {
	b := newOutputBatcher()
	_ = b.rebuildWith(1, func() (hub.Replay, error) {
		b.replaceWith(1, func() []byte { return []byte("REPAINT") })
		b.addAt(1, 100, []byte("neu"))
		return hub.Replay{End: 90}, nil
	})
	if got := string(b.swap()[1]); got != "REPAINTneu" {
		t.Errorf("pending = %q", got)
	}
}

// A second request while the first replay has not gone out yet must not lose
// it, least of all when the second one fails.
func TestRebuild_SecondRequestKeepsTheFirstReplay(t *testing.T) {
	b, v := newOutputBatcher(), &viewer{waiting: true}
	_ = b.rebuildWith(1, func() (hub.Replay, error) {
		return hub.Replay{End: 3, Segments: []hub.ReplaySegment{{Data: []byte("abc")}}}, nil
	})
	_ = b.rebuildWith(1, func() (hub.Replay, error) {
		v.take(b, 1) // a frame goes out in between
		return hub.Replay{}, errors.New("weg")
	})
	v.take(b, 1)
	if got := v.text.String(); got != "abc" {
		t.Errorf("text = %q, want abc", got)
	}
}

// A pane that asks again while the first replay is on its way gets that one.
func TestRebuild_ImpatientRequestJoinsTheFirst(t *testing.T) {
	b, v := newOutputBatcher(), &viewer{waiting: true}
	_ = b.rebuildWith(1, func() (hub.Replay, error) {
		if err := b.rebuildWith(1, func() (hub.Replay, error) {
			t.Error("a second replay was taken")
			return hub.Replay{}, nil
		}); err != nil {
			t.Error(err)
		}
		b.addAt(1, 3, []byte("def"))
		if len(b.swap()) != 0 {
			t.Error("output went out ahead of the replay")
		}
		return hub.Replay{End: 3, Segments: []hub.ReplaySegment{{Data: []byte("abc")}}}, nil
	})
	v.take(b, 1)
	if got := v.text.String(); got != "abcdef" {
		t.Errorf("text = %q", got)
	}
}

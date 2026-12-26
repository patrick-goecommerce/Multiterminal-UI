package hub

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/terminal"
)

// play is what a viewer does with a replay: take each size, then its bytes.
func play(r Replay) *terminal.Screen {
	s := terminal.NewScreen(24, 80)
	for _, seg := range r.Segments {
		s.Resize(seg.Rows, seg.Cols)
		s.Write(seg.Data)
	}
	return s
}

func TestReplay_NothingEvictedIsTheStreamItself(t *testing.T) {
	r := NewReplayRing(1024, 5, 20, 5000)
	r.Write([]byte("eins\r\n\x1b[?2004h"))
	got := r.Replay()
	if len(got.Segments) != 1 || string(got.Segments[0].Data) != "eins\r\n\x1b[?2004h" || got.End != r.End() {
		t.Fatalf("replay = %+v", got)
	}
}

// Whatever fell out of the ring, a viewer ends on the same screen and with the
// same modes as one that saw every byte.
func TestReplay_MatchesTheWholeStream(t *testing.T) {
	for _, size := range []int{0, 1, 7, 64, 300, 4096} {
		for _, chunk := range []int{1, 13, 997} {
			var stream []byte
			stream = append(stream, "\x1b[?2004h\x1b[?1h\x1b[3 qGrüße\r\n"...)
			for i := 0; i < 60; i++ {
				stream = append(stream, fmt.Sprintf("\x1b[3%dmZeile %d\x1b[0m\r\n", i%8, i)...)
			}
			stream = append(stream, "\x1b[2;5Hmitte\x1b[?1003h\x1b[?1006h"...)
			want := terminal.NewScreen(6, 30)
			want.Write(stream)

			r := NewReplayRing(size, 6, 30, 5000)
			for rest := stream; len(rest) > 0; {
				n := min(chunk, len(rest))
				r.Write(rest[:n])
				rest = rest[n:]
			}
			rep := r.Replay()
			got := play(rep)
			if got.Render() != want.Render() {
				t.Fatalf("size %d chunk %d:\n%s\nwant\n%s", size, chunk, got.PlainText(), want.PlainText())
			}
			// Restore renders modes and cursor too.
			if g, w := got.Restore(), want.Restore(); g != w {
				t.Errorf("size %d chunk %d: state %q, want %q", size, chunk, g, w)
			}
		}
	}
}

// A full screen app draws a frame once and then updates one corner for hours.
// The frame has long left the ring and still belongs on the screen.
func TestReplay_KeepsWhatWasDrawnLongAgo(t *testing.T) {
	r := NewReplayRing(256, 6, 30, 5000)
	r.Write([]byte("Antwort von heute frueh\r\n\x1b[4;1HRAHMEN"))
	for i := 0; i < 500; i++ {
		fmt.Fprintf(r, "\x1b[6;1H%05d", i)
	}
	text := play(r.Replay()).PlainText()
	for _, want := range []string{"Antwort von heute frueh", "RAHMEN", "00499"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is gone:\n%s", want, text)
		}
	}
}

// Every size gets the bytes that were written for it.
func TestReplay_CarriesResizes(t *testing.T) {
	for _, size := range []int{0, 40, 4096} {
		r := NewReplayRing(size, 5, 20, 5000)
		want := terminal.NewScreen(5, 20)
		step := func(rows, cols int, text string) {
			r.NoteSize(rows, cols)
			want.Resize(rows, cols)
			r.Write([]byte(text))
			want.Write([]byte(text))
		}
		step(5, 20, strings.Repeat("a", 25)+"\r\n")
		step(5, 40, strings.Repeat("b", 35)+"\r\n")
		r.NoteSize(9, 9) // dragged through, nothing was drawn at it
		step(8, 30, strings.Repeat("c", 28))
		rep := r.Replay()
		if got := play(rep); got.PlainText() != want.PlainText() || got.Cols() != 30 {
			t.Errorf("size %d: %d cols\n%s\nwant\n%s", size, got.Cols(), got.PlainText(), want.PlainText())
		}
		for _, seg := range rep.Segments {
			if seg.Rows == 9 {
				t.Errorf("size %d: a size nothing was drawn at is replayed", size)
			}
		}
	}
}

func TestReplay_PlainRingStillCounts(t *testing.T) {
	r := NewRing(4)
	r.NoteSize(5, 5)
	r.Write([]byte("abcdef"))
	if got := r.Replay(); got.End != 6 || !bytes.Equal(got.Segments[0].Data, []byte("cdef")) {
		t.Errorf("replay = %+v", got)
	}
}

func TestReplay_CrossesTheWire(t *testing.T) {
	h := newTestHost(t, nil)
	addr, _ := serveHost(t, h)
	r := dialTest(t, addr, nil)
	if !r.Info().Replay {
		t.Error("the daemon does not say that it can replay")
	}
	id, err := h.Create(CreateSpec{Argv: sleepArgv(), Rows: 30, Cols: 100, Mode: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := h.lookup(id)
	m.ring.Write([]byte("\x1b[?2004hüber die Leitung"))
	want, err := h.Replay(id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Replay(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.End < want.End || len(got.Segments) == 0 || got.Segments[0].Cols != 100 ||
		!strings.Contains(string(got.Segments[0].Data), "über die Leitung") {
		t.Errorf("remote = %+v, want %+v", got, want)
	}
	if _, err := r.Replay(id + 1); err == nil {
		t.Error("an unknown session has a replay")
	}
}

func BenchmarkRingWrite(b *testing.B) {
	line := []byte("\x1b[38;5;114m" + strings.Repeat("spinner frame ", 6) + "\x1b[0m\r\n")
	chunk := bytes.Repeat(line, 40)
	for name, mk := range map[string]func() *Ring{
		"plain":  func() *Ring { return NewRing(DefaultRingBytes) },
		"replay": func() *Ring { return NewReplayRing(DefaultRingBytes, 50, 200, 5000) },
	} {
		b.Run(name, func(b *testing.B) {
			r := mk()
			r.Write(make([]byte, DefaultRingBytes))
			b.SetBytes(int64(len(chunk)))
			for i := 0; i < b.N; i++ {
				r.Write(chunk)
			}
		})
	}
}

// A pane set to more scrollback than the default gets that much back.
func TestReplay_ReachesBackAsFarAsConfigured(t *testing.T) {
	h := NewEmbedded(Options{RingBytes: 100, Scrollback: func() int { return 7000 }})
	t.Cleanup(h.Release)
	id, err := h.Create(CreateSpec{Argv: []string{"x"}, Rows: 10, Cols: 40, Asleep: true})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := h.lookup(id)
	for i := 0; i < 8000; i++ {
		fmt.Fprintf(m.ring, "Zeile %d.\r\n", i)
	}
	rep, _ := h.Replay(id)
	data := string(rep.Segments[0].Data)
	if !strings.Contains(data, "Zeile 1200.") || strings.Contains(data, "Zeile 900.") {
		t.Error("the replay does not reach back 7000 lines")
	}
}

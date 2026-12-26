package terminal

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// restored feeds a screen's Restore into a fresh one of the same size.
func restored(s *Screen) *Screen {
	c := NewScreen(s.Rows(), s.Cols())
	c.KeepHistory(100)
	c.Write([]byte(s.Restore()))
	return c
}

// Every mode a program can leave set has to come back, or the terminal reacts
// to the next key or paste in a way the program does not expect.
func TestRestore_Modes(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"bracketed paste":         {"\x1b[?2004h", "\x1b[?2004h"},
		"bracketed paste off":     {"\x1b[?2004h\x1b[?2004l", ""},
		"several in one":          {"\x1b[?1;2004h", "\x1b[?1h\x1b[?2004h"},
		"mouse, last one wins":    {"\x1b[?1000h\x1b[?1003h\x1b[?1006h", "\x1b[?1003h\x1b[?1006h"},
		"mouse, any reset ends":   {"\x1b[?1003h\x1b[?1000l", ""},
		"focus reports":           {"\x1b[?1004h", "\x1b[?1004h"},
		"no wrap":                 {"\x1b[?7l", "\x1b[?7l"},
		"cursor hidden":           {"\x1b[?25l", "\x1b[?25l"},
		"cursor shape":            {"\x1b[4 q", "\x1b[4 q"},
		"cursor shape default":    {"\x1b[4 q\x1b[0 q", ""},
		"application keypad":      {"\x1b=", "\x1b="},
		"insert mode":             {"\x1b[4h", "\x1b[4h"},
		"modify other keys":       {"\x1b[>4;2m", "\x1b[>4;2m"},
		"modify other keys off":   {"\x1b[>4;2m\x1b[>4m", ""},
		"kitty keyboard":          {"\x1b[>1u\x1b[>5u\x1b[<u", "\x1b[>1u"},
		"line drawing":            {"\x1b(0", "\x1b(0"},
		"windows input mode":      {"\x1b[?9001h", "\x1b[?9001h"},
		"soft reset":              {"\x1b[?2004h\x1b[?1h\x1b[?1003h\x1b[!p", "\x1b[?1003h"},
		"full reset":              {"\x1b[?2004h\x1b[?1003h\x1b[>4;2m\x1b(0\x1bc", ""},
		"queries change nothing":  {"\x1b[?2004$p\x1b[>q\x1b[c\x1b[?u\x1b[6n", ""},
		"unknown modes are kept":  {"\x1b[?7727h", "\x1b[?7727h"},
		"132 columns is not kept": {"\x1b[?3h", ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := NewScreen(5, 20)
			s.Write([]byte(tc.in))
			if got := s.modes.sequence(); got != tc.want {
				t.Errorf("modes = %q, want %q", got, tc.want)
			}
			if again := restored(s).modes.sequence(); again != tc.want {
				t.Errorf("after a restore = %q, want %q", again, tc.want)
			}
		})
	}
}

// These used to move the cursor or change the colours, because the private
// prefix was dropped before the final byte was looked at.
func TestCSI_PrivateSequencesDoNotActAsTheirPublicTwin(t *testing.T) {
	s := NewScreen(5, 20)
	s.Write([]byte("\x1b[3;7H\x1b[>4;2m\x1b[>1u\x1b[<u\x1b[?1u\x1b[?1;3r"))
	if r, c := s.Cursor(); r != 2 || c != 6 {
		t.Errorf("cursor moved to %d,%d", r, c)
	}
	if s.style != (CellStyle{}) || s.scrollTop != 0 {
		t.Errorf("style %+v, scroll region from %d", s.style, s.scrollTop)
	}
}

func TestStringSequencesAreNotPrinted(t *testing.T) {
	s := NewScreen(3, 40)
	s.Write([]byte("a\x1bP1$r0m\x1b\\b\x1b_payload\x1b\\c\x1b(Bd"))
	if got := strings.TrimSpace(s.PlainTextRow(0)); got != "abcd" {
		t.Errorf("row = %q, want abcd", got)
	}
}

func TestAlternateScreen_ComesAndGoes(t *testing.T) {
	s := NewScreen(4, 20)
	s.Write([]byte("shell\r\n$ vim\x1b[?1049h\x1b[H\x1b[2Jeditor"))
	if got := s.PlainText(); !strings.Contains(got, "editor") || strings.Contains(got, "shell") {
		t.Fatalf("alternate screen shows %q", got)
	}
	r := restored(s)
	if got := r.PlainText(); !strings.Contains(got, "editor") || strings.Contains(got, "shell") {
		t.Fatalf("restored alternate screen shows %q", got)
	}
	for name, sc := range map[string]*Screen{"live": s, "restored": r} {
		sc.Write([]byte("\x1b[?1049l"))
		if got := sc.PlainTextRow(1); !strings.HasPrefix(got, "$ vim") {
			t.Errorf("%s: after leaving, row 1 = %q", name, got)
		}
		if row, col := sc.Cursor(); row != 1 || col != 5 {
			t.Errorf("%s: cursor at %d,%d, want 1,5", name, row, col)
		}
	}
}

func TestHistory_KeepsWhatScrolledOff(t *testing.T) {
	s := NewScreen(3, 20)
	s.KeepHistory(4)
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(s, "\x1b[3%dmline %d\x1b[0m\r\n", i%7+1, i)
	}
	// Nine lines plus the empty prompt row: seven scrolled off, four are kept.
	r := restored(s)
	if got, want := r.historyText(), "line 4|line 5|line 6|line 7"; got != want {
		t.Errorf("history = %q, want %q", got, want)
	}
	if r.PlainText() != s.PlainText() {
		t.Errorf("screen = %q, want %q", r.PlainText(), s.PlainText())
	}
	if r.CellAt(0, 0) != s.CellAt(0, 0) {
		t.Errorf("colour lost: %+v, want %+v", r.CellAt(0, 0), s.CellAt(0, 0))
	}
	s.Write([]byte("\x1b[3J"))
	if got := s.historyText(); got != "" {
		t.Errorf("history after ED 3 = %q", got)
	}
}

// Fewer lines than rows: nothing may end up twice or be swallowed.
func TestHistory_ShorterThanTheScreen(t *testing.T) {
	s := NewScreen(6, 20)
	s.KeepHistory(50)
	for i := 1; i <= 7; i++ {
		fmt.Fprintf(s, "l%d\r\n", i)
	}
	if got := restored(s).historyText(); got != "l1|l2" {
		t.Errorf("history = %q, want l1|l2", got)
	}
}

func TestHistory_FullScreenAppsAndRegionsAddNothing(t *testing.T) {
	s := NewScreen(4, 20)
	s.KeepHistory(50)
	s.Write([]byte("\x1b[?1049h" + strings.Repeat("x\r\n", 20) + "\x1b[?1049l"))
	s.Write([]byte("\x1b[2;3r\x1b[3;1H" + strings.Repeat("y\r\n", 20) + "\x1b[r"))
	if got := s.historyText(); got != "" {
		t.Errorf("history = %q, want none", got)
	}
}

// Cutting the stream at every single byte must not matter: what Restore hands
// over plus the rest of the stream is the whole stream.
func TestRestore_AnyCutContinuesTheStream(t *testing.T) {
	stream := []byte("Grüße 日本\r\n\x1b[1;38;2;10;20;30mfett\x1b[0m\x1b]0;Titel\x07\x1b[?2004h" +
		"\x1bP1$r0m\x1b\\\x1b[2;4r\x1b[3;3Hmitte\n\n\nx\x1b[r\x1b7\x1b[1;1Hoben\x1b8!\x1b]8;;http://a\x1b\\L\x1b]8;;\x1b\\" +
		"\x1b[?1049h\x1b[2;2Halt\x1b[5 q\x1b[?1049lEnde" + strings.Repeat("w", 25))
	want := NewScreen(5, 20)
	want.KeepHistory(50)
	want.Write(stream)
	for cut := 0; cut <= len(stream); cut++ {
		a := NewScreen(5, 20)
		a.KeepHistory(50)
		a.Write(stream[:cut])
		b := restored(a)
		b.Write(stream[cut:])
		if b.PlainText() != want.PlainText() {
			t.Fatalf("cut at %d (%q): screen\n%s\nwant\n%s", cut, stream[max(0, cut-6):cut], b.PlainText(), want.PlainText())
		}
		if got, w := b.modes.sequence(), want.modes.sequence(); got != w {
			t.Fatalf("cut at %d: modes %q, want %q", cut, got, w)
		}
		br, bc := b.Cursor()
		if wr, wc := want.Cursor(); br != wr || bc != wc {
			t.Fatalf("cut at %d: cursor %d,%d, want %d,%d", cut, br, bc, wr, wc)
		}
		if got, w := b.historyText(), want.historyText(); got != w {
			t.Fatalf("cut at %d: history %q, want %q", cut, got, w)
		}
	}
}

// historyText is the kept lines without colours, joined by "|".
func (s *Screen) historyText() string {
	var out []string
	s.history.each(func(l scrolledLine) {
		p := NewScreen(1, max(1, l.width))
		p.Write(l.text)
		out = append(out, strings.TrimRight(p.PlainTextRow(0), " "))
	})
	return strings.Join(out, "|")
}

// Output can be drawn for a taller window than the one it is applied to: a
// resize overtakes what is still on its way. None of that may panic, because
// the replay screen runs in the goroutine every session's output depends on.
func TestScreen_SurvivesOutputDrawnForAnotherSize(t *testing.T) {
	pieces := []string{"\x1b[5;49r", "\x1b[48;1H", "\x1b[2L", "\x1b[3M", "\x1b7", "\x1b8", "\x1b[s", "\x1b[u", "\x1b[K", "\x1b[1K",
		"\x1b[J", "\x1b[1J", "\x1b[2J", "\x1b[4P", "\x1b[4@", "\x1b[9X", "\x1b[?1049h", "\x1b[?1049l", "\x1b[?47h", "\x1b[?47l", "\x1b[r",
		"\x1b[?6h", "\x1b[?6l", "\n\n\n", "\x1bM\x1bM", "\x1b[99S", "\x1b[99T", "wort 日本 ", "\x1b[!p", "\x1bc", "\t\b", "\x1b[99d\x1b[250G"}
	sizes := [][2]int{{50, 180}, {24, 80}, {1, 1}, {2, 1}, {1, 200}, {5, 20}, {49, 3}}
	rng := rand.New(rand.NewSource(1))
	for run := 0; run < 400; run++ {
		s := NewScreen(50, 180)
		s.KeepHistory(20)
		var log []string
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("run %d: %v after %q", run, p, log)
				}
			}()
			for i := 0; i < 60; i++ {
				if rng.Intn(6) == 0 {
					sz := sizes[rng.Intn(len(sizes))]
					log = append(log, fmt.Sprint(sz))
					s.Resize(sz[0], sz[1])
				}
				p := pieces[rng.Intn(len(pieces))]
				log = append(log, p)
				s.Write([]byte(p))
			}
			s.Restore()
		}()
	}
}

// A region taller than the screen counts as the whole screen, as in xterm.js.
// It used to stop the screen from scrolling at all.
func TestScrollRegion_TallerThanTheScreen(t *testing.T) {
	s := NewScreen(4, 20)
	s.KeepHistory(10)
	s.Write([]byte("\x1b[1;50r" + "a\r\nb\r\nc\r\nd\r\ne"))
	if got := s.historyText(); got != "a" {
		t.Errorf("history = %q, want a", got)
	}
	if got := strings.TrimSpace(s.PlainTextRow(3)); got != "e" {
		t.Errorf("last row = %q, want e", got)
	}
}

// Links whose text is not a URL (OSC 8) keep their target, on the screen, in
// the history and while one is still open.
func TestRestore_Hyperlinks(t *testing.T) {
	link := func(uri, text string) string { return "\x1b]8;;" + uri + "\x1b\\" + text + "\x1b]8;;\x1b\\" }
	s := NewScreen(3, 30)
	s.KeepHistory(10)
	s.Write([]byte(link("https://a.example/1", "alt") + "\r\n\r\n\r\nsiehe " + link("https://a.example/2", "PR 7") + " ende\x1b]8;id=x;https://a.example/3\x07offen"))
	out := s.Restore()
	for _, want := range []string{"\x1b]8;;https://a.example/1\x1b\\alt\x1b]8;;\x1b\\", "\x1b]8;;https://a.example/2\x1b\\PR 7\x1b]8;;\x1b\\"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing in %q", want, out)
		}
	}
	if !strings.HasSuffix(out, "\x1b]8;id=x;https://a.example/3\x1b\\") {
		t.Errorf("the open link is not opened again: %q", out)
	}
	if again := restored(s).Restore(); again != out {
		t.Errorf("a second restore differs:\n%q\n%q", again, out)
	}
}

// A program that links something else on every line for days must not grow the
// table without end.
func TestHyperlinks_TableStaysBounded(t *testing.T) {
	s := NewScreen(5, 40)
	for i := 0; i < 3*maxLinks; i++ {
		fmt.Fprintf(s, "\x1b]8;;https://a.example/%d\x1b\\x\x1b]8;;\x1b\\\r\n", i)
	}
	if len(s.links.targets) > maxLinks+1 {
		t.Errorf("%d targets kept", len(s.links.targets))
	}
	if out := s.Restore(); !strings.Contains(out, fmt.Sprintf("a.example/%d\x1b", 3*maxLinks-1)) {
		t.Error("the newest link lost its target")
	}
}

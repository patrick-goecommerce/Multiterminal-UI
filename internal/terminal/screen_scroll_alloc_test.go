package terminal

import (
	"fmt"
	"strings"
	"testing"
)

// Every printed line scrolls the screen once it is full, so an allocation per
// scroll is an allocation per line of output, in every session.
func TestScrollOpsDoNotAllocate(t *testing.T) {
	ops := map[string]func(s *Screen){
		"scrollUp":    (*Screen).scrollUp,
		"scrollDown":  (*Screen).scrollDown,
		"insertLines": func(s *Screen) { s.insertLines(3) },
		"deleteLines": func(s *Screen) { s.deleteLines(3) },
	}
	for name, op := range ops {
		s := NewScreen(50, 120)
		s.curRow = 10
		if n := testing.AllocsPerRun(100, func() { op(s) }); n != 0 {
			t.Errorf("%s allocates %v times per call, want 0", name, n)
		}
	}
}

// Rows are recycled, so the danger is one row showing up in two places: a
// write to one line would then appear on another. The expected content comes
// from a model that moves strings and shares nothing.
func TestScrollOpsKeepRowsApart(t *testing.T) {
	const rows, cols = 8, 6
	s := NewScreen(rows, cols)
	want := make([]string, rows)
	up := func(top, bottom int) {
		copy(want[top:bottom], want[top+1:bottom+1])
		want[bottom] = ""
	}
	down := func(top, bottom int) {
		for r := bottom; r > top; r-- {
			want[r] = want[r-1]
		}
		want[top] = ""
	}
	write := func(seq string) { _, _ = s.Write([]byte(seq)) }

	for step := 0; step < 400; step++ {
		// A coloured label on a changing row, so a recycled row that was not
		// blanked would also be caught by its style below.
		row := step % rows
		label := fmt.Sprintf("%d", step)
		write(fmt.Sprintf("\x1b[%d;1H\x1b[0m\x1b[2K\x1b[31m%s\x1b[0m", row+1, label))
		want[row] = label

		top, bottom := step%3, rows-1-step%2
		write(fmt.Sprintf("\x1b[%d;%dr", top+1, bottom+1))
		at := top + step%(bottom-top+1)
		switch step % 4 {
		case 0:
			write("\x1b[S")
			up(top, bottom)
		case 1:
			write("\x1b[T")
			down(top, bottom)
		case 2:
			write(fmt.Sprintf("\x1b[%d;1H\x1b[2L", at+1))
			down(at, bottom)
			down(at, bottom)
		case 3:
			write(fmt.Sprintf("\x1b[%d;1H\x1b[2M", at+1))
			up(at, bottom)
			up(at, bottom)
		}

		got := s.PlainTextRows(0, -1)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("step %d: rows\n got %q\nwant %q", step, got, want)
		}
		for r, text := range want {
			if text == "" && s.CellAt(r, 0).Style != (CellStyle{}) {
				t.Fatalf("step %d: blank row %d kept a style", step, r)
			}
		}
	}
}

func BenchmarkScreenWriteLines(b *testing.B) {
	line := []byte("\x1b[32m+ const value = compute(a, b);\x1b[0m some more text up to about eighty columns\r\n")
	s := NewScreen(50, 120)
	b.ReportAllocs()
	b.SetBytes(int64(len(line)))
	for i := 0; i < b.N; i++ {
		_, _ = s.Write(line)
	}
}

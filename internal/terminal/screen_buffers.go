package terminal

import "unicode/utf8"

// mainBuffer is the normal screen while a full-screen program shows the
// alternate one, with the cursor state that belongs to it.
type mainBuffer struct {
	mode                    int // the DECSET number that switched: 47, 1047 or 1049
	cells                   [][]Cell
	savedRow, savedCol      int
	scrollTop, scrollBottom int
}

// switchBuffer enters or leaves the alternate screen.
func (s *Screen) switchBuffer(mode int, on bool) {
	if on == (s.main != nil) {
		return
	}
	if on {
		if mode == 1049 {
			s.savedRow, s.savedCol = s.curRow, s.curCol
		}
		s.main = &mainBuffer{mode, s.cells, s.savedRow, s.savedCol, s.scrollTop, s.scrollBottom}
		s.cells = makeGrid(s.rows, s.cols)
		s.savedRow, s.savedCol, s.scrollTop, s.scrollBottom = 0, 0, 0, 0
		return
	}
	m := s.main
	s.main = nil
	s.cells, s.savedRow, s.savedCol, s.scrollTop, s.scrollBottom =
		m.cells, m.savedRow, m.savedCol, m.scrollTop, m.scrollBottom
	if mode == 1049 {
		s.curRow, s.curCol = s.savedRow, s.savedCol
		s.clampCursor()
	}
}

// scrolledLine is one line that left the screen at the top, rendered.
type scrolledLine struct {
	text  []byte
	width int
}

// lineHistory keeps the newest lines that scrolled off, oldest first once
// unrolled. It is off (max 0) unless KeepHistory was called.
type lineHistory struct {
	max   int
	lines []scrolledLine
	next  int // where the next line goes once lines is full
	// sgr remembers rendered styles. A busy pane scrolls thousands of lines in
	// the same few, and with the line buffers reused as well, keeping one
	// allocates nothing.
	sgr map[CellStyle]string
}

// KeepHistory makes the screen remember up to n lines that scroll off its
// top, for Restore.
func (s *Screen) KeepHistory(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = lineHistory{max: n}
}

// slot returns the entry for the next line, the oldest one when full.
func (h *lineHistory) slot() *scrolledLine {
	if len(h.lines) < h.max {
		h.lines = append(h.lines, scrolledLine{})
		return &h.lines[len(h.lines)-1]
	}
	l := &h.lines[h.next]
	h.next = (h.next + 1) % h.max
	return l
}

func (h *lineHistory) clear() { h.lines, h.next = nil, 0 }

// each calls fn for every line, oldest first.
func (h *lineHistory) each(fn func(scrolledLine)) {
	for i := range h.lines {
		fn(h.lines[(h.next+i)%len(h.lines)])
	}
}

// keepTopLine records the line a line feed is about to scroll away. Like in
// xterm.js only the normal screen has a scrollback, and only lines leaving at
// the very top enter it.
func (s *Screen) keepTopLine() {
	if s.history.max <= 0 || s.main != nil || s.scrollRegionTop() != 1 || s.scrollRegionBottom() > s.rows {
		return
	}
	row := s.cells[0]
	width := len(row)
	for width > 0 && row[width-1] == (Cell{Char: ' '}) {
		width--
	}
	l := s.history.slot()
	l.text, l.width = s.appendCells(l.text[:0], row[:width]), width
}

// maxSGRCache bounds the remembered styles; true colour gradients could
// otherwise add one per cell.
const maxSGRCache = 256

func (h *lineHistory) style(st CellStyle) string {
	seq, ok := h.sgr[st]
	if !ok {
		if h.sgr == nil || len(h.sgr) >= maxSGRCache {
			h.sgr = make(map[CellStyle]string)
		}
		seq = sgrSequence(st)
		h.sgr[st] = seq
	}
	return seq
}

// appendCells renders cells with their colours and links and ends on the
// default style without a link.
func (s *Screen) appendCells(b []byte, cells []Cell) []byte {
	prev, link := CellStyle{}, uint16(0)
	for i := range cells {
		c := &cells[i]
		if c.link != link {
			link = c.link
			b = append(b, s.links.sequence(link)...)
		}
		if c.Style != prev {
			prev = c.Style
			b = append(b, s.history.style(prev)...)
		}
		switch {
		case c.Char == 0:
			b = append(b, ' ')
		case c.Char < utf8.RuneSelf:
			b = append(b, byte(c.Char))
		default:
			b = utf8.AppendRune(b, c.Char)
		}
	}
	if link != 0 {
		b = append(b, s.links.sequence(0)...)
	}
	if prev != (CellStyle{}) {
		b = append(b, "\x1b[0m"...)
	}
	return b
}

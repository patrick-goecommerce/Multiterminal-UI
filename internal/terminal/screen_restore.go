package terminal

import (
	"fmt"
	"strings"
)

// Restore renders everything a fresh terminal of the same size needs to go on
// with this screen's stream: the lines that scrolled off, both buffers, the
// modes, the cursor, and the beginning of a sequence that is still incomplete.
//
// Repaint is the other half of the pair: it draws the visible screen into a
// terminal that is already in use, which may be a person's own (mt read), so
// it leaves the modes alone.
func (s *Screen) Restore() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	var b strings.Builder
	b.WriteString("\x1b[0m")
	s.restoreHistory(&b)

	if m := s.main; m != nil {
		s.restoreCells(&b, m.cells)
		restoreRegion(&b, m.scrollTop, m.scrollBottom)
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b7\x1b[?%dh", m.savedRow+1, m.savedCol+1, m.mode)
	}
	s.restoreCells(&b, s.cells)
	if s.savedRow != 0 || s.savedCol != 0 {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b7", s.savedRow+1, s.savedCol+1)
	}
	restoreRegion(&b, s.scrollTop, s.scrollBottom)
	s.restoreCursor(&b)
	b.WriteString(s.modes.sequence())
	if s.style != (CellStyle{}) {
		b.WriteString(sgrSequence(s.style))
	}
	if s.links.open != 0 {
		b.WriteString(s.links.sequence(s.links.open))
	}
	b.WriteString(s.pendingInput())
	return b.String()
}

// restoreHistory writes the scrolled-off lines and pushes them out of view, so
// they end up in the viewer's scrollback and the screen below them is free.
func (s *Screen) restoreHistory(b *strings.Builder) {
	used := 0
	s.history.each(func(l scrolledLine) {
		b.Write(l.text)
		b.WriteString("\r\n")
		// A line from before the window got narrower wraps.
		used += max(1, (l.width+s.cols-1)/s.cols)
	})
	if used > 0 {
		fmt.Fprintf(b, "\x1b[%d;1H%s", s.rows, strings.Repeat("\n", min(used, s.rows-1)))
	}
}

// restoreCells paints a grid with absolute rows and wrapping off: a row that
// is full, or wider than the mirror thinks, must not push the next one down.
func (s *Screen) restoreCells(b *strings.Builder, cells [][]Cell) {
	b.WriteString("\x1b[?7l")
	for r, row := range cells {
		width := len(row)
		for width > 0 && row[width-1] == (Cell{Char: ' '}) {
			width--
		}
		if width > 0 {
			fmt.Fprintf(b, "\x1b[%d;1H", r+1)
			b.Write(s.appendCells(nil, row[:width]))
		}
	}
	b.WriteString("\x1b[?7h")
}

func restoreRegion(b *strings.Builder, top, bottom int) {
	if top > 0 {
		fmt.Fprintf(b, "\x1b[%d;%dr", top, bottom)
	}
}

// restoreCursor places the cursor. One that waits behind a full row is put
// there by printing the row's last cell again: the next character has to wrap,
// not overwrite it.
func (s *Screen) restoreCursor(b *strings.Builder) {
	row := s.curRow + 1
	if s.modes.private[6] {
		b.WriteString("\x1b[?6h")
		row -= s.scrollRegionTop() - 1
	}
	fmt.Fprintf(b, "\x1b[%d;%dH", row, min(s.curCol+1, s.cols))
	if s.curCol >= s.cols {
		b.Write(s.appendCells(nil, s.cells[s.curRow][s.cols-1:]))
	}
}

// pendingInput is the start of a sequence whose end has not arrived yet.
func (s *Screen) pendingInput() string {
	switch s.state {
	case stateESC:
		return "\x1b"
	case stateESCInter:
		return "\x1b" + string(s.escInter)
	case stateCSI:
		return "\x1b[" + string(s.csiBuf)
	case stateOSC:
		return "\x1b]" + string(s.oscBuf)
	case stateOSCEsc:
		return "\x1b]" + string(s.oscBuf) + "\x1b"
	case stateString:
		return "\x1b" + string(s.escInter)
	case stateStringEsc:
		return "\x1b" + string(s.escInter) + "\x1b"
	}
	return string(s.utf8Buf[:s.utf8Got])
}

// Package terminal provides VT100 terminal emulation and PTY session management.
//
// The Screen type maintains a virtual terminal screen buffer that processes
// raw byte output (including ANSI escape sequences) and stores the resulting
// character grid. This allows embedding real terminal content inside a
// Bubbletea TUI.
package terminal

import (
	"sync"
)

// ---------------------------------------------------------------------------
// Cell – a single character cell on the screen
// ---------------------------------------------------------------------------

// CellStyle holds the visual attributes of a single cell.
type CellStyle struct {
	FG        int  // foreground colour (0 = default, 1-8 standard, 9-16 bright, 17-256 palette, 257+ truecolor encoded)
	BG        int  // background colour (same encoding)
	Bold      bool // SGR 1
	Dim       bool // SGR 2
	Italic    bool // SGR 3
	Underline bool // SGR 4
	Reverse   bool // SGR 7
	Strike    bool // SGR 9
}

// Cell represents one character position on the terminal screen.
type Cell struct {
	Char  rune
	link  uint16 // OSC 8 target (screen_links.go); sits in padding, costs nothing
	Style CellStyle
}

// ---------------------------------------------------------------------------
// Screen – VT100 virtual terminal
// ---------------------------------------------------------------------------

// parserState tracks the ANSI escape sequence parser automaton.
type parserState int

const (
	stateNormal    parserState = iota
	stateESC                   // received ESC (\x1b)
	stateCSI                   // received ESC [
	stateOSC                   // received ESC ]
	stateOSCEsc                // received ESC while inside an OSC (possible ST: ESC \)
	stateESCInter              // received ESC and an intermediate byte, e.g. ESC (
	stateString                // inside a DCS, SOS, PM or APC string
	stateStringEsc             // received ESC inside such a string
)

// Screen is a VT100-compatible virtual terminal screen buffer.
// It accepts raw byte output via Write and maintains a grid of Cells
// that can be read back for rendering.
//
// Thread-safety: all public methods acquire an internal mutex so the
// screen can safely be written to from a PTY reader goroutine while
// the Bubbletea render loop reads cells.
type Screen struct {
	mu sync.Mutex

	rows, cols int
	cells      [][]Cell
	curRow     int
	curCol     int
	style      CellStyle // current drawing style (set by SGR)

	// Parser state
	state    parserState
	csiBuf   []byte // collects CSI parameter bytes
	oscBuf   []byte // collects OSC payload
	savedRow int    // DEC save cursor
	savedCol int

	escInter byte // the byte after ESC that opened stateESCInter/stateString

	modes   screenModes
	main    *mainBuffer // the normal screen while the alternate one shows
	history lineHistory
	links   linkTable

	// Scroll region (1-indexed, inclusive). Zero means "use full screen".
	scrollTop    int
	scrollBottom int

	// Title reported by OSC sequences (e.g. xterm window title).
	Title string

	// UTF-8 multi-byte decoder state
	utf8Buf [4]byte // buffered UTF-8 bytes
	utf8Len int     // total bytes expected (2, 3, or 4); 0 = not in sequence
	utf8Got int     // bytes collected so far

	// Pre-allocated blank line template for fast scroll operations.
	// Copied via copy() instead of allocating + initialising each time.
	blankLine []Cell
}

// makeBlankLine allocates a single row of blank cells.
func makeBlankLine(cols int) []Cell {
	line := make([]Cell, cols)
	for i := range line {
		line[i] = Cell{Char: ' '}
	}
	return line
}

// NewScreen allocates a Screen of the given dimensions.
func NewScreen(rows, cols int) *Screen {
	s := &Screen{rows: rows, cols: cols}
	s.cells = makeGrid(rows, cols)
	s.blankLine = makeBlankLine(cols)
	return s
}

// makeGrid allocates a rows×cols grid of blank cells.
func makeGrid(rows, cols int) [][]Cell {
	g := make([][]Cell, rows)
	for r := range g {
		g[r] = make([]Cell, cols)
		for c := range g[r] {
			g[r][c] = Cell{Char: ' '}
		}
	}
	return g
}

// resizeGrid returns a rows×cols copy of g, cut or padded at the bottom right.
func resizeGrid(g [][]Cell, rows, cols int) [][]Cell {
	ng := makeGrid(rows, cols)
	for r := 0; r < rows && r < len(g); r++ {
		copy(ng[r], g[r])
	}
	return ng
}

// Resize changes the screen dimensions, preserving content where possible.
func (s *Screen) Resize(rows, cols int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.cells = resizeGrid(s.cells, rows, cols)
	if s.main != nil {
		s.main.cells = resizeGrid(s.main.cells, rows, cols)
		s.main.scrollTop, s.main.scrollBottom = 0, 0
	}
	if rows != s.rows {
		// A region from the old height would stop the screen from scrolling.
		s.scrollTop, s.scrollBottom = 0, 0
	}
	s.rows = rows
	s.cols = cols
	s.blankLine = makeBlankLine(cols)
	// Clamp cursor
	if s.curRow >= rows {
		s.curRow = rows - 1
	}
	if s.curCol >= cols {
		s.curCol = cols - 1
	}
}

// Rows returns the current row count.
func (s *Screen) Rows() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rows
}

// Cols returns the current column count.
func (s *Screen) Cols() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cols
}

// CellAt returns the cell at (row, col). Out-of-bounds returns a blank cell.
func (s *Screen) CellAt(row, col int) Cell {
	s.mu.Lock()
	defer s.mu.Unlock()
	if row < 0 || row >= s.rows || col < 0 || col >= s.cols {
		return Cell{Char: ' '}
	}
	return s.cells[row][col]
}

// Cursor returns the current cursor position (row, col).
func (s *Screen) Cursor() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.curRow, s.curCol
}

// ---------------------------------------------------------------------------
// Write – process raw terminal output bytes
// ---------------------------------------------------------------------------

// Write processes raw bytes from a PTY. It interprets control characters
// and ANSI escape sequences to update the screen buffer.
// Implements io.Writer.
func (s *Screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, b := range p {
		s.processByte(b)
	}
	return len(p), nil
}

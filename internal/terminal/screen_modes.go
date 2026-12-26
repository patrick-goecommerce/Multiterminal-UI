package terminal

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

// screenModes is what a program switched on or off in its terminal, apart
// from the text it drew. The screen itself needs almost none of it. A viewer
// that has to build its terminal anew does: without bracketed paste a pasted
// block runs line by line, without application cursor keys the arrows stop
// working (issue #228).
//
// Groups follow xterm.js, the viewer this is for: of the mouse protocols the
// last one set wins and resetting any of them ends mouse reports.
type screenModes struct {
	private     map[int]bool // DECSET/DECRST numbers without a field below
	mouse       int          // 9, 1000, 1002, 1003 or 0
	mouseEnc    int          // 1006, 1016 or 0
	insert      bool         // IRM
	newline     bool         // LNM
	keypad      bool         // DECKPAM
	cursorStyle int          // DECSCUSR, 0 = the viewer's default
	otherKeys   int          // xterm modifyOtherKeys
	kitty       []int        // kitty keyboard flags, innermost last
	charsets    [4]byte      // designations of G0 to G3, 0 = ASCII
	shift       bool         // SO: G1 is in use
}

// defaultOn are the private modes a fresh terminal has set.
var defaultOn = map[int]bool{7: true, 25: true}

func (m *screenModes) setPrivate(n int, on bool) {
	switch n {
	case 3, 1048:
		// 132 columns resizes the terminal, 1048 is a cursor save: neither is
		// a state to bring back.
	case 9, 1000, 1002, 1003:
		m.mouse = 0
		if on {
			m.mouse = n
		}
	case 1006, 1016:
		m.mouseEnc = 0
		if on {
			m.mouseEnc = n
		}
	case 66:
		m.keypad = on
	default:
		if on == defaultOn[n] {
			delete(m.private, n)
			return
		}
		if m.private == nil {
			m.private = make(map[int]bool)
		}
		m.private[n] = on
	}
}

// softReset is DECSTR as xterm.js does it: the mouse stays.
func (m *screenModes) softReset() {
	*m = screenModes{mouse: m.mouse, mouseEnc: m.mouseEnc, otherKeys: m.otherKeys, kitty: m.kitty}
}

// sequence sets everything that differs from a fresh terminal. Origin mode
// (6) is left out: it moves the cursor, so Restore places it itself.
func (m *screenModes) sequence() string {
	var b strings.Builder
	nums := make([]int, 0, len(m.private))
	for n := range m.private {
		if n != 6 {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	for _, n := range nums {
		final := byte('l')
		if m.private[n] {
			final = 'h'
		}
		fmt.Fprintf(&b, "\x1b[?%d%c", n, final)
	}
	for _, n := range []int{m.mouse, m.mouseEnc} {
		if n != 0 {
			fmt.Fprintf(&b, "\x1b[?%dh", n)
		}
	}
	if m.insert {
		b.WriteString("\x1b[4h")
	}
	if m.newline {
		b.WriteString("\x1b[20h")
	}
	if m.keypad {
		b.WriteString("\x1b=")
	}
	if m.cursorStyle != 0 {
		fmt.Fprintf(&b, "\x1b[%d q", m.cursorStyle)
	}
	if m.otherKeys != 0 {
		fmt.Fprintf(&b, "\x1b[>4;%dm", m.otherKeys)
	}
	for _, flags := range m.kitty {
		fmt.Fprintf(&b, "\x1b[>%du", flags)
	}
	for i, c := range m.charsets {
		if c != 0 {
			b.WriteString("\x1b" + string("()*+"[i]) + string(c))
		}
	}
	if m.shift {
		b.WriteByte(0x0e)
	}
	return b.String()
}

// maxKittyStack bounds what a program can pile up; the protocol asks for a
// limit and leaves its size open.
const maxKittyStack = 16

// dispatchModes handles the CSI sequences that carry a private prefix or an
// intermediate byte, plus the ANSI modes. It reports whether the sequence is
// dealt with: "CSI > 4 ; 2 m" is a keyboard mode and not a colour.
func (s *Screen) dispatchModes(cmd byte) bool {
	if len(s.csiBuf) == 0 {
		return cmd == 'h' || cmd == 'l'
	}
	m := &s.modes
	params := s.parseCSIParams()
	prefix, last := s.csiBuf[0], s.csiBuf[len(s.csiBuf)-1]
	switch {
	case last == ' ' && cmd == 'q':
		// "CSI SP q" without a number means 1.
		m.cursorStyle = 1
		if n := bytes.TrimSuffix(s.csiBuf, []byte{' '}); len(n) > 0 {
			fmt.Sscanf(string(n), "%d", &m.cursorStyle)
		}
		return true
	case prefix == '!' && cmd == 'p':
		m.softReset()
		s.style = CellStyle{}
		s.scrollTop, s.scrollBottom, s.savedRow, s.savedCol = 0, 0, 0, 0
		return true
	case last >= 0x20 && last <= 0x2F:
		return true // some other intermediate: nothing the screen knows
	case prefix == '?' && (cmd == 'h' || cmd == 'l'):
		for _, n := range params {
			if n == 47 || n == 1047 || n == 1049 {
				s.switchBuffer(n, cmd == 'h')
				continue
			}
			m.setPrivate(n, cmd == 'h')
			if n == 6 {
				s.curRow, s.curCol = 0, 0
			}
		}
		return true
	case prefix == '?' && (cmd == 'J' || cmd == 'K'):
		return false // selective erase: no protected cells here, so a plain one
	case prefix == '>' && cmd == 'm':
		if len(params) == 0 {
			m.otherKeys = 0
		} else if params[0] == 4 {
			m.otherKeys = paramDefault(params, 1, 0)
		}
		return true
	case prefix == '>' && cmd == 'u':
		if len(m.kitty) < maxKittyStack {
			m.kitty = append(m.kitty[:len(m.kitty):len(m.kitty)], paramDefault(params, 0, 0))
		}
		return true
	case prefix == '<' && cmd == 'u':
		m.kitty = m.kitty[:max(0, len(m.kitty)-paramDefault(params, 0, 1))]
		return true
	case prefix >= '<' && prefix <= '?':
		return true // queries and the rest of the private space
	case cmd == 'h' || cmd == 'l':
		for _, n := range params {
			switch n {
			case 4:
				m.insert = cmd == 'h'
			case 20:
				m.newline = cmd == 'h'
			}
		}
		return true
	}
	return false
}

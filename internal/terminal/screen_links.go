package terminal

// maxLinks bounds the link table. Once it is full, targets no cell shows any
// more are dropped.
const maxLinks = 1024

// linkTable numbers the OSC 8 targets the screen's cells point at. A cell
// holds the number instead of the string: it is copied on every scroll.
type linkTable struct {
	targets []string // "params;uri" by number; 0 is no link
	numbers map[string]uint16
	open    uint16 // the link new characters belong to
}

func (s *Screen) openLink(target string) {
	t := &s.links
	if target == ";" || target == "" {
		t.open = 0
		return
	}
	n, ok := t.numbers[target]
	if !ok {
		if len(t.targets) > maxLinks {
			s.dropUnusedLinks()
		}
		if t.numbers == nil {
			t.numbers, t.targets = make(map[string]uint16), []string{""}
		}
		if len(t.targets) > maxLinks { // that many on one screen: this one stays plain text
			t.open = 0
			return
		}
		n = uint16(len(t.targets))
		t.targets = append(t.targets, target)
		t.numbers[target] = n
	}
	t.open = n
}

// dropUnusedLinks renumbers the table to what the cells still use.
func (s *Screen) dropUnusedLinks() {
	old := s.links.targets
	s.links = linkTable{targets: []string{""}, numbers: make(map[string]uint16)}
	grids := [][][]Cell{s.cells}
	if s.main != nil {
		grids = append(grids, s.main.cells)
	}
	for _, g := range grids {
		for _, row := range g {
			for c := range row {
				if row[c].link == 0 {
					continue
				}
				target := old[row[c].link]
				n, ok := s.links.numbers[target]
				if !ok {
					n = uint16(len(s.links.targets))
					s.links.targets = append(s.links.targets, target)
					s.links.numbers[target] = n
				}
				row[c].link = n
			}
		}
	}
}

func (t *linkTable) sequence(n uint16) string {
	if n == 0 {
		return "\x1b]8;;\x1b\\"
	}
	return "\x1b]8;" + t.targets[n] + "\x1b\\"
}

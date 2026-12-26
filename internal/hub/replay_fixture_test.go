package hub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// replayFixture is read by frontend/src/lib/terminal-rebuild.test.ts, which
// plays it into a real xterm.js. The replay is written here and parsed there,
// so neither side alone can show that a rebuilt terminal is the same one.
//
//	UPDATE_REPLAY_FIXTURE=1 go test ./internal/hub/ -run TestReplayFixture
var replayFixture = filepath.Join("..", "..", "frontend", "src", "lib", "testdata", "replay.json")

type fixtureCase struct {
	Name   string          `json:"name"`
	Stream []ReplaySegment `json:"stream"`
	Replay Replay          `json:"replay"`
}

func fixtureCases() []fixtureCase {
	agent := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "\x1b[38;5;%dm● Schritt %d\x1b[0m prüft https://example.com/%d\r\n", 100+i%50, i, i)
			fmt.Fprintf(&b, "\x1b[2m· denkt nach %d\x1b[0m\r\x1b[2K", i)
		}
		return b.String()
	}
	// What Claude Code switches on once at its start, long before the ring's
	// oldest byte. The queries (DA, XTVERSION) and the clipboard write must not
	// act a second time.
	boot := "\x1b[?2004h\x1b[?1004h\x1b[>4;2m\x1b[?1h\x1b=\x1b[c\x1b[>q\x1b]52;c;YWx0\x07"
	prompt := "\x1b[?25l> Weiter?\x1b[?25h\x1b[c\x1b]52;c;bmV1\x07"

	cases := []fixtureCase{
		{Name: "agent, modes set before the ring", Stream: []ReplaySegment{
			{Rows: 24, Cols: 80, Data: []byte(boot + "Start\r\n")},
			{Rows: 30, Cols: 100, Data: []byte(agent(120))},
			{Rows: 30, Cols: 60, Data: []byte(agent(20) + prompt)},
		}},
		{Name: "full screen program with mouse", Stream: []ReplaySegment{
			{Rows: 20, Cols: 60, Data: []byte("$ htop\r\n\x1b[?1049h\x1b[?1002h\x1b[?1006h\x1b[?25l\x1b[5 q\x1b[H\x1b[2JRahmen oben" +
				strings.Repeat("\x1b[10;5Hwert 12345\x1b[11;5Hwert 67890", 200))},
		}},
		{Name: "short, nothing evicted", Stream: []ReplaySegment{
			{Rows: 10, Cols: 40, Data: []byte("\x1b[?2004h$ ls 日本 \U0001F680\r\n")},
		}},
		{Name: "paste protection switched off again", Stream: []ReplaySegment{
			{Rows: 24, Cols: 80, Data: []byte(boot + agent(60) + "\x1b[?2004l\x1b[?1004l\x1b[?1l\x1b>" + agent(60) + "$ ")},
		}},
	}
	for i := range cases {
		c := &cases[i]
		r := NewReplayRing(2048, c.Stream[0].Rows, c.Stream[0].Cols, 5000)
		for _, seg := range c.Stream {
			r.NoteSize(seg.Rows, seg.Cols)
			for rest := seg.Data; len(rest) > 0; { // odd chunks cut sequences
				n := min(701, len(rest))
				_, _ = r.Write(rest[:n])
				rest = rest[n:]
			}
		}
		c.Replay = r.Replay()
	}
	return cases
}

func TestReplayFixtureIsCurrent(t *testing.T) {
	want, err := json.Marshal(fixtureCases())
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if os.Getenv("UPDATE_REPLAY_FIXTURE") != "" {
		if err := os.MkdirAll(filepath.Dir(replayFixture), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(replayFixture, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(replayFixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
		t.Error("the replay changed: run with UPDATE_REPLAY_FIXTURE=1 and rerun the frontend tests")
	}
}

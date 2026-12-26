package mcplazy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/discovery"
)

// rig is a gateway with a home directory of its own and one user server
// called "fake".
type rig struct {
	t      *testing.T
	g      *Gateway
	dir    string // the pane's directory
	home   string
	starts string // one line per started process
}

func newRig(t *testing.T, env map[string]string) *rig {
	t.Helper()
	base := t.TempDir()
	r := &rig{t: t, dir: filepath.Join(base, "work"), home: filepath.Join(base, "home"), starts: filepath.Join(base, "starts")}
	_ = os.MkdirAll(r.dir, 0o755)
	def := map[string]string{"MCPLAZY_FAKE": "1", "FAKE_STARTS": r.starts}
	for k, v := range env {
		def[k] = v
	}
	r.write(".claude.json", map[string]any{"mcpServers": map[string]any{
		"fake":   map[string]any{"command": os.Args[0], "env": def},
		"remote": map[string]any{"type": "http", "url": "https://example.invalid/mcp"},
	}})
	r.g = New(Options{Dir: filepath.Join(base, "state")})
	r.g.paths = func([]string) claudePaths {
		return claudePaths{home: filepath.Join(r.home, ".claude"), state: filepath.Join(r.home, ".claude.json"), managed: filepath.Join(base, "managed")}
	}
	t.Cleanup(r.g.Close)
	return r
}

func (r *rig) write(name string, v any) {
	r.t.Helper()
	p := filepath.Join(r.home, name)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	data, _ := json.Marshal(v)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// pids returns every process the fake server was started as.
func (r *rig) pids() []int {
	data, _ := os.ReadFile(r.starts)
	var out []int
	for _, f := range strings.Fields(string(data)) {
		n, _ := strconv.Atoi(f)
		out = append(out, n)
	}
	return out
}

func (r *rig) running() (n int) {
	for _, p := range r.pids() {
		if discovery.ProcessAlive(p) {
			n++
		}
	}
	return n
}

func (r *rig) waitRunning(want int) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if r.running() == want {
			return
		}
	}
	r.t.Fatalf("running servers = %d, want %d", r.running(), want)
}

// entry is a server as the pane's config file describes it.
type entry struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Timeout int               `json:"timeout"`
}

func (r *rig) launch(key string, argv ...string) map[string]entry {
	r.t.Helper()
	out := r.g.Prepare(key, append([]string{"claude"}, argv...), r.dir, os.Environ())
	if len(out) < 2 || out[len(out)-2] != "--mcp-config" {
		r.t.Fatalf("no config in %v", out)
	}
	return readEntries(r.t, out[len(out)-1])
}

func readEntries(t *testing.T, path string) map[string]entry {
	t.Helper()
	var f struct {
		MCPServers map[string]entry `json:"mcpServers"`
	}
	if !readJSON(path, &f) {
		t.Fatalf("unreadable config %s", path)
	}
	return f.MCPServers
}

func request(t *testing.T, e entry, method string, change func(*http.Request), body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, e.URL, strings.NewReader(body))
	for k, v := range e.Headers {
		req.Header.Set(k, v)
	}
	if change != nil {
		change(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// rpc sends one request and returns the message with its ID.
func rpc(t *testing.T, e entry, method string, params any) message {
	t.Helper()
	m := notification(method, params)
	m.ID = json.RawMessage("7")
	data, _ := json.Marshal(m)
	res := request(t, e, "POST", nil, string(data))
	if res.StatusCode != 200 {
		t.Fatalf("%s: status %d", method, res.StatusCode)
	}
	body, _ := io.ReadAll(res.Body)
	for _, line := range bytes.Split(body, []byte("\n")) {
		var a message
		if json.Unmarshal(bytes.TrimPrefix(line, []byte("data: ")), &a) == nil && string(a.ID) == "7" {
			return a
		}
	}
	t.Fatalf("%s: no answer in %q", method, body)
	return message{}
}

func callTool(t *testing.T, e entry, tool string, args map[string]string) (text string, isError bool) {
	t.Helper()
	a := rpc(t, e, "tools/call", map[string]any{"name": tool, "arguments": args})
	var res struct {
		IsError bool                    `json:"isError"`
		Content []struct{ Text string } `json:"content"`
	}
	if err := json.Unmarshal(a.Result, &res); err != nil || len(res.Content) == 0 {
		t.Fatalf("tool answer %s / %s", a.Result, a.Error)
	}
	return res.Content[0].Text, res.IsError
}

func connect(t *testing.T, e entry) {
	t.Helper()
	if a := rpc(t, e, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}}); len(a.Error) > 0 {
		t.Fatalf("initialize: %s", a.Error)
	}
}

// The acceptance criteria of the issue, in one pane's life.
func TestServerRunsOnlyWhileUsed(t *testing.T) {
	r := newRig(t, nil)
	r.g.idle = 300 * time.Millisecond

	e := r.launch("s1")["fake"]
	connect(t, e)
	if a := rpc(t, e, "tools/list", nil); !strings.Contains(string(a.Result), `"ping"`) {
		t.Fatalf("tools/list = %s", a.Result)
	}
	r.waitRunning(0) // the one start that read the list is over
	if n := len(r.pids()); n != 1 {
		t.Fatalf("reading the list took %d starts, want 1", n)
	}

	// A second pane knows the list without any process.
	e2 := r.launch("s2")["fake"]
	connect(t, e2)
	rpc(t, e2, "tools/list", nil)
	if n := len(r.pids()); n != 1 {
		t.Fatalf("a fresh pane started a server (%d starts)", n)
	}

	first, _ := callTool(t, e2, "ping", nil)
	second, _ := callTool(t, e2, "ping", nil)
	if first != second || r.running() != 1 {
		t.Fatalf("two calls: pid %s and %s, %d running; want one server", first, second, r.running())
	}
	r.waitRunning(0)

	third, _ := callTool(t, e2, "ping", nil)
	if third == first {
		t.Fatal("server was not restarted after the idle stop")
	}
}

func TestIdleTimeoutIsTenMinutes(t *testing.T) {
	if g := New(Options{Dir: t.TempDir()}); g.idle != 10*time.Minute {
		t.Fatalf("idle = %s", g.idle)
	}
}

func TestLongCallIsNotIdle(t *testing.T) {
	r := newRig(t, nil)
	r.g.idle = 100 * time.Millisecond
	e := r.launch("s1")["fake"]
	if text, isErr := callTool(t, e, "sleep", map[string]string{"for": "700ms"}); isErr {
		t.Fatalf("a running call was cut off: %s", text)
	}
}

func TestReleaseLeavesNoProcess(t *testing.T) {
	r := newRig(t, map[string]string{"FAKE_STUBBORN": "1"})
	a, b := r.launch("s1")["fake"], r.launch("s2")["fake"]
	callTool(t, a, "ping", nil)
	callTool(t, b, "ping", nil)
	if r.running() != 2 {
		t.Fatalf("%d running, want one per pane", r.running())
	}
	r.g.Release("s1")
	if r.running() != 1 {
		t.Fatalf("%d running after closing one pane, want the other's", r.running())
	}
	if res := request(t, a, "POST", nil, `{}`); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a closed pane's token still answers: %d", res.StatusCode)
	}
	r.g.Close()
	if r.running() != 0 {
		t.Fatal("a server outlived the gateway")
	}
	if left, _ := filepath.Glob(filepath.Join(r.g.paneDir(), "*")); len(left) != 0 {
		t.Fatalf("config files left behind: %v", left)
	}
}

func TestReleaseDuringStart(t *testing.T) {
	r := newRig(t, map[string]string{"FAKE_SLOW": "30s"})
	e := r.launch("s1")["fake"]
	done := make(chan string, 1)
	go func() {
		text, _ := callTool(t, e, "ping", nil)
		done <- text
	}()
	r.waitRunning(1)
	r.g.Release("s1")
	if r.running() != 0 {
		t.Fatal("a server that was still starting outlived its pane")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting call was not answered")
	}
}

func TestOnlyTheOwnPaneGetsIn(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.launch("s1")["fake"], r.launch("s2")["fake"]
	if a.Headers["Authorization"] == b.Headers["Authorization"] {
		t.Fatal("two panes share a token")
	}
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for name, change := range map[string]func(*http.Request){
		"no token":      func(q *http.Request) { q.Header.Del("Authorization") },
		"wrong token":   func(q *http.Request) { q.Header.Set("Authorization", "Bearer x") },
		"origin":        func(q *http.Request) { q.Header.Set("Origin", "http://127.0.0.1") },
		"empty origin":  func(q *http.Request) { q.Header["Origin"] = []string{""} },
		"foreign host":  func(q *http.Request) { q.Host = "evil.example" },
		"localhost":     func(q *http.Request) { q.Host = "localhost:" + q.URL.Port() },
		"other server":  func(q *http.Request) { q.URL.Path = "/mcp/other" },
		"outside /mcp/": func(q *http.Request) { q.URL.Path = "/fake" },
	} {
		if res := request(t, a, "POST", change, ping); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, res.StatusCode)
		}
	}
	if res := request(t, a, "POST", nil, ping); res.StatusCode != 200 {
		t.Errorf("the pane itself: status %d", res.StatusCode)
	}
	if !strings.HasPrefix(a.URL, "http://127.0.0.1:") {
		t.Errorf("url %s", a.URL)
	}
}

func TestFailedStartIsExplainedWithoutSecrets(t *testing.T) {
	r := newRig(t, map[string]string{"API_KEY": "sk-very-secret", "FAKE_FAIL": "cannot reach backend"})
	r.write(".claude.json", map[string]any{"mcpServers": map[string]any{"fake": map[string]any{
		"command": os.Args[0], "args": []string{"--token=tok-123456"},
		"env": map[string]string{"MCPLAZY_FAKE": "1", "API_KEY": "sk-very-secret", "FAKE_FAIL": "bad key sk-very-secret or tok-123456"},
	}}})
	var logged bytes.Buffer
	captureLog(t, &logged)
	text, isErr := callTool(t, r.launch("s1")["fake"], "ping", nil)
	if !isErr || !strings.Contains(text, `"fake" konnte nicht gestartet werden`) {
		t.Fatalf("answer = %q (error %v)", text, isErr)
	}
	for _, secret := range []string{"sk-very-secret", "tok-123456"} {
		if strings.Contains(text, secret) || strings.Contains(logged.String(), secret) {
			t.Fatalf("%s leaked:\n%s\n%s", secret, text, logged.String())
		}
	}
}

func TestServerThatDiesIsReportedAndRestarted(t *testing.T) {
	r := newRig(t, nil)
	e := r.launch("s1")["fake"]
	if text, isErr := callTool(t, e, "die", nil); !isErr || !strings.Contains(text, "beendet") {
		t.Fatalf("answer = %q (error %v)", text, isErr)
	}
	if text, isErr := callTool(t, e, "ping", nil); isErr {
		t.Fatalf("no restart: %s", text)
	}
}

func TestServerRunsInThePane(t *testing.T) {
	t.Setenv("PANE_VALUE", "from-the-pane")
	r := newRig(t, map[string]string{"EXPANDED": "${PANE_VALUE}/${UNSET:-dflt}/${UNSET}"})
	e := r.launch("s1", "--session-id", "abc")["fake"]
	got, _ := callTool(t, e, "cwd", nil)
	want, _ := filepath.EvalSymlinks(r.dir)
	if g, _ := filepath.EvalSymlinks(got); normPath(g) != normPath(want) {
		t.Errorf("cwd = %s, want %s", got, want)
	}
	for name, want := range map[string]string{
		"PANE_VALUE": "from-the-pane", "EXPANDED": "from-the-pane/dflt/${UNSET}",
		"CLAUDE_PROJECT_DIR": r.dir, "CLAUDE_CODE_SESSION_ID": "abc",
	} {
		if got, _ := callTool(t, e, "env", map[string]string{"name": name}); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// A server can have new tools although its configuration is the same. The
// next real start notices, and tells a client that is listening.
func TestChangedToolListReachesTheClient(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tool")
	_ = os.WriteFile(file, []byte("old"), 0o600)
	r := newRig(t, map[string]string{"FAKE_TOOL_FILE": file})
	e := r.launch("s1")["fake"]
	connect(t, e)
	_ = os.WriteFile(file, []byte("new"), 0o600)
	if a := rpc(t, e, "tools/list", nil); !strings.Contains(string(a.Result), `"old"`) {
		t.Fatalf("not answered from the cache: %s", a.Result)
	}
	listen := bufio.NewScanner(request(t, e, "GET", nil, "").Body)
	callTool(t, e, "ping", nil)
	for listen.Scan() {
		if strings.Contains(listen.Text(), "notifications/tools/list_changed") {
			break
		}
	}
	if a := rpc(t, e, "tools/list", nil); !strings.Contains(string(a.Result), `"new"`) {
		t.Fatalf("list after the change: %s", a.Result)
	}
}

func TestServerCanAskTheClient(t *testing.T) {
	r := newRig(t, nil)
	e := r.launch("s1")["fake"]
	body := bufio.NewScanner(request(t, e, "POST", nil, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"ask"}}`).Body)
	for body.Scan() {
		if strings.Contains(body.Text(), "roots/list") {
			request(t, e, "POST", nil, `{"jsonrpc":"2.0","id":"q1","result":{"roots":["here"]}}`)
		}
		if strings.Contains(body.Text(), `"id":7`) {
			if !strings.Contains(body.Text(), "here") {
				t.Fatalf("the answer did not arrive: %s", body.Text())
			}
			return
		}
	}
	t.Fatal("the server's question never reached the client")
}

// What a client asks while connecting must not start a process, whatever new
// protocol revision it probes for.
func TestProbingStartsNothing(t *testing.T) {
	r := newRig(t, nil)
	e := r.launch("s1")["fake"]
	connect(t, e)
	n := len(r.pids())
	for _, m := range []string{"server/discover", "ping", "logging/setLevel", "tools/list", "prompts/list", "tasks/list"} {
		rpc(t, e, m, nil)
	}
	if got := len(r.pids()); got != n {
		t.Fatalf("%d starts, want %d", got, n)
	}
	if a := rpc(t, e, "server/discover", nil); !strings.Contains(string(a.Error), "-32601") {
		t.Fatalf("server/discover = %s", a.Error)
	}
}

// A server that is broken would otherwise be started again by every new pane,
// only to fail again.
func TestBrokenServerIsNotAskedByEveryPane(t *testing.T) {
	r := newRig(t, map[string]string{"FAKE_FAIL": "broken"})
	for _, key := range []string{"s1", "s2", "s3"} {
		a := rpc(t, r.launch(key)["fake"], "initialize", map[string]any{})
		if !strings.Contains(string(a.Error), "konnte nicht gestartet werden") {
			t.Fatalf("%s: initialize = %s %s", key, a.Result, a.Error)
		}
	}
	if n := len(r.pids()); n != 1 {
		t.Fatalf("%d starts for three panes, want 1", n)
	}
	// After a while it gets another chance.
	r.g.store.retryAfter = 0
	rpc(t, r.launch("s4")["fake"], "initialize", map[string]any{})
	if n := len(r.pids()); n != 2 {
		t.Fatalf("%d starts, want a second one after the wait", n)
	}
}

// Reading a list ends with the last pane that wanted it, not before.
func TestReadingTheListEndsWithItsLastPane(t *testing.T) {
	r := newRig(t, map[string]string{"FAKE_SLOW": "60s"})
	for _, key := range []string{"s1", "s2"} {
		e := r.launch(key)["fake"]
		go func() {
			req, _ := http.NewRequest("POST", e.URL, strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"initialize","params":{}}`))
			req.Header.Set("Authorization", e.Headers["Authorization"])
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		}()
	}
	r.waitRunning(1)
	time.Sleep(300 * time.Millisecond) // both requests have joined by now
	r.g.Release("s1")
	time.Sleep(3 * time.Second) // longer than a server gets to stop
	if r.running() != 1 {
		t.Fatal("the other pane lost its server list")
	}
	r.g.Release("s2")
	r.waitRunning(0)
}

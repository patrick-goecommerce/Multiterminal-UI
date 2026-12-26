package mcplazy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/procs"
)

// stopGrace is how long a server gets to exit by itself once its input is
// closed, which is how the protocol says a client ends one.
const stopGrace = 2 * time.Second

// stderrTail is how much of a server's error output is kept for the message
// that explains a failed start.
const stderrTail = 2048

var errServerGone = errors.New("der Server hat sich beendet")

// conn is one running server process and the JSON-RPC traffic with it.
type conn struct {
	cmd  *exec.Cmd
	job  *procs.Job
	done chan struct{} // closed once the process is gone

	writeMu sync.Mutex
	stdin   io.WriteCloser

	lastSeen atomic.Int64 // UnixNano of the last message from the server

	mu      sync.Mutex
	nextID  int64
	pending map[int64]*pendingCall
	dead    bool

	stderr *tailBuffer
	// inbound receives what the server sends on its own: notifications and
	// requests to the client. Called from the read loop, so it must not block.
	inbound func(message)
}

type pendingCall struct {
	clientID json.RawMessage // the caller's own ID, for cancellation
	answer   chan message    // buffered, receives at most one message
}

// startConn runs the server and starts reading. The caller does the handshake.
func startConn(c command, inbound func(message)) (*conn, error) {
	cmd := buildCmd(c)
	procs.HideConsole(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	outR, outW := io.Pipe()
	k := &conn{
		cmd: cmd, stdin: stdin, done: make(chan struct{}),
		pending: map[int64]*pendingCall{}, inbound: inbound,
		stderr: &tailBuffer{max: stderrTail},
	}
	cmd.Stdout, cmd.Stderr = outW, k.stderr
	// A grandchild can keep the pipes open after the root has exited; without
	// a bound Wait would then never return.
	cmd.WaitDelay = procs.TreeWaitDelay

	// The job ends the whole tree if this process dies before it can.
	k.job = procs.NewJob()
	if err := cmd.Start(); err != nil {
		k.job.Release()
		return nil, err
	}
	k.job.Assign(cmd.Process.Pid)

	go k.readLoop(outR)
	go func() {
		_ = cmd.Wait()
		_ = outW.Close()
		k.job.Release() // whatever the root left behind
		k.fail()
		close(k.done)
	}()
	return k, nil
}

func (k *conn) readLoop(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadBytes('\n')
		var m message
		// Servers print banners to stdout; anything that is not a message is
		// skipped, as Claude Code does.
		if len(line) > 1 && json.Unmarshal(line, &m) == nil {
			k.receive(m)
		}
		if err != nil {
			return
		}
	}
}

func (k *conn) receive(m message) {
	k.lastSeen.Store(time.Now().UnixNano())
	if !m.isResponse() {
		if m.Method == "ping" && hasID(m.ID) {
			go func() { _ = k.send(resultMessage(m.ID, struct{}{})) }()
			return
		}
		if m.Method != "" {
			k.inbound(m)
		}
		return
	}
	id, err := strconv.ParseInt(string(m.ID), 10, 64)
	if err != nil {
		return
	}
	k.mu.Lock()
	p := k.pending[id]
	delete(k.pending, id)
	k.mu.Unlock()
	if p != nil {
		p.answer <- m
	}
}

// fail ends every waiting call once the process is gone.
func (k *conn) fail() {
	k.mu.Lock()
	k.dead = true
	pending := k.pending
	k.pending = map[int64]*pendingCall{}
	k.mu.Unlock()
	for _, p := range pending {
		close(p.answer)
	}
}

func (k *conn) send(m message) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	k.writeMu.Lock()
	defer k.writeMu.Unlock()
	_, err = k.stdin.Write(append(data, '\n'))
	return err
}

// call sends a request under an ID of its own and waits for the answer. The
// caller's ID is not used on the wire: a reconnecting client starts counting
// from zero again and would collide with calls that are still running.
func (k *conn) call(ctx context.Context, req message) (message, error) {
	p := &pendingCall{clientID: req.ID, answer: make(chan message, 1)}
	k.mu.Lock()
	if k.dead {
		k.mu.Unlock()
		return message{}, errServerGone
	}
	k.nextID++
	id := k.nextID
	k.pending[id] = p
	k.mu.Unlock()

	clientID := req.ID
	req.JSONRPC, req.ID = "2.0", json.RawMessage(strconv.FormatInt(id, 10))
	forget := func() {
		k.mu.Lock()
		delete(k.pending, id)
		k.mu.Unlock()
	}
	// The write can block on a server that does not read its input, so it must
	// not hold up the caller's own deadline.
	sent := make(chan error, 1)
	go func() { sent <- k.send(req) }()
	for {
		select {
		case err := <-sent:
			if err != nil {
				forget()
				return message{}, errServerGone
			}
			sent = nil
		case m, ok := <-p.answer:
			if !ok {
				return message{}, errServerGone
			}
			m.ID = clientID
			return m, nil
		case <-ctx.Done():
			forget()
			return message{}, ctx.Err()
		}
	}
}

// request is call for this package's own requests: it returns the result.
func (k *conn) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	req := notification(method, params)
	m, err := k.call(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(m.Error) > 0 {
		return nil, rpcError(m.Error)
	}
	return m.Result, nil
}

// cancel forwards a client's cancellation under the ID the server knows.
func (k *conn) cancel(params json.RawMessage) {
	var p map[string]json.RawMessage
	if json.Unmarshal(params, &p) != nil {
		return
	}
	k.mu.Lock()
	var id int64
	for n, call := range k.pending {
		if n > id && hasID(call.clientID) && string(call.clientID) == string(p["requestId"]) {
			id = n
		}
	}
	k.mu.Unlock()
	if id == 0 {
		return
	}
	p["requestId"] = json.RawMessage(strconv.FormatInt(id, 10))
	_ = k.send(notification("notifications/cancelled", p))
}

func (k *conn) alive() bool {
	select {
	case <-k.done:
		return false
	default:
		return true
	}
}

// close lets the server finish and returns once its processes are gone.
func (k *conn) close() { k.stop(stopGrace) }

// kill ends it at once. A closed pane ends its agent the same way, and
// whoever closed it is waiting, for instance to remove the worktree.
func (k *conn) kill() { k.stop(0) }

func (k *conn) stop(grace time.Duration) {
	// Not under writeMu: a write blocked on a stuck server holds that lock,
	// and closing the pipe is what frees it.
	_ = k.stdin.Close()
	select {
	case <-k.done:
		return
	case <-time.After(grace):
	}
	// The tree goes while its root is still there: taskkill /T follows parent
	// links and cannot reach children whose parent is already gone.
	procs.KillProcessTree(k.cmd.Process.Pid)
	_ = k.cmd.Process.Kill()
	<-k.done
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	b   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if over := len(t.b) - t.max; over > 0 {
		t.b = append([]byte(nil), t.b[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}

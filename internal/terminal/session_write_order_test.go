package terminal

import (
	"bytes"
	"runtime"
	"sync"
	"testing"

	gopty "github.com/aymanbagabas/go-pty"
)

// recordingPty keeps what is written to it and gives other goroutines a chance
// to run after every write.
type recordingPty struct {
	gopty.Pty
	mu  sync.Mutex
	got []byte
}

func (p *recordingPty) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.got = append(p.got, b...)
	p.mu.Unlock()
	runtime.Gosched()
	return len(b), nil
}

// A paste is longer than one chunk. What the queue, the MCP server or another
// window writes at the same time must not end up in the middle of it.
func TestSessionWrite_KeepsEachWriteInOnePiece(t *testing.T) {
	p := &recordingPty{}
	s := NewSession(1, 24, 80)
	s.setPty(p)

	const writers, size = 8, 20000
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(c byte) {
			defer wg.Done()
			if n, err := s.Write(bytes.Repeat([]byte{c}, size)); n != size || err != nil {
				t.Errorf("Write = %d, %v; want %d, nil", n, err, size)
			}
		}(byte('a' + i))
	}
	wg.Wait()

	if len(p.got) != writers*size {
		t.Fatalf("got %d bytes, want %d", len(p.got), writers*size)
	}
	for i := 0; i < len(p.got); i += size {
		if piece := p.got[i : i+size]; !bytes.Equal(piece, bytes.Repeat(piece[:1], size)) {
			t.Fatalf("the write at byte %d is mixed with another one", i)
		}
	}
}

// blockedPty never takes its input, like a program that stopped reading.
type blockedPty struct {
	gopty.Pty
	entered chan struct{}
	release chan struct{}
}

func (p *blockedPty) Write(b []byte) (int, error) {
	close(p.entered)
	<-p.release
	return len(b), nil
}

// A write stuck in the old process must not hold up the one after a wake-up.
func TestSessionWrite_NewProcessDoesNotWaitForTheOldOne(t *testing.T) {
	old := &blockedPty{entered: make(chan struct{}), release: make(chan struct{})}
	s := NewSession(1, 24, 80)
	s.setPty(old)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = s.Write([]byte("old"))
	}()
	<-old.entered

	next := &recordingPty{}
	s.mu.Lock()
	s.setPty(next)
	s.mu.Unlock()
	if _, err := s.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	if string(next.got) != "new" {
		t.Fatalf("got %q, want %q", next.got, "new")
	}
	close(old.release)
	<-done
}

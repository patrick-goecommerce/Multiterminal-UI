package hub

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// inputRecorder is a Host that keeps the input it is handed.
type inputRecorder struct {
	Host
	mu  sync.Mutex
	got strings.Builder
}

func (h *inputRecorder) Write(_ int, data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got.Write(data)
	return nil
}

func (h *inputRecorder) text() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.got.String()
}

// Input written one after the other has to reach the daemon's session in that
// order, although nobody waits for the daemon to confirm it (issue #237).
func TestRemote_InputKeepsItsOrder(t *testing.T) {
	rec := &inputRecorder{Host: newTestHost(t, nil)}
	addr, _ := serveHost(t, rec)
	r := dialTest(t, addr, nil)

	var want strings.Builder
	for i := 0; i < 2000; i++ {
		key := fmt.Sprintf("%d,", i)
		want.WriteString(key)
		if err := r.Write(1, []byte(key)); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}

	deadline := time.Now().Add(30 * time.Second)
	for len(rec.text()) < want.Len() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if rec.text() != want.String() {
		t.Error("the input arrived incomplete or in another order")
	}
}

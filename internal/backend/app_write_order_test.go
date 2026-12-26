package backend

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/patrick-goecommerce/Multiterminal-UI/internal/hub"
)

// writeRecorder is a Host that notes what is written to its sessions.
type writeRecorder struct {
	hub.Host
	getErr error
	got    string
}

func (h *writeRecorder) Get(id int) (hub.SessionSummary, error) {
	return hub.SessionSummary{ID: id}, h.getErr
}

func (h *writeRecorder) Write(_ int, data []byte) error {
	h.got += string(data)
	return nil
}

// Whether the pane sleeps is asked before every key. In daemon mode that is a
// request of its own, and one that timed out must not cost the key.
func TestWriteToSession_FailedLookupKeepsTheKey(t *testing.T) {
	a := newTestApp()
	t.Cleanup(a.host.Release)
	rec := &writeRecorder{Host: a.host, getErr: errors.New("timeout")}
	a.host = rec

	a.WriteToSession(a.ref(1), base64.StdEncoding.EncodeToString([]byte("ä")))

	if rec.got != "ä" {
		t.Errorf("wrote %q, want %q", rec.got, "ä")
	}
}

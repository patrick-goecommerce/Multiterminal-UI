package mcplazy

import (
	"io"
	"log"
	"testing"
)

func captureLog(t *testing.T, w io.Writer) {
	old := log.Writer()
	log.SetOutput(w)
	t.Cleanup(func() { log.SetOutput(old) })
}

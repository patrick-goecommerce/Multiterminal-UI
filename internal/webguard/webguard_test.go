package webguard

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestNoNewWindowsSandboxesWithoutPopups(t *testing.T) {
	served := false
	h := NoNewWindows(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served = true }))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?windowId=main", nil))

	if !served {
		t.Fatal("request did not reach the asset handler")
	}
	tokens := strings.Fields(rec.Header().Get("Content-Security-Policy"))
	if len(tokens) == 0 || tokens[0] != "sandbox" {
		t.Fatalf("policy is not a sandbox directive: %q", tokens)
	}
	// Without these the app itself stops working inside the sandbox.
	for _, want := range []string{"allow-same-origin", "allow-scripts", "allow-forms", "allow-modals", "allow-downloads"} {
		if !slices.Contains(tokens, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, token := range tokens {
		if strings.HasPrefix(token, "allow-popups") {
			t.Errorf("%s would let the page open windows again", token)
		}
	}
}

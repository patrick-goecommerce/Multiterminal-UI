// Package webguard keeps the app's web views from ever opening a window.
package webguard

import "net/http"

// sandboxPolicy sandboxes the document and deliberately omits allow-popups, so
// the browser engine itself refuses window.open, target="_blank" anchors and
// forms. The listed tokens are what the app needs to keep working.
//
// The obvious alternative, the Chromium switch --block-new-web-contents, has no
// effect in WebView2 (measured with runtime 159).
const sandboxPolicy = "sandbox allow-same-origin allow-scripts allow-forms allow-modals allow-downloads"

// NoNewWindows serves next with a policy that forbids new browser windows.
// Native Wails windows (detached tabs) are created from Go and are unaffected.
func NoNewWindows(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", sandboxPolicy)
		next.ServeHTTP(w, r)
	})
}

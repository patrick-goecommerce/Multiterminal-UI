package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A daemon outlives the settings dialog that changes the keep-alive, so it has
// to follow the config file without a restart, and stay silent when nobody
// switched it on.
func TestKeepAlivePolicyFollowsTheConfigFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	steps := []struct {
		name, yaml string
		want       time.Duration
	}{
		{"not configured", "theme: dark\n", 0},
		{"switched on", "keep_alive:\n  enabled: true\n  interval_minutes: 60\n", time.Hour},
		{"switched off again", "keep_alive:\n  enabled: false\n  interval_minutes: 60\n", 0},
	}
	for _, s := range steps {
		if err := os.WriteFile(filepath.Join(dir, ".multiterminal.yaml"), []byte(s.yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		p := keepAlivePolicy()
		if p.Every != s.want || (p.Message != "") != (s.want > 0) {
			t.Errorf("%s: policy = %+v, want Every %v", s.name, p, s.want)
		}
	}
}

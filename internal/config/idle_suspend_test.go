package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Idle-suspend is on unless the user wrote "false": an absent or null value
// must not switch it off, and an explicit choice survives the load.
func TestLoadIdleSuspendEnabled(t *testing.T) {
	cases := []struct {
		name, yaml string
		want       bool
	}{
		{"no config file", "", true},
		{"section missing", "theme: dark\n", true},
		{"enabled missing", "idle_suspend:\n  timeout_minutes: 60\n", true},
		{"enabled null", "idle_suspend:\n  enabled: null\n  timeout_minutes: 0\n", true},
		{"section null", "idle_suspend: null\n", true},
		{"explicit false", "idle_suspend:\n  enabled: false\n", false},
		{"explicit true", "idle_suspend:\n  enabled: true\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			if tc.yaml != "" {
				if err := os.WriteFile(filepath.Join(home, ".multiterminal.yaml"), []byte(tc.yaml), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := Load().IdleSuspend
			if got.Enabled == nil || *got.Enabled != tc.want {
				t.Errorf("Enabled = %v, want %v", got.Enabled, tc.want)
			}
			if got.TimeoutMinutes < MinIdleSuspendMinutes {
				t.Errorf("TimeoutMinutes = %d, want at least %d", got.TimeoutMinutes, MinIdleSuspendMinutes)
			}
		})
	}
}

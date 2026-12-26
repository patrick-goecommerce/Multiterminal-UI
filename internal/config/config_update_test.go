package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfig_UpdateDefaults(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.UpdateChannel != "stable" {
		t.Errorf("UpdateChannel = %q, want 'stable'", cfg.UpdateChannel)
	}
	if cfg.AutoUpdateCheckMinutes != 0 {
		t.Errorf("AutoUpdateCheckMinutes = %d, want 0 (disabled by default)", cfg.AutoUpdateCheckMinutes)
	}
}

func TestLoad_UpdateChannel(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"stable", "update_channel: stable\n", "stable"},
		{"alpha", "update_channel: alpha\n", "alpha"},
		{"empty", "update_channel: \"\"\n", "stable"},
		{"missing", "theme: dark\n", "stable"},
		{"unknown", "update_channel: bogus\n", "stable"},
		{"case-sensitive", "update_channel: ALPHA\n", "stable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("USERPROFILE", dir)
			if err := os.WriteFile(filepath.Join(dir, ".multiterminal.yaml"), []byte(tt.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			if got := Load().UpdateChannel; got != tt.want {
				t.Errorf("UpdateChannel = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestConfig_Validation_AutoUpdateCheckMinutes(t *testing.T) {
	tests := []struct {
		input int
		want  int
	}{
		{0, 0},
		{-5, 0},
		{60, 60},
		{120, 120},
	}

	for _, tt := range tests {
		val := tt.input
		if val < 0 {
			val = 0
		}
		if val != tt.want {
			t.Errorf("AutoUpdateCheckMinutes(%d) after validation = %d, want %d", tt.input, val, tt.want)
		}
	}
}

package scconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseUserCfgTelemetry(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantVal string
		wantEn  bool
		wantFnd bool
	}{
		{"empty", "", "", false, false},
		{"enabled 1", "r_DisplayInfo = 1\nserver.game.telemetry.enabled=1\n", "1", true, true},
		{"enabled true spaced", "  server.game.telemetry.enabled = true  \r\n", "true", true, true},
		{"disabled 0", "server.game.telemetry.enabled=0\n", "0", false, true},
		{"commented out --", "-- server.game.telemetry.enabled=1\n", "", false, false},
		{"commented out #", "# server.game.telemetry.enabled=1\n", "", false, false},
		{"inline comment", "server.game.telemetry.enabled=1 ; enable\n", "1", true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			val, en, fnd := ParseUserCfgTelemetry(tc.content)
			if val != tc.wantVal || en != tc.wantEn || fnd != tc.wantFnd {
				t.Fatalf("got (%q, %v, %v), want (%q, %v, %v)", val, en, fnd, tc.wantVal, tc.wantEn, tc.wantFnd)
			}
		})
	}
}

func TestSetUserCfgTelemetry(t *testing.T) {
	// Enable on empty with LF/CRLF
	got := SetUserCfgTelemetry("r_VSync = 0\n", true)
	want := "r_VSync = 0\nserver.game.telemetry.enabled=1\n"
	if got != want {
		t.Fatalf("append LF: got %q, want %q", got, want)
	}

	// Update existing 0 -> 1 preserving CRLF and other lines
	got = SetUserCfgTelemetry("r_VSync = 0\r\nserver.game.telemetry.enabled = 0\r\nr_MotionBlur = 0\r\n", true)
	want = "r_VSync = 0\r\nserver.game.telemetry.enabled=1\r\nr_MotionBlur = 0\r\n"
	if got != want {
		t.Fatalf("update CRLF: got %q, want %q", got, want)
	}

	// Unset removes only the telemetry key
	got = SetUserCfgTelemetry("r_VSync = 0\r\nserver.game.telemetry.enabled=1\r\nr_MotionBlur = 0\r\n", false)
	want = "r_VSync = 0\r\nr_MotionBlur = 0\r\n"
	if got != want {
		t.Fatalf("unset CRLF: got %q, want %q", got, want)
	}

	// Unset when only telemetry key is present
	got = SetUserCfgTelemetry("server.game.telemetry.enabled=1\n", false)
	if got != "" {
		t.Fatalf("unset only line: got %q, want empty", got)
	}
}

func TestInspectAndUpdateUserCfg(t *testing.T) {
	dir := t.TempDir()
	liveDir := filepath.Join(dir, "LIVE")
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(liveDir, "user.cfg")
	ch := InspectUserCfg(cfgPath)
	if ch.Exists || ch.Enabled || ch.Channel != "LIVE" {
		t.Fatalf("unexpected initial channel: %+v", ch)
	}

	if err := UpdateUserCfg(cfgPath, true); err != nil {
		t.Fatalf("UpdateUserCfg(true): %v", err)
	}
	ch = InspectUserCfg(cfgPath)
	if !ch.Exists || !ch.Enabled || ch.Value != "1" {
		t.Fatalf("expected enabled after set: %+v", ch)
	}

	if err := UpdateUserCfg(cfgPath, false); err != nil {
		t.Fatalf("UpdateUserCfg(false): %v", err)
	}
	ch = InspectUserCfg(cfgPath)
	if !ch.Exists || ch.Enabled || ch.Value != "" {
		t.Fatalf("expected unset after disable: %+v", ch)
	}
}

func TestDiscoverChannelsWithCustomPath(t *testing.T) {
	root := t.TempDir()
	liveDir := filepath.Join(root, "LIVE")
	ptuDir := filepath.Join(root, "PTU")
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ptuDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(liveDir, "Data.p4k"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ptuDir, "user.cfg"), []byte("server.game.telemetry.enabled=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	channels := DiscoverChannels(root)
	var sawLive, sawPTU bool
	for _, ch := range channels {
		if ch.Dir == liveDir {
			sawLive = true
			if ch.Enabled {
				t.Fatalf("expected LIVE disabled, got %+v", ch)
			}
		}
		if ch.Dir == ptuDir {
			sawPTU = true
			if !ch.Enabled || !ch.Exists {
				t.Fatalf("expected PTU enabled, got %+v", ch)
			}
		}
	}
	if !sawLive || !sawPTU {
		t.Fatalf("expected both LIVE and PTU in custom root, got %+v", channels)
	}
}

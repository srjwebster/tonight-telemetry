package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	if CompareVersions("0.2.0", "v0.3.0") >= 0 {
		t.Fatal("expected 0.2.0 < v0.3.0")
	}
	if CompareVersions("v0.3.0", "0.3.0") != 0 {
		t.Fatal("expected v0.3.0 == 0.3.0")
	}
	if CompareVersions("1.0.0", "v0.9.9") <= 0 {
		t.Fatal("expected 1.0.0 > v0.9.9")
	}
}

func TestCheckHandles404QuietlyAndAppliesVerifiedUpdate(t *testing.T) {
	// 1. 404 (private repo) produces no error and no update
	notFoundSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	}))
	defer notFoundSrv.Close()

	u404 := New(Options{CurrentVersion: "0.2.0", ReleasesURL: notFoundSrv.URL})
	if err := u404.Check(context.Background()); err != nil {
		t.Fatalf("expected nil error on 404, got %v", err)
	}
	if s := u404.State(); s.AvailableVersion != nil || s.Error != nil {
		t.Fatalf("unexpected state on 404: %+v", s)
	}

	// 2. Valid release with matching SHA256 replaces binary cleanly (and rejects bad checksum)
	newScript := []byte("#!/bin/sh\nexit 0\n")
	sumBytes := sha256.Sum256(newScript)
	validSum := hex.EncodeToString(sumBytes[:])

	var srv *httptest.Server
	serveBadSum := false
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.3.0",
				"html_url": srv.URL + "/releases/v0.3.0",
				"assets": []map[string]string{
					{"name": "tonight-telemetry.exe", "browser_download_url": srv.URL + "/bin"},
					{"name": "SHA256SUMS.txt", "browser_download_url": srv.URL + "/sums"},
				},
			})
		case "/bin":
			_, _ = w.Write(newScript)
		case "/sums":
			h := validSum
			if serveBadSum {
				h = "0000000000000000000000000000000000000000000000000000000000000000"
			}
			_, _ = w.Write([]byte(h + "  tonight-telemetry.exe\n"))
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	exePath := filepath.Join(dir, "tonight-telemetry.exe")
	if err := os.WriteFile(exePath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	restarted := false
	u := New(Options{
		CurrentVersion: "0.2.0",
		ReleasesURL:    srv.URL + "/latest",
		AssetName:      "tonight-telemetry.exe",
		ExePath:        exePath,
		OnRestart:      func() { restarted = true },
	})
	if err := u.Check(context.Background()); err != nil {
		t.Fatalf("check failed: %v", err)
	}
	if u.State().AvailableVersion == nil || *u.State().AvailableVersion != "0.3.0" {
		t.Fatalf("expected available version 0.3.0, got %+v", u.State().AvailableVersion)
	}

	// Bad checksum must refuse to replace binary
	serveBadSum = true
	if err := u.Apply(context.Background()); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	if restarted {
		t.Fatal("must not restart on bad checksum")
	}

	// Valid checksum replaces binary and calls OnRestart
	serveBadSum = false
	if err := u.Apply(context.Background()); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if !restarted {
		t.Fatal("expected OnRestart to be called")
	}
	got, err := os.ReadFile(exePath)
	if err != nil || string(got) != string(newScript) {
		t.Fatalf("expected replaced binary, got %q (err=%v)", got, err)
	}
	if _, err := os.Stat(exePath + ".old"); err != nil {
		t.Fatalf("expected .old backup before next boot cleanup: %v", err)
	}
	CleanupOld(exePath)
	if _, err := os.Stat(exePath + ".old"); !os.IsNotExist(err) {
		t.Fatal("expected CleanupOld to remove .old file")
	}
}

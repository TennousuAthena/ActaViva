//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"actaviva/internal/core"
)

func TestPortableMarkerAndPaths(t *testing.T) {
	root := t.TempDir()
	if hasMarkerFile(root, portableMarker) {
		t.Fatal("marker should not exist yet")
	}
	if err := os.WriteFile(filepath.Join(root, portableMarker), []byte("portable\n"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if !hasMarkerFile(root, portableMarker) {
		t.Fatal("expected portable marker to be detected")
	}
	if err := probeWritableDir(filepath.Join(root, "data")); err != nil {
		t.Fatalf("writable data dir probe failed: %v", err)
	}

	prevHome, prevVP, prevSecrets := core.Home, core.VoiceprintDir, core.Secrets
	prevWV := os.Getenv("WEBVIEW2_USER_DATA_FOLDER")
	t.Setenv("ACTAVIVA_HOME", "")
	t.Setenv("ACTAVIVA_VOICEPRINTS", "")
	t.Cleanup(func() {
		core.Home = prevHome
		core.VoiceprintDir = prevVP
		core.Secrets = prevSecrets
		_ = os.Setenv("WEBVIEW2_USER_DATA_FOLDER", prevWV)
	})

	dataDir := filepath.Join(root, "data")
	configurePortablePaths(dataDir)
	if core.Home != filepath.Join(dataDir, "library") {
		t.Fatalf("core.Home = %q, want %q", core.Home, filepath.Join(dataDir, "library"))
	}
	if core.VoiceprintDir != filepath.Join(dataDir, "library", "voiceprints") {
		t.Fatalf("core.VoiceprintDir = %q", core.VoiceprintDir)
	}
	if core.Secrets == nil {
		t.Fatal("expected DPAPI core.Secrets to be configured in portable mode")
	}
	if got := os.Getenv("WEBVIEW2_USER_DATA_FOLDER"); got != filepath.Join(dataDir, "webview2") {
		t.Fatalf("WEBVIEW2_USER_DATA_FOLDER = %q, want %q", got, filepath.Join(dataDir, "webview2"))
	}
}

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHostWebViewSnapshotCleanup(t *testing.T) {
	t.Run("removes newly created empty dirs", func(t *testing.T) {
		local := t.TempDir()
		var snap hostWebViewSnapshot
		snap.capture(local)

		wv := filepath.Join(local, "ActaViva", "WebView2")
		if err := os.MkdirAll(wv, 0o755); err != nil {
			t.Fatal(err)
		}
		snap.cleanup()
		if pathExists(filepath.Join(local, "ActaViva")) {
			t.Fatalf("expected empty newly created ActaViva dir to be removed")
		}
	})

	t.Run("preserves pre-existing app dir while removing new empty WebView2", func(t *testing.T) {
		local := t.TempDir()
		appDir := filepath.Join(local, "ActaViva")
		if err := os.MkdirAll(appDir, 0o755); err != nil {
			t.Fatal(err)
		}
		var snap hostWebViewSnapshot
		snap.capture(local)

		wv := filepath.Join(appDir, "WebView2")
		if err := os.MkdirAll(wv, 0o755); err != nil {
			t.Fatal(err)
		}
		snap.cleanup()
		if pathExists(wv) {
			t.Fatalf("expected newly created empty WebView2 dir to be removed")
		}
		if !pathExists(appDir) {
			t.Fatalf("must not remove pre-existing ActaViva dir")
		}
	})

	t.Run("never touches pre-existing WebView2 dir", func(t *testing.T) {
		local := t.TempDir()
		wv := filepath.Join(local, "ActaViva", "WebView2")
		if err := os.MkdirAll(wv, 0o755); err != nil {
			t.Fatal(err)
		}
		var snap hostWebViewSnapshot
		snap.capture(local)
		snap.cleanup()
		if !pathExists(wv) {
			t.Fatalf("must not remove pre-existing WebView2 dir")
		}
	})

	t.Run("never removes non-empty WebView2 dir", func(t *testing.T) {
		local := t.TempDir()
		var snap hostWebViewSnapshot
		snap.capture(local)

		wv := filepath.Join(local, "ActaViva", "WebView2")
		if err := os.MkdirAll(wv, 0o755); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(wv, "EBWebView")
		if err := os.WriteFile(marker, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
		snap.cleanup()
		if !pathExists(marker) {
			t.Fatalf("must not remove non-empty WebView2 dir")
		}
	})
}

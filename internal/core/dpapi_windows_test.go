//go:build windows

package core

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPISecretStoreWindows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.dpapi")
	store := NewDPAPISecretStore(path)
	if err := store.Save(map[string]string{"llm": "sk-win-dpapi-test"}); err != nil {
		t.Fatalf("DPAPI Save failed: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read secrets.dpapi: %v", err)
	}
	if bytes.Contains(raw, []byte("sk-win-dpapi-test")) {
		t.Fatal("DPAPI file contains plaintext key")
	}
	reloaded := NewDPAPISecretStore(path)
	got := reloaded.Load()
	if got["llm"] != "sk-win-dpapi-test" || reloaded.SecretsUnavailable() {
		t.Fatalf("DPAPI Load failed: got=%v unavailable=%v", got, reloaded.SecretsUnavailable())
	}

	// Corrupt blob simulates another PC/user: must not fail load or delete file.
	corrupt := []byte("not-a-valid-dpapi-blob")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	other := NewDPAPISecretStore(path)
	if m := other.Load(); len(m) != 0 || !other.SecretsUnavailable() {
		t.Fatalf("expected unavailable on corrupt blob: map=%v unavailable=%v", m, other.SecretsUnavailable())
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, corrupt) {
		t.Fatalf("corrupt blob should stay intact, err=%v", err)
	}
}

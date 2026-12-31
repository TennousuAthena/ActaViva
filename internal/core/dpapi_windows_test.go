//go:build windows

package core

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPISecretStoreWindows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "secrets")
	store := NewDPAPISecretStore(dir)
	if err := store.Save(map[string]string{"llm": "sk-win-dpapi-test", "agent": "av_test"}); err != nil {
		t.Fatalf("DPAPI Save failed: %v", err)
	}
	slotFile := store.slotPath()
	raw, err := os.ReadFile(slotFile)
	if err != nil {
		t.Fatalf("read slot file: %v", err)
	}
	if bytes.Contains(raw, []byte("sk-win-dpapi-test")) {
		t.Fatal("DPAPI file contains plaintext key")
	}
	reloaded := NewDPAPISecretStore(dir)
	got := reloaded.Load()
	if got["llm"] != "sk-win-dpapi-test" || got["agent"] != "av_test" || reloaded.SecretsUnavailable() {
		t.Fatalf("DPAPI Load failed: got=%v unavailable=%v", got, reloaded.SecretsUnavailable())
	}

	// Presence of another machine's slot file with no own slot file triggers SecretsUnavailable,
	// persists this machine's own AgentKey across restarts, and leaves the other file untouched.
	dir2 := filepath.Join(t.TempDir(), "secrets-other")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	otherFile := filepath.Join(dir2, "000011112222333344445555.dpapi")
	otherBytes := []byte("other-machine-encrypted-blob")
	if err := os.WriteFile(otherFile, otherBytes, 0o600); err != nil {
		t.Fatalf("write other slot: %v", err)
	}
	moved := NewDPAPISecretStore(dir2)
	if m := moved.Load(); len(m) != 0 || !moved.SecretsUnavailable() {
		t.Fatalf("expected unavailable when only another machine's slot exists: map=%v unavailable=%v", m, moved.SecretsUnavailable())
	}
	if err := moved.Save(map[string]string{"agent": "av_pc2"}); err != nil {
		t.Fatalf("save pc2 agent key: %v", err)
	}
	restarted := NewDPAPISecretStore(dir2)
	if m := restarted.Load(); m["agent"] != "av_pc2" || !restarted.SecretsUnavailable() {
		t.Fatalf("expected pc2 agent key persisted and still pending API keys: map=%v unavailable=%v", m, restarted.SecretsUnavailable())
	}
	afterOther, err := os.ReadFile(otherFile)
	if err != nil || !bytes.Equal(afterOther, otherBytes) {
		t.Fatalf("other machine's slot file should stay intact, err=%v", err)
	}
}

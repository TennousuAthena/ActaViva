package core

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncryptedSecretStoreRoundTripAndUnreadablePreservation(t *testing.T) {
	dir := t.TempDir()
	prevHome, prevSecrets := Home, Secrets
	Home = dir
	t.Cleanup(func() {
		Home = prevHome
		Secrets = prevSecrets
	})

	const prefix = "ENC:"
	encryptOK := func(in []byte) ([]byte, error) { return append([]byte(prefix), in...), nil }
	decryptOK := func(in []byte) ([]byte, error) {
		if !bytes.HasPrefix(in, []byte(prefix)) {
			return nil, errors.New("wrong machine")
		}
		return bytes.TrimPrefix(in, []byte(prefix)), nil
	}
	decryptFail := func([]byte) ([]byte, error) { return nil, errors.New("wrong user or machine") }

	secretPath := filepath.Join(dir, "secrets.dpapi")
	Secrets = NewEncryptedSecretStore(secretPath, encryptOK, decryptOK)

	// Save settings with API keys: plaintext must never appear in settings.json or .bak.
	if _, err := UpdateSettings(func(s *Settings) {
		s.OwnerName = "嘉慧"
		s.ASR = ASRSettings{Provider: "openai", APIKey: "sk-asr-secret-1234", BaseURL: "https://api.openai.com/v1"}
		s.LLMs = []LLMService{{ID: "main", Provider: "openai", APIKey: "sk-llm-secret-5678", Model: "gpt-4o"}}
		s.Keys["openai"] = "sk-llm-secret-5678"
	}); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	for _, name := range []string{"settings.json", "settings.json.bak"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(raw), "sk-asr-secret") || strings.Contains(string(raw), "sk-llm-secret") {
			t.Fatalf("%s leaked plaintext secret: %s", name, string(raw))
		}
	}
	if SecretsUnavailable() {
		t.Fatal("expected secrets to be available on original machine")
	}

	// Reload on same machine restores all keys.
	Secrets = NewEncryptedSecretStore(secretPath, encryptOK, decryptOK)
	got := LoadSettings()
	if got.ASR.APIKey != "sk-asr-secret-1234" || len(got.LLMs) != 1 || got.LLMs[0].APIKey != "sk-llm-secret-5678" {
		t.Fatalf("keys not restored: asr=%q llms=%+v", got.ASR.APIKey, got.LLMs)
	}
	origBlob, err := os.ReadFile(secretPath)
	if err != nil {
		t.Fatalf("read secretPath: %v", err)
	}

	// Simulate moving the portable folder to another PC where DPAPI decrypt fails.
	Secrets = NewEncryptedSecretStore(secretPath, encryptOK, decryptFail)
	moved := LoadSettings()
	if err := SettingsError(); err != nil {
		t.Fatalf("settings load must succeed when DPAPI cannot decrypt: %v", err)
	}
	if !SecretsUnavailable() {
		t.Fatal("expected SecretsUnavailable() == true on another PC")
	}
	if moved.OwnerName != "嘉慧" {
		t.Fatalf("ordinary settings lost: owner=%q", moved.OwnerName)
	}
	if moved.ASR.APIKey != "" || moved.LLMs[0].APIKey != "" || len(moved.Keys) != 0 {
		t.Fatalf("expected cleared keys when DPAPI fails: asr=%q llms=%+v keys=%+v", moved.ASR.APIKey, moved.LLMs, moved.Keys)
	}

	// Startup MediaToken and ordinary setting updates must NOT delete or overwrite secrets.dpapi.
	if tok := MediaToken(); tok == "" {
		t.Fatal("expected ephemeral MediaToken to work")
	}
	if _, err := UpdateSettings(func(s *Settings) { s.Appearance = "dark" }); err != nil {
		t.Fatalf("ordinary update on another PC failed: %v", err)
	}
	afterOrdinary, err := os.ReadFile(secretPath)
	if err != nil {
		t.Fatalf("secrets.dpapi was removed after ordinary save: %v", err)
	}
	if !bytes.Equal(origBlob, afterOrdinary) {
		t.Fatal("secrets.dpapi was modified during ordinary setting save on another PC")
	}
	if !SecretsUnavailable() {
		t.Fatal("SecretsUnavailable() should remain true until user re-enters a key")
	}

	// Explicitly entering a new API key on the new PC preserves old blob as .prev and saves new secrets.
	if _, err := UpdateSettings(func(s *Settings) {
		s.LLMs[0].APIKey = "sk-new-machine-9999"
	}); err != nil {
		t.Fatalf("save new key on another PC failed: %v", err)
	}
	if SecretsUnavailable() {
		t.Fatal("SecretsUnavailable() should clear after saving a new API key")
	}
	prevBlob, err := os.ReadFile(secretPath + ".prev")
	if err != nil || !bytes.Equal(origBlob, prevBlob) {
		t.Fatalf("expected original unreadable file preserved at .prev, err=%v", err)
	}
}

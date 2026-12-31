package core

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func machineCrypto(tag string) (func([]byte) ([]byte, error), func([]byte) ([]byte, error)) {
	prefix := []byte("ENC:" + tag + ":")
	enc := func(in []byte) ([]byte, error) {
		out := make([]byte, 0, len(prefix)+len(in))
		out = append(out, prefix...)
		out = append(out, in...)
		return out, nil
	}
	dec := func(in []byte) ([]byte, error) {
		if !bytes.HasPrefix(in, prefix) {
			return nil, errors.New("cannot decrypt on " + tag)
		}
		return bytes.TrimPrefix(in, prefix), nil
	}
	return enc, dec
}

func TestEncryptedSecretStoreRoundTripAcrossMachinesABA(t *testing.T) {
	dir := t.TempDir()
	prevHome, prevSecrets := Home, Secrets
	Home = dir
	t.Cleanup(func() {
		Home = prevHome
		Secrets = prevSecrets
	})

	secretsDir := filepath.Join(dir, "secrets")
	encA, decA := machineCrypto("pc-a")
	encB, decB := machineCrypto("pc-b")
	slotA := "aaaa1111bbbb2222cccc3333"
	slotB := "dddd4444eeee5555ffff6666"

	// --- Machine A: save API keys + AgentKey + MediaToken ---
	Secrets = NewEncryptedSecretStore(secretsDir, slotA, encA, decA)
	if _, err := UpdateSettings(func(s *Settings) {
		s.OwnerName = "嘉慧"
		s.ASR = ASRSettings{Provider: "openai", APIKey: "sk-asr-a-1234", BaseURL: "https://api.openai.com/v1"}
		s.LLMs = []LLMService{{ID: "main", Provider: "openai", APIKey: "sk-llm-a-5678", Model: "gpt-4o"}}
		s.Keys["openai"] = "sk-llm-a-5678"
	}); err != nil {
		t.Fatalf("machine A save settings: %v", err)
	}
	agentKeyA := AgentKey()
	mediaTokA := MediaToken()
	if agentKeyA == "" || mediaTokA == "" {
		t.Fatal("expected machine A agent key and media token")
	}
	for _, name := range []string{"settings.json", "settings.json.bak"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, secret := range []string{"sk-asr-a-1234", "sk-llm-a-5678", agentKeyA, mediaTokA} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("%s leaked plaintext secret %q", name, secret)
			}
		}
	}
	origBlobA, err := os.ReadFile(filepath.Join(secretsDir, slotA+".dpapi"))
	if err != nil {
		t.Fatalf("read machine A slot file: %v", err)
	}

	// --- Move portable folder to Machine B ---
	Secrets = NewEncryptedSecretStore(secretsDir, slotB, encB, decB)
	gotB := LoadSettings()
	if err := SettingsError(); err != nil {
		t.Fatalf("machine B settings load failed: %v", err)
	}
	if gotB.OwnerName != "嘉慧" {
		t.Fatalf("machine B lost ordinary setting: owner=%q", gotB.OwnerName)
	}
	if gotB.ASR.APIKey != "" || gotB.LLMs[0].APIKey != "" || len(gotB.Keys) != 0 {
		t.Fatalf("machine B should have empty keys initially: %+v", gotB)
	}
	if !SecretsUnavailable() || !NeedsAPIKey(gotB) {
		t.Fatalf("expected machine B to prompt for API keys: unavailable=%v needs=%v", SecretsUnavailable(), NeedsAPIKey(gotB))
	}

	// Machine B generates its own AgentKey & MediaToken and saves ordinary settings.
	agentKeyB := AgentKey()
	mediaTokB := MediaToken()
	if agentKeyB == "" || agentKeyB == agentKeyA || mediaTokB == "" {
		t.Fatalf("unexpected machine B keys: agent=%q media=%q", agentKeyB, mediaTokB)
	}
	if _, err := UpdateSettings(func(s *Settings) { s.Appearance = "dark" }); err != nil {
		t.Fatalf("machine B ordinary save failed: %v", err)
	}

	// Restart on Machine B: AgentKey & MediaToken MUST persist unchanged, and prompt stays active until key entered.
	Secrets = NewEncryptedSecretStore(secretsDir, slotB, encB, decB)
	if got := AgentKey(); got != agentKeyB {
		t.Fatalf("machine B AgentKey changed after restart: got %q want %q", got, agentKeyB)
	}
	if got := MediaToken(); got != mediaTokB {
		t.Fatalf("machine B MediaToken changed after restart: got %q want %q", got, mediaTokB)
	}
	if !SecretsUnavailable() {
		t.Fatal("machine B should still report SecretsUnavailable before entering an API key")
	}

	// Enter an API key on Machine B -> prompt clears and persists cleared across restart.
	if _, err := UpdateSettings(func(s *Settings) {
		s.LLMs[0].APIKey = "sk-llm-b-9999"
	}); err != nil {
		t.Fatalf("machine B save new API key failed: %v", err)
	}
	if SecretsUnavailable() {
		t.Fatal("machine B should clear SecretsUnavailable after entering a new API key")
	}
	Secrets = NewEncryptedSecretStore(secretsDir, slotB, encB, decB)
	restartedB := LoadSettings()
	if restartedB.LLMs[0].APIKey != "sk-llm-b-9999" || SecretsUnavailable() {
		t.Fatalf("machine B key or flag not persisted: key=%q unavailable=%v", restartedB.LLMs[0].APIKey, SecretsUnavailable())
	}

	// Machine A's encrypted file must still be byte-for-byte untouched!
	afterBlobA, err := os.ReadFile(filepath.Join(secretsDir, slotA+".dpapi"))
	if err != nil || !bytes.Equal(origBlobA, afterBlobA) {
		t.Fatalf("machine A slot file was altered while running on machine B, err=%v", err)
	}

	// --- Move portable folder BACK to Machine A (A -> B -> A) ---
	Secrets = NewEncryptedSecretStore(secretsDir, slotA, encA, decA)
	backA := LoadSettings()
	if backA.Appearance != "dark" {
		t.Fatalf("ordinary setting saved on B did not carry back to A: %q", backA.Appearance)
	}
	if backA.ASR.APIKey != "sk-asr-a-1234" || backA.LLMs[0].APIKey != "sk-llm-a-5678" || backA.AgentKey != agentKeyA {
		t.Fatalf("machine A original keys lost after A->B->A: asr=%q llm=%q agent=%q", backA.ASR.APIKey, backA.LLMs[0].APIKey, backA.AgentKey)
	}
	if SecretsUnavailable() {
		t.Fatal("machine A should have SecretsUnavailable() == false after A->B->A")
	}
}

func TestNeedsAPIKeyOnlyForRemoteServices(t *testing.T) {
	localOnly := Settings{
		ASR:  ASRSettings{Provider: "builtin", Model: TinyModel},
		LLMs: []LLMService{{ID: "l1", Provider: "ollama", BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen3"}},
	}
	if NeedsAPIKey(localOnly) {
		t.Fatal("local-only settings should not report NeedsAPIKey")
	}
	withRemote := Settings{
		ASR:  ASRSettings{Provider: "builtin", Model: TinyModel},
		LLMs: []LLMService{{ID: "r1", Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o"}},
	}
	if !NeedsAPIKey(withRemote) {
		t.Fatal("remote LLM without API key should report NeedsAPIKey")
	}
	withRemote.LLMs[0].APIKey = "sk-filled"
	if NeedsAPIKey(withRemote) {
		t.Fatal("remote LLM with API key should not report NeedsAPIKey")
	}
}

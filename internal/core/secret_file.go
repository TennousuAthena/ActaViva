package core

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type secretEnvelope struct {
	Values      map[string]string `json:"values"`
	PendingKeys bool              `json:"pending_keys,omitempty"`
}

// EncryptedSecretStore persists secrets in one encrypted file per (machine, user)
// slot inside dir (<dir>/<slot>.dpapi). Different machines never overwrite each
// other's files when a portable folder moves between PCs.
type EncryptedSecretStore struct {
	mu          sync.Mutex
	dir         string
	slot        string
	encrypt     func([]byte) ([]byte, error)
	decrypt     func([]byte) ([]byte, error)
	loaded      bool
	corrupt     bool
	pendingKeys bool
	cache       map[string]string
}

func NewEncryptedSecretStore(dir, slot string, encrypt, decrypt func([]byte) ([]byte, error)) *EncryptedSecretStore {
	return &EncryptedSecretStore{
		dir:     dir,
		slot:    slot,
		encrypt: encrypt,
		decrypt: decrypt,
		cache:   map[string]string{},
	}
}

func (s *EncryptedSecretStore) slotPath() string {
	return filepath.Join(s.dir, s.slot+".dpapi")
}

func (s *EncryptedSecretStore) Load() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.loadLocked()
	}
	return maps.Clone(s.cache)
}

func (s *EncryptedSecretStore) SecretsUnavailable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.loadLocked()
	}
	return s.corrupt || s.pendingKeys
}

func hasOtherSlotFiles(dir, ownSlot string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	ownName := ownSlot + ".dpapi"
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".dpapi") && name != ownName {
			return true
		}
	}
	return false
}

func (s *EncryptedSecretStore) loadLocked() {
	s.loaded = true
	raw, err := os.ReadFile(s.slotPath())
	if err != nil {
		if os.IsNotExist(err) {
			s.corrupt = false
			s.pendingKeys = hasOtherSlotFiles(s.dir, s.slot)
			s.cache = map[string]string{}
			return
		}
		// Unreadable own file: do not fail settings load or delete it.
		s.corrupt = true
		s.pendingKeys = true
		s.cache = map[string]string{}
		return
	}
	if len(raw) == 0 {
		s.corrupt = true
		s.pendingKeys = true
		s.cache = map[string]string{}
		return
	}
	plain, err := s.decrypt(raw)
	if err != nil {
		s.corrupt = true
		s.pendingKeys = true
		s.cache = map[string]string{}
		return
	}
	var env secretEnvelope
	if err := json.Unmarshal(plain, &env); err == nil && env.Values != nil {
		s.corrupt = false
		s.pendingKeys = env.PendingKeys
		s.cache = env.Values
		return
	}
	var legacy map[string]string
	if err := json.Unmarshal(plain, &legacy); err != nil {
		s.corrupt = true
		s.pendingKeys = true
		s.cache = map[string]string{}
		return
	}
	if legacy == nil {
		legacy = map[string]string{}
	}
	s.corrupt = false
	s.pendingKeys = false
	s.cache = legacy
}

func hasUserAPIKey(values map[string]string) bool {
	for k, v := range values {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if k == "llm" || k == "asr" || strings.HasPrefix(k, "llms/") || strings.HasPrefix(k, "keys/") {
			return true
		}
	}
	return false
}

func (s *EncryptedSecretStore) Save(values map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.loadLocked()
	}
	next := map[string]string{}
	for k, v := range values {
		if v != "" {
			next[k] = v
		}
	}
	// If this machine's own slot file is corrupted/unreadable, never overwrite or
	// delete it automatically on ordinary saves; only replace once the user enters
	// a new API key (preserving the unreadable copy as .prev).
	if s.corrupt && !hasUserAPIKey(next) {
		s.cache = next
		return nil
	}
	if s.corrupt {
		prev := s.slotPath() + ".prev"
		if _, err := os.Lstat(prev); os.IsNotExist(err) {
			_ = os.Rename(s.slotPath(), prev)
		}
	}
	// Keep pendingKeys true while this machine has only saved automatic tokens
	// (MediaToken/AgentKey) after moving from another PC, so AgentKey persists
	// across restarts while still reminding the user to enter API keys if needed.
	nextPending := s.pendingKeys && !hasUserAPIKey(next)
	plain, err := json.Marshal(secretEnvelope{Values: next, PendingKeys: nextPending})
	if err != nil {
		return err
	}
	enc, err := s.encrypt(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	if err := writeAtomicFile(s.slotPath(), enc); err != nil {
		return err
	}
	s.corrupt = false
	s.pendingKeys = nextPending
	s.cache = next
	return nil
}

func writeAtomicFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".secrets-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// NeedsAPIKey reports whether any configured non-local ASR or LLM service is
// missing an API key, so the UI only prompts to re-enter portable keys when needed.
func NeedsAPIKey(s Settings) bool {
	if s.ASR.Provider != "" && !ASRLocal(s.ASR) && strings.TrimSpace(s.ASR.APIKey) == "" {
		return true
	}
	for _, v := range s.LLMs {
		if v.Provider == "" || v.Provider == "claude-code" {
			continue
		}
		if ReachOf(ProviderOf(v.Provider), v.BaseURL, v.Model).Where != "here" && strings.TrimSpace(v.APIKey) == "" {
			return true
		}
	}
	return false
}

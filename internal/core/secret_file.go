package core

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// EncryptedSecretStore persists secrets in an encrypted file beside settings.json.
// When an existing file cannot be decrypted (for example, a Windows portable
// folder moved to another PC or user account), Load leaves the original file
// untouched on disk, marks SecretsUnavailable, and returns empty user keys so
// ordinary settings keep working.
type EncryptedSecretStore struct {
	mu          sync.Mutex
	path        string
	encrypt     func([]byte) ([]byte, error)
	decrypt     func([]byte) ([]byte, error)
	loaded      bool
	unavailable bool
	cache       map[string]string
}

func NewEncryptedSecretStore(path string, encrypt, decrypt func([]byte) ([]byte, error)) *EncryptedSecretStore {
	return &EncryptedSecretStore{
		path:    path,
		encrypt: encrypt,
		decrypt: decrypt,
		cache:   map[string]string{},
	}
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
	return s.unavailable
}

func (s *EncryptedSecretStore) loadLocked() {
	s.loaded = true
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.unavailable = false
			s.cache = map[string]string{}
			return
		}
		// Unreadable existing file: do not fail settings load or delete it.
		s.unavailable = true
		s.cache = map[string]string{}
		return
	}
	if len(raw) == 0 {
		s.unavailable = true
		s.cache = map[string]string{}
		return
	}
	plain, err := s.decrypt(raw)
	if err != nil {
		s.unavailable = true
		s.cache = map[string]string{}
		return
	}
	var values map[string]string
	if err := json.Unmarshal(plain, &values); err != nil {
		s.unavailable = true
		s.cache = map[string]string{}
		return
	}
	if values == nil {
		values = map[string]string{}
	}
	s.unavailable = false
	s.cache = values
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
	// While an existing encrypted file from another PC cannot be decrypted,
	// ordinary setting saves or startup MediaToken/AgentKey generation must
	// never overwrite or delete the original encrypted file.
	if s.unavailable && !hasUserAPIKey(next) {
		s.cache = next
		return nil
	}
	if s.unavailable {
		// Preserve the unreadable file from the previous PC before writing new keys.
		prev := s.path + ".prev"
		if _, err := os.Lstat(prev); os.IsNotExist(err) {
			_ = os.Rename(s.path, prev)
		}
	}
	plain, err := json.Marshal(next)
	if err != nil {
		return err
	}
	enc, err := s.encrypt(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	if err := writeAtomicFile(s.path, enc); err != nil {
		return err
	}
	s.unavailable = false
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

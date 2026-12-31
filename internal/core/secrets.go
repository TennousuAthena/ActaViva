package core

// SecretStore keeps keys in the system's own safe place (a phone's keychain)
// instead of settings.json. Load answers from memory: settings are read often.
type SecretStore interface {
	Load() map[string]string
	Save(map[string]string) error
}

// Secrets is nil on desktops, whose settings.json only the user can read.
var Secrets SecretStore

// SecretStatus is optionally implemented by a SecretStore whose saved
// encrypted store could not be unlocked on this device (e.g. Windows portable
// DPAPI moved to another PC).
type SecretStatus interface {
	SecretsUnavailable() bool
}

// SecretsUnavailable reports whether an existing encrypted secret file could
// not be decrypted on this device and API keys must be re-entered.
func SecretsUnavailable() bool {
	if s, ok := Secrets.(SecretStatus); ok {
		return s.SecretsUnavailable()
	}
	return false
}

// secretFields visits every secret of the settings by a stable name.
func (s *Settings) secretFields(visit func(name string, value *string)) {
	visit("llm", &s.LLM.APIKey)
	visit("asr", &s.ASR.APIKey)
	visit("agent", &s.AgentKey)
	visit("media", &s.MediaToken)
	for i := range s.LLMs {
		visit("llms/"+s.LLMs[i].ID, &s.LLMs[i].APIKey)
	}
}

func (s *Settings) restoreSecrets() {
	if Secrets == nil {
		return
	}
	kept := Secrets.Load()
	s.secretFields(func(name string, value *string) {
		if *value == "" {
			*value = kept[name]
		}
	})
	for name, value := range kept {
		if id, ok := cutKey(name); ok && s.Keys[id] == "" {
			if s.Keys == nil {
				s.Keys = map[string]string{}
			}
			s.Keys[id] = value
		}
	}
}

// withoutSecrets is a copy to write to disk, and the secrets taken out of it.
func (s Settings) withoutSecrets() (Settings, map[string]string) {
	out := map[string]string{}
	s.LLMs = append([]LLMService(nil), s.LLMs...)
	s.secretFields(func(name string, value *string) {
		if *value != "" {
			out[name] = *value
			*value = ""
		}
	})
	for id, value := range s.Keys {
		out["keys/"+id] = value
	}
	s.Keys = nil
	return s, out
}

func cutKey(name string) (string, bool) {
	const prefix = "keys/"
	if len(name) <= len(prefix) || name[:len(prefix)] != prefix {
		return "", false
	}
	return name[len(prefix):], true
}

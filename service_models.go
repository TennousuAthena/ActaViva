package main

// The model settings: which service writes notes and answers, which one
// transcribes, the services found on this Mac, and their models. Keys never
// come back to the page; a saved one is named by its last four characters.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

// LLMInput is a change to the AI settings; an empty key keeps the saved one.
type LLMInput struct {
	Provider        string `json:"provider"`
	BaseURL         string `json:"base_url"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
	APIKey          string `json:"api_key"`
	ClearKey        bool   `json:"clear_key"`
}

// ASRInput is a change to the transcription settings; an empty key keeps the saved one.
type ASRInput struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
	ClearKey bool   `json:"clear_key"`
}

// keyFor is the key to use for a service: one typed in now, else the saved one.
func keyFor(s *core.Settings, provider, typed string, clear bool) string {
	typed = strings.TrimSpace(typed)
	switch {
	case clear:
		delete(s.Keys, provider)
		return ""
	case typed != "" && !strings.HasPrefix(typed, "•"):
		s.Keys[provider] = typed
		return typed
	}
	return s.Keys[provider]
}

// remember keeps a key saved before keys were kept by service.
func remember(s *core.Settings) {
	if p := core.LLMProvider(s.LLM); s.LLM.APIKey != "" && s.Keys[p] == "" {
		s.Keys[p] = s.LLM.APIKey
	}
	if s.ASR.APIKey != "" && s.Keys[s.ASR.Provider] == "" {
		s.Keys[s.ASR.Provider] = s.ASR.APIKey
	}
}

func applyLLM(s *core.Settings, in LLMInput) {
	remember(s)
	p := core.ProviderOf(in.Provider)
	l := &s.LLM
	l.Provider, l.Backend = p.ID, p.API
	l.BaseURL = strings.TrimSpace(in.BaseURL)
	if l.BaseURL == "" {
		l.BaseURL = p.BaseURL
	}
	l.Model = strings.TrimSpace(in.Model)
	l.ReasoningEffort = in.ReasoningEffort
	if p.API == "claude-cli" {
		l.ClaudeModel = l.Model
		if l.ClaudeModel == "" {
			l.ClaudeModel = "sonnet"
		}
	}
	l.APIKey = keyFor(s, p.ID, in.APIKey, in.ClearKey)
	l.UseOMLXKey = p.ID == "omlx" && l.APIKey == ""
}

func applyASR(s *core.Settings, in ASRInput) {
	remember(s)
	p := core.ProviderOf(in.Provider)
	if !p.ASR {
		p = core.ProviderOf("omlx")
	}
	a := &s.ASR
	a.Provider = p.ID
	a.BaseURL = strings.TrimSpace(in.BaseURL)
	if a.BaseURL == "" {
		a.BaseURL = p.BaseURL
	}
	a.Model = strings.TrimSpace(in.Model)
	a.APIKey = keyFor(s, p.ID, in.APIKey, in.ClearKey)
}

// SaveLLM saves which service writes notes and answers.
func (Library) SaveLLM(in LLMInput) (PublicSettings, error) {
	if _, err := core.UpdateSettings(func(s *core.Settings) { applyLLM(s, in) }); err != nil {
		return PublicSettings{}, err
	}
	return publicSettings(), nil
}

// SaveASR saves which service transcribes.
func (Library) SaveASR(in ASRInput) (PublicSettings, error) {
	if _, err := core.UpdateSettings(func(s *core.Settings) { applyASR(s, in) }); err != nil {
		return PublicSettings{}, err
	}
	return publicSettings(), nil
}

// TestResult says whether a service answered.
type TestResult struct {
	OK      bool    `json:"ok"`
	Seconds float64 `json:"seconds"`
	Reply   string  `json:"reply"`
	Error   string  `json:"error"`
}

func tenths(s float64) float64 { return float64(int(s*10+0.5)) / 10 }

// TestLLM tries the AI settings in the form without saving them.
func (Library) TestLLM(ctx context.Context, in LLMInput) TestResult {
	s := core.LoadSettings()
	applyLLM(&s, in)
	secs, reply, err := core.TestLLM(ctx, s.LLM)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	return TestResult{OK: true, Seconds: tenths(secs), Reply: reply}
}

// TestASR transcribes a short spoken clip with the transcription settings in the form.
func (Library) TestASR(ctx context.Context, in ASRInput) TestResult {
	s := core.LoadSettings()
	applyASR(&s, in)
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	secs, text, err := core.TestASR(cctx, s.ASR)
	if err != nil {
		return TestResult{Error: firstLine(err.Error())}
	}
	if text == "" {
		return TestResult{Error: "没听出字"}
	}
	return TestResult{OK: true, Seconds: tenths(secs), Reply: text}
}

func firstLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.Contains(l, "error") || strings.Contains(l, "HTTP") {
			return cut(l, 160)
		}
	}
	return cut(lines[len(lines)-1], 160)
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Providers are the services the settings offer.
func (Library) Providers() []core.Provider { return core.Providers() }

// DetectServices finds the model services running on this Mac.
func (Library) DetectServices(ctx context.Context) []core.Found {
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	return core.DetectLocal(cctx)
}

// ModelsResult is a service's models, or why it gave none.
type ModelsResult struct {
	core.ModelList
	Error string `json:"error"`
}

// ListModels asks a service for its models; without a key typed in, the saved one is used.
func (Library) ListModels(ctx context.Context, provider, baseURL, key string) ModelsResult {
	s := core.LoadSettings()
	remember(&s)
	key = strings.TrimSpace(key)
	if key == "" || strings.HasPrefix(key, "•") {
		key = s.Keys[provider]
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := core.ListModels(cctx, core.ProviderOf(provider), strings.TrimSpace(baseURL), key)
	out := ModelsResult{ModelList: list}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// GuessKey names the services a pasted key may belong to.
func (Library) GuessKey(key string) []string { return core.GuessKey(key) }

// GuessURL names the service an address belongs to, "" for none.
func (Library) GuessURL(address string) string { return core.GuessURL(address) }

// OpenKeyPage opens, in the browser, the page where a service hands out keys.
func (Library) OpenKeyPage(provider string) error {
	p := core.ProviderOf(provider)
	if p.KeyURL == "" {
		return errors.New("这家没有拿 API Key 的页面")
	}
	return mygo.Shell.OpenExternal(p.KeyURL)
}

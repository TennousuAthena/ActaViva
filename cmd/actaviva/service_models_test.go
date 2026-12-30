package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"actaviva/internal/core"
)

func isolatedHome(t *testing.T) {
	t.Helper()
	home, vp := core.Home, core.VoiceprintDir
	core.Home, core.VoiceprintDir = t.TempDir(), t.TempDir()
	t.Cleanup(func() { core.Home, core.VoiceprintDir = home, vp })
}

func TestASRPrivacyPreview(t *testing.T) {
	for _, address := range []string{"localhost:8000/v1", "http://127.0.0.1:8000", "https://service.example/v1", "http://[::1]:3425/v1", "http://user@example.org"} {
		in := ASRInput{Provider: "custom", BaseURL: address, Model: "speech"}
		var s core.Settings
		applyASR(&s, in)
		got := (Library{}).ASRNotice(in.Provider, in.BaseURL, in.Model).Reach
		if got != core.ReachOf(core.ProviderOf(s.ASR.Provider), s.ASR.BaseURL, s.ASR.Model) {
			t.Fatalf("privacy preview for %q differs from saved ASR", address)
		}
	}
}

func TestModelNoticeRequiredAtSave(t *testing.T) {
	isolatedHome(t)
	l := Library{}
	in := LLMInput{ID: "existing", Provider: "custom", BaseURL: "https://service.example/v1", Model: "chat"}
	old := destinationOf(in)
	old.APIKey = "keep-private"
	if _, err := core.UpdateSettings(func(s *core.Settings) { s.PutService(old) }); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SaveLLM(in); err == nil {
		t.Fatal("saved without acknowledgement")
	}
	in.Consent = l.LLMNotice(in.Provider, in.API, in.BaseURL, in.Model).Scope
	for _, other := range []LLMInput{
		{Provider: in.Provider, BaseURL: in.BaseURL + "/other", Model: in.Model, Consent: in.Consent},
		{Provider: in.Provider, BaseURL: in.BaseURL, Model: in.Model, API: "anthropic", Consent: in.Consent},
		{Provider: in.Provider, BaseURL: in.BaseURL, Model: "different", Consent: in.Consent},
	} {
		if _, err := l.SaveLLM(other); err == nil {
			t.Fatal("saved a stale form")
		}
	}
	if got := core.LoadSettings(); len(got.LLMs) != 1 || got.LiveSummary().Selection != "" {
		t.Fatal("invalid save changed settings")
	}
	s := core.LoadSettings()
	if v := serviceOf(&s, in); v.Notice().Scope != in.Consent || v.APIKey != old.APIKey {
		t.Fatal("confirmed destination or saved key lost")
	}
}

func TestSavedASRNotice(t *testing.T) {
	isolatedHome(t)
	l := Library{}
	in := ASRInput{Provider: "ling", BaseURL: core.ProviderOf("ling").BaseURL, Model: "Ming-3.0-asr-tiny", APIKey: "synthetic-token"}
	if _, err := l.SaveASR(in); err == nil {
		t.Fatal("saved an unconfirmed service")
	}
	in.Consent = l.ASRNotice(in.Provider, in.BaseURL, in.Model).Scope
	// Successful SaveASR also reads the application's login item on the UI
	// thread. Exercise its write and reload without starting a desktop loop.
	if _, err := core.UpdateSettings(func(s *core.Settings) { applyASR(s, in) }); err != nil {
		t.Fatal(err)
	}
	in.APIKey = ""
	got := core.LoadSettings().ASR
	if n := got.Notice(); n.Accepted(got.Consent) == "" || got.Consent != in.Consent || n.Reach.Where != "cloud" || got.APIKey == "" {
		t.Fatal("reopening lost the approved destination")
	}
	in.BaseURL += "/other"
	if _, err := l.SaveASR(in); err == nil || core.LoadSettings().ASR.BaseURL == in.BaseURL {
		t.Fatal("another endpoint reused the old approval")
	}
}

func TestASRAddressChange(t *testing.T) {
	isolatedHome(t)
	t.Setenv("PATH", t.TempDir()) // exercise the portable speech sample even on a Mac
	t.Setenv("OMLX_API_KEY", "device-only")
	endpoint := func(wantKey string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != wantKey {
				t.Errorf("unexpected authorization at %s %s", r.Host, r.URL.Path)
			}
			switch r.URL.Path {
			case "/v1/models":
				fmt.Fprint(w, `{"data":[{"id":"whisper-1"}]}`)
			case "/health":
				fmt.Fprint(w, `{"status":"healthy"}`)
			case "/v1/audio/transcriptions":
				f, h, err := r.FormFile("file")
				if err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				f.Close()
				if h.Size < 64000 {
					t.Error("expected a spoken clip")
				}
				fmt.Fprint(w, `{"text":"Speech test."}`)
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
				w.WriteHeader(404)
			}
		}))
		t.Cleanup(s.Close)
		return s.URL + "/v1"
	}
	a, b := endpoint("Bearer stored"), endpoint("")
	s := core.LoadSettings()
	s.Keys["custom"] = "stored"
	s.ASR = core.ASRSettings{Provider: "custom", BaseURL: a, APIKey: "stored"}
	if err := core.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	lib := Library{}
	for _, in := range []ASRInput{{Provider: "custom", BaseURL: a + "/"}, {Provider: "custom", BaseURL: b, APIKey: "••••ored"}, {Provider: "omlx", BaseURL: b}} {
		if r := lib.ListModels(t.Context(), in.Provider, in.BaseURL, in.APIKey); r.Error != "" {
			t.Fatal(r.Error)
		}
		if r := lib.TestASR(t.Context(), in); !r.OK || r.Reply != "Speech test." {
			t.Fatal(r)
		}
	}
	if got := core.LoadSettings().ASR; got.BaseURL != a || got.APIKey != "stored" {
		t.Error("test changed the saved service")
	}
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: b})
	if s.ASR.APIKey != "" || s.Keys["custom"] != "" {
		t.Error("key followed new address")
	}
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: b, APIKey: "replacement"})
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: b})
	if s.ASR.APIKey != "replacement" {
		t.Error("same address forgot key")
	}
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: b, ClearKey: true})
	if s.ASR.APIKey != "" {
		t.Error("clear key failed")
	}
}

func TestExportFolderSettings(t *testing.T) {
	isolatedHome(t)
	old := t.TempDir()
	if _, err := core.UpdateSettings(func(s *core.Settings) { s.Export.Folder = old }); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(bad, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	lib := Library{}
	if _, err := lib.SaveSettings(SettingsInput{ExportFolder: bad}); err == nil || core.LoadSettings().Export.Folder != old {
		t.Fatal("an invalid directory replaced the export folder")
	}
}

func TestASRPresetKeys(t *testing.T) {
	p := core.ProviderOf("openai")
	s := core.Settings{Keys: map[string]string{"openai": "official"}}
	applyASR(&s, ASRInput{Provider: p.ID})
	if s.ASR.APIKey != "official" {
		t.Error("preset lost its key")
	}
	for _, to := range []string{strings.Replace(p.BaseURL, "https:", "http:", 1), p.BaseURL + "/other", "https://new.example/v1"} {
		if s.ASRKey(p, to) != "" {
			t.Errorf("key exposed to %s", to)
		}
	}
	applyASR(&s, ASRInput{Provider: p.ID, BaseURL: "https://other.example/v1", APIKey: "separate"})
	if s.Keys[p.ID] != "official" || s.ASR.APIKey != "separate" {
		t.Error("preset and override share keys")
	}
	applyASR(&s, ASRInput{Provider: p.ID})
	if s.ASR.APIKey != "" {
		t.Error("old key followed changed URL")
	}
}

func TestRecognitionLanguageAPI(t *testing.T) {
	isolatedHome(t)
	lib := Library{}
	langs := lib.RecognitionLanguages()
	if len(langs) != 31 || langs[0].ID != "auto" || langs[1].ID != "Chinese" || langs[5].ID != "Korean" {
		t.Fatalf("unexpected recognition languages: len=%d head=%+v", len(langs), langs[:min(6, len(langs))])
	}
	if got := core.LoadSettings().Language; got != "auto" {
		t.Fatalf("default language = %q, want auto", got)
	}
	if _, err := core.UpdateSettings(func(s *core.Settings) {
		s.Language = "Thai"
		s.ASR = core.ASRSettings{Provider: "zhipu"}
	}); err != nil {
		t.Fatal(err)
	}
	sup := core.ASRLanguageSupport(core.LoadSettings().ASR, core.LoadSettings().Language)
	if !sup.AutoOnly || sup.Supported || sup.Note == "" {
		t.Fatalf("expected auto-only warning for zhipu+Thai, got %+v", sup)
	}
	for _, draft := range []struct {
		provider, model string
		warn            bool
	}{
		{"openai", " gpt-transcribe ", false},
		{"openai", "gpt-4o-transcribe", true},
		{"openai", "gpt-transcribe-2027-01", false},
		{"siliconflow", "new-asr", true},
		{"elevenlabs", "scribe_v9", false},
		{"qwen", "qwen3-asr-flash", false},
	} {
		if note := lib.ASRLanguageNote(draft.provider, draft.model, "Cantonese"); (note != "") != draft.warn {
			t.Fatalf("wrong language warning for %+v: %q", draft, note)
		}
	}
	if s := core.LoadSettings(); s.ASR.Provider != "zhipu" || s.Language != "Thai" {
		t.Fatal("preview changed saved settings")
	}
	if got := lib.SystemASRStatus(t.Context(), "auto", false); core.SystemASR == nil && got != "unavailable" {
		t.Fatalf("nil SystemASR status = %q, want unavailable", got)
	}
}

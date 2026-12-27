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

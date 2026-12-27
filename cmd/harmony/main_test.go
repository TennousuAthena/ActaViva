//go:build harmony

package main

import (
	"actaviva/internal/core"
	"actaviva/internal/i18n"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testLibrary(t *testing.T) {
	t.Helper()
	home, voice, loc, lang := core.Home, core.VoiceprintDir, time.Local, i18n.Lang()
	for _, name := range []string{"GODEBUG", "SSL_CERT_DIR", "ACTAVIVA_NO_FFMPEG"} {
		t.Setenv(name, os.Getenv(name))
	}
	t.Cleanup(func() { core.Close(); core.Home, core.VoiceprintDir, time.Local = home, voice, loc; i18n.Set(lang) })
	if err := openLibrary(request{Home: t.TempDir(), Locale: "en", UTCOffset: 480}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(core.NowISO(), "+08:00") {
		t.Fatal("wrong local time")
	}
}

func TestEndpointIsolation(t *testing.T) {
	testLibrary(t)
	const base = "https://first.invalid/v1"
	in := request{ASR: service{URL: base, Model: "speech", Key: "speech-value"}, LLM: service{URL: base, Model: "text", Key: "text-value"}}
	out, err := saveConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	buf, _ := json.Marshal(out)
	if strings.Contains(string(buf), "-value") {
		t.Fatal("settings revealed a secret")
	}
	in.ASR.Key = ""
	in.LLM.Key = ""
	in.ASR.Model = "second"
	if _, err = saveConfig(in); err != nil {
		t.Fatal(err)
	}
	s := core.LoadSettings()
	if s.ASR.APIKey != "speech-value" || s.LLM.APIKey != "text-value" {
		t.Fatal("did not preserve keys for same address")
	}
	in.ASR.URL = "https://second.invalid/v1"
	in.LLM.URL = base + "/other"
	if _, err = saveConfig(in); err != nil {
		t.Fatal(err)
	}
	s = core.LoadSettings()
	if s.ASR.APIKey != "" || s.LLM.APIKey != "" {
		t.Fatal("key followed an address change")
	}
	for _, invalid := range []string{"https://user@first.invalid", base + "?access=1", "file:///etc/hosts"} {
		in.ASR.URL = invalid
		if _, err = saveConfig(in); err == nil {
			t.Fatal("accepted an invalid address")
		}
	}
	if _, err = saveConfig(request{}); err != nil {
		t.Fatal(err)
	}
	if core.RouteFor(core.UseNotes).Ready() || core.LoadSettings().ASR.BaseURL != "" {
		t.Fatal("clearing settings left a service")
	}
}
func TestSystemFallbackSetting(t *testing.T) {
	testLibrary(t)
	if config()["disableSystem"] != false {
		t.Fatal("a new library should allow offline fallback")
	}
	in := request{ASR: service{URL: "https://service.invalid/v1", Model: "speech"}}
	for _, off := range []bool{true, false} {
		in.DisableSystem = off
		if _, err := saveConfig(in); err != nil {
			t.Fatal(err)
		}
		if config()["disableSystem"] != off || core.LoadSettings().ASR.BaseURL != in.ASR.URL {
			t.Fatal("fallback switch changed the selected endpoint or was not saved")
		}
	}
}

func TestOfflineTranscript(t *testing.T) {
	testLibrary(t)
	path := filepath.Join(core.Home, "incoming.json")
	for _, raw := range []string{`{`, `{"segments":[]}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := importFile(request{Value: "Meeting.json"}); err == nil {
			t.Fatal("invalid transcript accepted")
		}
	}
	if err := os.WriteFile(path, []byte(`{"source_file":"../../not-granted.wav","segments":[{"start":0,"end":2,"text":"Start now"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	id, err := importFile(request{Value: "Meeting.json"})
	if err != nil {
		t.Fatal(err)
	}
	rec := core.GetRec(id)
	if rec.AudioFile != "" || !strings.HasPrefix(rec.SourcePath, core.RecDir(id)+"/") || rec.Status != "ready" {
		t.Fatal("followed external path")
	}
	if _, err = run("edit", request{ID: id, Was: "Start now", Value: "Meet later"}); err != nil {
		t.Fatal(err)
	}
	if len(core.Search("later", nil, 1).Recordings) != 1 {
		t.Fatal("text not indexed")
	}
	if _, err = run("undo", request{ID: id}); err != nil {
		t.Fatal(err)
	}
	if _, err = run("lines", request{ID: id, Lines: []core.Line{{Text: "Replace"}}}); err == nil {
		t.Fatal("replaced a transcript without an edit")
	}
	if !strings.Contains(core.Markdown(id, true), "Start now") {
		t.Fatal("incorrect export")
	}
}

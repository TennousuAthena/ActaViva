//go:build harmony || mobile

package mobile

import (
	"actaviva/internal/core"
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func run(method string, r request) (any, error) { return Run(context.Background(), method, r) }

func testLibrary(t *testing.T) {
	t.Helper()
	home, voice, loc, lang := core.Home, core.VoiceprintDir, time.Local, i18n.Lang()
	for _, name := range []string{"TMPDIR", "GODEBUG", "SSL_CERT_DIR", "ACTAVIVA_NO_FFMPEG"} {
		t.Setenv(name, os.Getenv(name))
	}
	t.Cleanup(func() { core.Close(); core.Home, core.VoiceprintDir, time.Local = home, voice, loc; i18n.Set(lang) })
	if err := OpenOnce(request{Home: t.TempDir(), Locale: "en", UTCOffset: 480}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(core.NowISO(), "+08:00") {
		t.Fatal("wrong local time")
	}
}

func TestUpdateChecks(t *testing.T) {
	testLibrary(t)
	get := func() core.F {
		v, err := run("updateChecks", request{})
		if err != nil {
			t.Fatal(err)
		}
		return v.(core.F)
	}
	if v := get(); v["ask"] != true || v["enabled"] != false {
		t.Fatalf("fresh: %v", v)
	}
	for _, enabled := range []bool{false, true, false} {
		if _, err := run("setUpdateChecks", request{Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		if v := get(); v["ask"] != false || v["enabled"] != enabled {
			t.Fatalf("saved: %v", v)
		}
	}
	if v, err := run("autoCheckUpdate", request{Enabled: true}); err != nil || v != (core.UpdateResult{}) {
		t.Fatalf("disabled automatic check: %v, %v", v, err)
	}
}

func TestAboutProject(t *testing.T) {
	result, err := run("project", request{Value: "https://example.com"})
	if err != nil || result != core.Project() {
		t.Fatalf("unexpected project information: %+v, %v", result, err)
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

func TestQuestionScope(t *testing.T) {
	testLibrary(t)
	if _, err := run("askLibrary", request{Value: "When?"}); err == nil {
		t.Fatal("asked without a model")
	}
	if err := os.WriteFile(filepath.Join(core.Home, "incoming.json"), []byte(`{"segments":[{"start":2,"end":4,"text":"We meet at nine."}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := importFile(request{Value: "Schedule.json"})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) < 2 {
			t.Errorf("invalid chat request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		system := req.Messages[0].Content
		answer := "At nine [R1 L1]"
		if strings.Contains(system, "Library catalog") {
			answer = `{"recordings":[{"id":"R1","why":"Schedule"}],"keywords":["meet"]}`
		} else if !strings.Contains(req.Messages[len(req.Messages)-1].Content, "The meeting") || !strings.Contains(system, "We meet at nine.") {
			t.Error("missing conversation or evidence")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(core.F{"choices": []core.F{{"message": core.F{"role": "assistant", "content": answer}, "finish_reason": "stop"}}})
	}))
	defer server.Close()
	if _, err = saveConfig(request{LLM: service{URL: server.URL + "/v1", Model: "fixture"}}); err != nil {
		t.Fatal(err)
	}
	q := request{Value: "When?", History: []core.Turn{{Role: "user", Text: "The meeting"}}}
	if _, err = run("ask", q); err == nil || calls.Load() != 0 {
		t.Fatal("a missing ID must not send the library")
	}
	got, err := run("askLibrary", q)
	if err != nil {
		t.Fatal(err)
	}
	answer := got.(core.Answer)
	ref, ok := answer.Refs["R1:L1"]
	if !ok || ref.RecID != id || ref.T == nil || *ref.T != 2 || calls.Load() != 2 {
		t.Fatalf("missing recording citation: %+v", answer.Refs)
	}
}

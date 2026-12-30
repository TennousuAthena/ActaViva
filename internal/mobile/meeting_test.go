//go:build harmony || mobile

package mobile

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"actaviva/internal/core"
)

func mustCall(t *testing.T, method string, r request) any {
	t.Helper()
	reply, err := run(method, r)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return reply
}
func TestMeetingRoundtrip(t *testing.T) {
	testLibrary(t)
	if _, err := run("liveTurn", request{Value: core.Home, Turns: []core.LiveLine{{End: 3}}}); err == nil {
		t.Fatal("read outside the pending recording")
	}
	dir := mustCall(t, "start", request{Mic: true, System: true}).(string)
	first, second := make([]byte, 128000), make([]byte, 128000)
	for n := 0; n < 32000; n++ {
		for i, hz := range []float64{128, 225} {
			x := float64(n) * 2 * math.Pi * hz / 16000
			s := uint16(int16(8100*math.Sin(x) + 3400*math.Sin(2*x)))
			if i == 0 {
				binary.LittleEndian.PutUint16(first[2*n:], s)
			} else {
				binary.LittleEndian.PutUint16(second[64000+2*n:], s)
			}
		}
	}
	for name, p := range map[string][]byte{"mic.pcm": first, "system.pcm": second} {
		if err := os.WriteFile(filepath.Join(dir, name), p, 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := request{Value: dir, Enabled: true}
	for i := range 2 {
		r.Turns = append(r.Turns, core.LiveLine{Index: i, Start: float64(2 * i), End: float64(2*i + 2), Text: []string{"Discuss ship dates", "Review the interface"}[i]})
		view := mustCall(t, "liveTurn", r).(core.F)
		r.Voices = view["voices"].(core.LiveVoices)
		r.Topics = view["topics"].([]core.LiveBranch)
		r.Turns[i].Speaker = view["speaker"].(int)
		if r.Turns[i].Speaker != i {
			t.Fatal("speaker lost or swapped", i)
		}
	}
	r.Turns[0].Name = "Taylor"
	id := mustCall(t, "finish", r).(string)
	rec := core.GetRec(id)
	if rec.Duration != 4 || rec.Speakers["0"] != "Taylor" || len(core.GetLines(id)) != 2 || len(core.SavedLiveOutline(id)) == 0 {
		t.Fatal("sample clock, map or speaker lost")
	}
	edit := request{ID: id, Index: 0, Was: r.Turns[0].Text, Parts: []core.EditPart{
		{Speaker: 0, Text: "Discuss"}, {Speaker: 1, Text: "ship dates"},
	}}
	mustCall(t, "edit", edit)
	split := core.GetLines(id)
	if len(split) != 3 || split[0].Speaker != 0 || split[1].Speaker != 1 || split[1].End != 2 || split[2].Start != 2 {
		t.Fatal("speaker correction lost timing or changed the next voice", split)
	}
	if _, err := run("edit", edit); err == nil {
		t.Fatal("stale speaker correction succeeded")
	}
	mustCall(t, "undo", request{ID: id})
	if lines := core.GetLines(id); len(lines) != 2 || lines[0].Speaker != 0 || lines[0].Text != edit.Was || len(core.SavedLiveOutline(id)) == 0 {
		t.Fatal("speaker edit undo did not restore original")
	}
	edit.Parts = []core.EditPart{{Speaker: -1, Name: "Casey", Text: edit.Was}}
	mustCall(t, "edit", edit)
	if lines := core.GetLines(id); lines[0].Speaker != 2 || core.GetRec(id).Speakers["2"] != "Casey" {
		t.Fatal("could not assign a new speaker")
	}
	mustCall(t, "undo", request{ID: id})
	if _, err := run("liveTurn", r); err == nil {
		t.Fatal("read completed session")
	}
	if _, err := run("voiceAdd", request{ID: "missing", Value: "Taylor"}); err == nil {
		t.Fatal("enrolled nonexistent source")
	}
	mustCall(t, "voiceAdd", request{ID: id, Value: "Taylor"})
	v, err := voiceSamples()
	if err != nil || len(v) != 1 {
		t.Fatal("not enrolled")
	}
	if raw, _ := json.Marshal(mustCall(t, "voiceList", request{})); strings.Contains(string(raw), "vector") {
		t.Fatal("exposed voice features")
	}
	mustCall(t, "voiceDelete", request{Value: "Taylor"})
	if v, err := voiceSamples(); err != nil || len(v) != 0 {
		t.Fatal("voice not forgotten")
	}
	mustCall(t, "addWord", request{Value: "design", Values: []string{"interface"}})
	mustCall(t, "applyWord", request{Value: "design"})
	if !strings.Contains(core.GetLines(id)[1].Text, "design") {
		t.Error("word not applied")
	}
	mustCall(t, "dropWord", request{Value: "design"})
	mustCall(t, "autofix", request{Enabled: false})
	if core.LoadSettings().Autofix() {
		t.Error("word setting ignored")
	}
	mustCall(t, "addKind", request{Value: "Standup", ID: "meeting", Was: "next steps"})
	kind := ""
	for _, k := range core.KindInfos() {
		if k.Name == "Standup" {
			kind = k.ID
		}
	}
	mustCall(t, "classify", request{ID: id, Value: kind, Values: []string{"alpha"}})
	mustCall(t, "renameTag", request{Was: "alpha", Value: "beta"})
	if got := core.GetRec(id); got.Kind != kind || len(got.Tags) != 1 || got.Tags[0] != "beta" {
		t.Error("tags or category missing")
	}
	mustCall(t, "dropKind", request{ID: kind, Value: "meeting"})
	if core.GetRec(id).Kind != "meeting" {
		t.Error("kind fallback missing")
	}
	mustCall(t, "owner", request{Value: "Test Owner", Values: []string{"Alias"}})
	if config()["owner"] != "Test Owner" {
		t.Error("profile not saved")
	}
}
func TestInterruptedMeeting(t *testing.T) {
	testLibrary(t)
	dir := mustCall(t, "start", request{Mic: true}).(string)
	pcm := make([]byte, 64000)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(6300*math.Sin(float64(i)*0.07))))
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
		t.Fatal(err)
	}
	id := mustCall(t, "finish", request{Value: dir, Enabled: false, Turns: []core.LiveLine{{Text: "Opening discussion", End: 1}}}).(string)
	if len(core.GetLines(id)) != 0 || len(core.SavedLiveOutline(id)) != 1 {
		t.Fatal("interruption must keep the map and allow a complete transcript")
	}
	mustCall(t, "lines", request{ID: id, Lines: []core.Line{{End: 2, Text: "Complete discussion"}}})
	if lines := core.GetLines(id); len(lines) != 1 || lines[0].Text != "Complete discussion" {
		t.Fatal("full transcription blocked after interruption")
	}
}

func approvedText(t *testing.T, m service) request {
	t.Helper()
	if m.Provider == "" {
		m.Provider = "custom"
	}
	m.Consent = mustCall(t, "modelNotice", request{LLM: m, Value: "llm"}).(core.ModelNotice).Scope
	return request{LLM: m}
}
func TestCloudTranscription(t *testing.T) {
	testLibrary(t)
	t.Setenv("PATH", t.TempDir())
	presets := map[string]service{}
	for _, p := range config()["asrPresets"].([]service) {
		presets[p.Provider] = p
	}
	for _, name := range []string{"ling", "qwen", "zhipu", "openai", "groq", "mistral", "siliconflow", "elevenlabs"} {
		p := presets[name]
		if p.URL != core.ProviderOf(name).BaseURL || p.Model != core.ProviderOf(name).ManualASR || len(p.Choices) != 0 || p.Saved || p.Consent != "" {
			t.Fatal("invalid transcription preset", name)
		}
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer synthetic-token" || r.FormValue("model") != "Ming-3.0-asr-tiny" {
			t.Error("unexpected audio request")
		}
		w.Write([]byte(`{"text":"A new meeting."}`))
	}))
	defer endpoint.Close()
	m := presets["ling"]
	m.URL, m.Key = endpoint.URL+"/v1/", "synthetic-token"
	if _, err := run("asrSave", request{ASR: m}); err == nil {
		t.Fatal("missing confirmation accepted")
	}
	m.Consent = mustCall(t, "modelNotice", request{Value: "asr", ASR: m}).(core.ModelNotice).Scope
	mustCall(t, "asrSave", request{ASR: m})
	current := config()["asr"].(service)
	if !current.Saved || current.Key != "" || current.Provider != m.Provider || current.Consent == "" || current.Consent != m.Consent {
		t.Fatal("saved configuration lost confirmation or revealed credentials")
	}
	mustCall(t, "asrTest", request{ASR: current})
	changed := current
	changed.URL += "/other"
	if _, err := run("asrSave", request{ASR: changed}); err == nil {
		t.Fatal("stale confirmation accepted")
	}
	changed.Consent = mustCall(t, "modelNotice", request{Value: "asr", ASR: changed}).(core.ModelNotice).Scope
	if _, err := run("asrSave", request{ASR: changed}); err == nil {
		t.Fatal("new endpoint kept old key")
	}
	dir := mustCall(t, "start", request{Mic: true}).(string)
	pcm := make([]byte, 64000)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(6300*math.Sin(float64(i)*0.07))))
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
		t.Fatal(err)
	}
	id := mustCall(t, "finish", request{Value: dir}).(string)
	mustCall(t, "transcribe", request{ID: id})
	if lines := core.GetLines(id); len(lines) != 1 || lines[0].Text != "A new meeting." {
		t.Fatal("no saved transcript")
	}
}

func TestRecognitionLanguageAndModels(t *testing.T) {
	testLibrary(t)
	for _, p := range config()["presets"].([]service) {
		if p.Model != "" || len(p.Choices) != 0 {
			t.Fatalf("static chat model for %s", p.Provider)
		}
	}
	if _, err := run("recordingLanguage", request{Value: "not-a-language"}); err == nil {
		t.Fatal("invalid recognition language")
	}
	cfg := mustCall(t, "recordingLanguage", request{Value: "Cantonese"}).(core.F)
	list := cfg["languages"].([]core.RecognitionLanguage)
	if len(list) != len(core.RecognitionLanguages()) || list[0].ID != core.AutoLanguage || cfg["language"] != "Cantonese" {
		t.Fatal("language selection")
	}
	for _, m := range []string{"whisper-1", "gpt-transcribe"} {
		a := service{Provider: "openai", URL: core.ProviderOf("openai").BaseURL, Model: m}
		hints := mustCall(t, "modelHints", request{Value: "asr", ASR: a}).(core.F)
		support := hints["languageSupport"].(core.LanguageSupport)
		if support.Supported != (m == "gpt-transcribe") || (!support.Supported && support.Note == "") || hints["needKey"] != true || hints["manualASR"] != false {
			t.Fatalf("draft support for %s: %+v", m, hints)
		}
	}
	a := service{Provider: "zhipu", URL: core.ProviderOf("zhipu").BaseURL}
	if h := mustCall(t, "modelHints", request{Value: "asr", ASR: a}).(core.F); h["manualASR"] != true || !h["languageSupport"].(core.LanguageSupport).AutoOnly {
		t.Fatal("manual ASR")
	}
	received := make(chan string, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"fixture-chat"},{"id":"whisper-fixture"}]}`))
		case "/v1/audio/transcriptions":
			select {
			case received <- r.FormValue("language"):
			default:
			}
			w.Write([]byte(`{"text":""}`))
		default:
			http.Error(w, "unavailable", 503)
		}
	}))
	defer endpoint.Close()
	m := service{Provider: "custom", URL: endpoint.URL + "/v1"}
	chat := mustCall(t, "llmList", request{LLM: m}).([]core.F)
	speech := mustCall(t, "asrList", request{ASR: m}).([]core.ModelInfo)
	if len(chat) == 0 || chat[0]["id"] != "fixture-chat" || chat[0]["reach"] == nil || len(speech) == 0 || speech[0].ID != "whisper-fixture" {
		t.Fatalf("API models: %v, %v", chat, speech)
	}
	if _, err := run("llmList", request{LLM: service{URL: endpoint.URL + "/error"}}); err == nil {
		t.Fatal("failed list returned a static model")
	}
	dir := mustCall(t, "start", request{Mic: true}).(string)
	pcm := make([]byte, 64000)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(6400*math.Sin(float64(i)*0.05))))
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
		t.Fatal(err)
	}
	id := mustCall(t, "finish", request{Value: dir}).(string)
	m.Model = "whisper-fixture"
	mustCall(t, "settings", request{ASR: m})
	mustCall(t, "recordingLanguage", request{Value: "Japanese"})
	if result, err := run("transcribe", request{ID: id, CanFallback: true}); err == nil || result != nil {
		t.Fatalf("Japanese fell back to system Mandarin: %v", result)
	}
	select {
	case lang := <-received:
		if lang != "ja" {
			t.Fatalf("wrong language for existing recording: %q", lang)
		}
	default:
		t.Fatal("service was not called")
	}
}

func TestHarmonyServiceRoutes(t *testing.T) {
	testLibrary(t)
	if len(config()["presets"].([]service)) != 4 {
		t.Fatal("expected four presets")
	}
	for _, base := range []string{"http://127.0.0.1:5001/v1", "https://two.invalid/v1"} {
		mustCall(t, "llmSave", approvedText(t, service{URL: base, Model: "demo", Key: "fixture-value"}))
	}
	services := config()["services"].([]service)
	if len(services) != 2 {
		t.Fatal("second custom service overwrote the first")
	}
	mustCall(t, "llmUse", request{ID: services[1].ID, Value: core.UseAsk})
	mustCall(t, "llmBackup", request{Enabled: true})
	c := config()
	if c["ask"].(service).URL == c["llm"].(service).URL || !strings.Contains(c["ask"].(service).Destinations, "two.invalid") {
		t.Error("effective destinations missing")
	}
	if raw, _ := json.Marshal(c); strings.Contains(string(raw), "fixture-value") {
		t.Error("key disclosed")
	}
	next := services[0]
	next.URL = "http://127.0.0.1:5002/v1"
	if _, err := run("llmSave", request{LLM: next}); err == nil {
		t.Fatal("stale confirmation was accepted")
	}
	mustCall(t, "llmSave", approvedText(t, next))
	if core.LoadSettings().LLMs[0].APIKey != "" {
		t.Fatal("different endpoint inherited old key")
	}
	mustCall(t, "llmDefault", request{ID: services[1].ID})
	if config()["llm"].(service).ID != services[1].ID {
		t.Fatal("default not updated")
	}
	mustCall(t, "llmDrop", request{ID: services[1].ID})
	if config()["ask"].(service).ID != services[0].ID {
		t.Fatal("dangling route")
	}
}
func TestModelDisclosureMatchesSavedService(t *testing.T) {
	testLibrary(t)
	for _, m := range []service{
		{Provider: "ollama", URL: core.ProviderOf("ollama").BaseURL, Model: "demo"},
		{Provider: "ollama", URL: core.ProviderOf("ollama").BaseURL, Model: "demo-cloud"},
		{Provider: "custom", URL: "http://127.0.0.1:3425/v1", Model: "auto"},
		{Provider: "custom", URL: "http://team.local/v1", Model: "demo"},
	} {
		n := mustCall(t, "modelNotice", request{LLM: m, Value: "llm"}).(core.ModelNotice)
		r := n.Reach
		m.Consent = n.Scope
		if len(core.LoadSettings().LLMs) != 0 {
			t.Fatal("preview changed settings")
		}
		c := mustCall(t, "llmSave", request{LLM: m}).(core.F)
		v := c["llm"].(service)
		if v.Consent == "" || v.Consent != m.Consent || v.Reach != r || c["privacy"].(core.ModelPrivacy).Local != (m.Provider == "ollama" && m.Model == "demo") {
			t.Errorf("disclosure changed when saving %s: %v / %v", m.Model, r, c["privacy"])
		}
		mustCall(t, "llmDrop", request{ID: v.ID})
	}
}

func TestLocalModelPickerAndOrder(t *testing.T) {
	testLibrary(t)
	models := core.ModelList{Chat: []core.ModelInfo{{ID: "local"}, {ID: "example-cloud"}}}
	local := nearbyModels([]core.Found{
		{Provider: "ollama", Up: true, BaseURL: core.ProviderOf("ollama").BaseURL, Models: models},
		{Provider: "magpie", Up: true, BaseURL: core.ProviderOf("magpie").BaseURL, Models: models},
		{Provider: "ollama", Up: true, BaseURL: "https://other.invalid", Models: models},
		{Provider: "lmstudio", Up: false, BaseURL: core.ProviderOf("lmstudio").BaseURL, Models: models},
	})
	if len(local) != 1 || local[0].Model != "" || !slices.Equal(local[0].Choices, []string{"local"}) || local[0].Key != "" {
		t.Fatal("found an ineligible local service", local)
	}
	for _, model := range []string{"first", "second", "third"} {
		mustCall(t, "llmSave", approvedText(t, service{URL: "http://127.0.0.1:1234/v1", Model: model}))
	}
	services := config()["services"].([]service)
	mustCall(t, "llmMove", request{ID: services[2].ID, Index: -1})
	got := config()["services"].([]service)
	if got[0].Model != "first" || got[1].Model != "third" || got[2].Model != "second" {
		t.Error("wrong fallback order")
	}
	if _, err := run("llmMove", request{ID: services[2].ID, Index: -1}); err == nil {
		t.Error("moving a backup changed the default service")
	}
}

func TestLibraryActions(t *testing.T) {
	testLibrary(t)
	if got := core.TodoOwners("嘉慧， 浩然/嘉慧、对方"); !slices.Equal(got, []string{"嘉慧", "浩然"}) || len(core.TodoOwners("N/A")) > 0 {
		t.Fatal(got)
	}
	dir := mustCall(t, "start", request{Mic: true}).(string)
	if _, err := run("nameLive", request{Value: core.Home, Was: "Outside"}); err == nil {
		t.Fatal("named a non-recording")
	}
	mustCall(t, "nameLive", request{Value: dir, Was: "Temporary"})
	if _, err := run("finish", request{Value: dir}); err != core.ErrSilent {
		t.Fatal(err)
	}
	if _, err := run("find", request{Value: "Library"}); err == nil {
		t.Fatal("missing model")
	}
	mustCall(t, "addWord", request{Value: "Library"})
	dropped := mustCall(t, "dropWord", request{Value: "Library"}).(core.F)["removed"].(core.VocabEntry)
	mustCall(t, "restoreWord", request{Word: dropped})
	if len(core.Vocab()) != 1 {
		t.Fatal("undo deletion")
	}
	preview := mustCall(t, "pasteWords", request{Value: "Opening = Openingg"}).(core.VocabImport)
	if preview.Added != 1 || len(core.Vocab()) != 1 {
		t.Fatal("preview changed vocabulary")
	}
	mustCall(t, "pasteWords", request{Value: "Opening = Openingg", Enabled: true})
	if len(core.Vocab()) != 2 {
		t.Fatal("vocabulary import")
	}
}

func TestKeyHintAndEffort(t *testing.T) {
	testLibrary(t)
	m := service{Provider: "openai", Key: "sk-ant-" + "fixture", Model: "demo"}
	if len(otherProviders(m)) == 0 {
		t.Fatal("wrong provider")
	}
	if _, err := run("llmSave", approvedText(t, m)); err == nil {
		t.Fatal("accepted wrong key")
	}
	m = service{URL: "http://127.0.0.1:5001/v1", Model: "demo", Effort: "low"}
	mustCall(t, "llmSave", approvedText(t, m))
	if config()["llm"].(service).Effort != "low" {
		t.Fatal("reasoning setting not retained")
	}
}

func TestPickedDocumentAndParticipants(t *testing.T) {
	testLibrary(t)
	picked := func(text string) core.F {
		t.Helper()
		raw := []byte(`{"segments":[{"speaker":0,"text":"` + text + `","start":0,"end":2},{"speaker":1,"text":"Monday","start":2,"end":4}],"speakers":{"0":"Jia","1":"Hao"}}`)
		if err := os.WriteFile(filepath.Join(core.Home, "incoming.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		return mustCall(t, "importPicked", request{Value: "Library.json"}).(core.F)
	}
	a := picked("Open")
	if b := picked("Open"); b["known"] != true || a["id"] != b["id"] {
		t.Fatal("duplicate copy")
	}
	if b := picked("Door"); b["known"] != false || a["id"] == b["id"] {
		t.Fatal("different content with same size")
	}
	if p := mustCall(t, "person", request{Value: "Hao"}).(core.PersonDetail); len(p.Recs) != 2 || p.Seconds != 4 {
		t.Fatal("person recording list")
	}
	if _, err := run("mergePerson", request{Was: "Hao", Value: "Unknown"}); err == nil {
		t.Fatal("unknown destination")
	}
	mustCall(t, "mergePerson", request{Was: "Hao", Value: "Jia"})
	if p := mustCall(t, "person", request{Value: "Jia"}).(core.PersonDetail); len(p.Recs) != 2 || p.Seconds != 8 {
		t.Fatal("merge changed speech duration")
	}
}

func TestHarmonyDeclineSample(t *testing.T) {
	testLibrary(t)
	mustCall(t, "guide", request{})
	mustCall(t, "endGuide", request{})
	if g := mustCall(t, "guide", request{}).(core.F); g["show"] != false || g["sample"] != "" || len(core.AllRecs("")) != 0 {
		t.Fatal(g)
	}
	if g := mustCall(t, "guide", request{Enabled: true}).(core.F); g["show"] != true || g["sample"] != "" {
		t.Fatal(g)
	}
}

func TestHarmonyFirstRunAndCorrections(t *testing.T) {
	testLibrary(t)
	if g := mustCall(t, "guide", request{}).(core.F); g["show"] != true || g["sample"] != "" || len(core.AllRecs("")) != 0 || core.UpdateChecks().Answered {
		t.Fatal("guide must not import or decide about updates")
	}
	one := mustCall(t, "addSample", request{}).(string)
	if mustCall(t, "addSample", request{}) != one || len(core.AllRecs("")) != 1 {
		t.Fatal("sample not idempotent")
	}
	sample := mustCall(t, "detail", request{ID: one}).(core.F)["item"].(card)
	if !sample.SilentSample || sample.PCM || !sample.Audio || sample.Minutes == "" {
		t.Fatal("missing silent sample flag, duration or playback")
	}
	for _, method := range []string{"voiceAdd", "lines", "transcribe"} {
		if _, err := run(method, request{ID: one, Value: "嘉慧"}); err != core.ErrSilentSample {
			t.Fatalf("%s: %v", method, err)
		}
	}
	if _, err := run("enroll", request{ID: one, Index: 1, Value: "嘉慧", Enabled: true}); err != core.ErrSilentSample {
		t.Fatalf("enroll: %v", err)
	}
	if _, err := run("requeue", request{ID: one, Value: "transcribe"}); err != core.ErrSilentSample {
		t.Fatalf("requeue transcribe: %v", err)
	}
	mustCall(t, "endGuide", request{})
	if g := mustCall(t, "guide", request{}).(core.F); g["show"] != false || g["sample"] != one {
		t.Fatal("guide did not finish")
	}
	ids := []string{}
	for range 2 {
		id, err := core.ImportLines(core.F{"title": "Library", "duration": 7, "status": "ready"}, []core.Line{{Idx: 0, Text: "Libary day", Start: 0, End: 7, Speaker: 0}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	mustCall(t, "addWord", request{Value: "Library", Values: []string{"day"}})
	q := request{ID: ids[0], Was: "Libary", Value: "Library", Enabled: true}
	if _, err := run("correctLibrary", request{ID: ids[0], Was: "stale", Value: "Library"}); err == nil {
		t.Fatal("stale selection accepted")
	}
	fix := mustCall(t, "correctLibrary", q).(core.ApplyResult)
	if fix.Recordings != 2 || fix.Lines != 2 || len(fix.Corrections) != 2 {
		t.Fatal(fix)
	}
	for _, id := range ids {
		if core.GetLines(id)[0].Text != "Library day" {
			t.Fatal("unselected alias replaced")
		}
	}
	mustCall(t, "undoWords", request{Corrections: fix.Corrections})
	for _, id := range ids {
		if core.GetLines(id)[0].Text != "Libary day" {
			t.Fatal("incomplete undo")
		}
	}
	if len(core.HeardOwners("Libary", "")) != 0 {
		t.Fatal("learned form not undone")
	}
	mustCall(t, "correctSelected", q)
	if core.GetLines(ids[1])[0].Text != "Libary day" {
		t.Fatal("scope widened")
	}
	mustCall(t, "renameSpeaker", request{ID: ids[0], Index: 0, Value: "嘉慧"})
	if core.GetRec(ids[0]).Speakers["0"] != "嘉慧" {
		t.Fatal("speaker name")
	}
	mustCall(t, "tagColor", request{ID: sample.Tags[0], Value: "red"})
	if core.TagInfos()[0].Color != "red" {
		t.Fatal("tag color")
	}
}

func TestSearchPreviewAndNextPage(t *testing.T) {
	testLibrary(t)
	var lines []core.Line
	for i := range 10 {
		lines = append(lines, core.Line{Idx: i, Speaker: 0, Text: "Library day", Start: float64(i), End: float64(i + 1)})
	}
	id, err := core.ImportLines(core.F{"title": "Schedule", "duration": 10, "status": "ready"}, lines)
	if err != nil {
		t.Fatal(err)
	}
	mustCall(t, "renameSpeaker", request{ID: id, Index: 0, Value: "嘉慧"})
	cards := mustCall(t, "open", request{Value: "Library"}).(core.F)["records"].([]card)
	if len(cards) != 1 || cards[0].Hit == nil || len(cards[0].Hit.Lines) != 6 || cards[0].Hit.Total != 10 || cards[0].Hit.Lines[0].Who != "嘉慧" {
		t.Fatal(cards)
	}
	more := mustCall(t, "moreHits", request{ID: id, Value: "Library", Index: 6}).(core.SearchResult)
	if len(more.Recordings) != 1 || len(more.Recordings[0].Lines) != 4 || more.Recordings[0].Lines[0].Idx != 6 {
		t.Fatal(more)
	}
}

func TestMoveOnlyConfirmedSpellings(t *testing.T) {
	testLibrary(t)
	add := func(name string) { mustCall(t, "addWord", request{Value: name, Values: []string{"form"}}) }
	add("first")
	r := request{Value: "third", Values: []string{"form"}}
	r.MoveHeard = mustCall(t, "heardOwners", r).(map[string][]string)
	add("second")
	mustCall(t, "addWord", r)
	if got := core.HeardOwners("form", "third"); !slices.Equal(got, []string{"second"}) {
		t.Fatal(got)
	}
}

func TestHandheldPickMedia(t *testing.T) {
	testLibrary(t)
	dir := mustCall(t, "start", request{Mic: true}).(string)
	pcm := make([]byte, 64000)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(5000*math.Sin(float64(i)*0.1))))
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
		t.Fatal(err)
	}
	id := mustCall(t, "finish", request{Value: dir}).(string)
	wav, err := os.ReadFile(filepath.Join(core.RecDir(id), "audio.wav"))
	if err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(core.Home, "incoming.media")
	if err = os.WriteFile(original, []byte("synthetic source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(core.Home, "incoming.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	s := &Session{}
	var picked string
	for i, title := range []string{"Library", "Renamed"} {
		data, _ := json.Marshal(request{Value: original, Was: title})
		reply, e := s.answer(t.Context(), int64(i+1), "pickMedia", data)
		if e != nil {
			t.Fatal(e)
		}
		result := reply.(core.F)
		got := result["id"].(string)
		if got == "" || result["known"] != (i == 1) || i == 1 && picked != got {
			t.Fatal(result)
		}
		picked = got
	}
	if rec := core.GetRec(picked); rec == nil || rec.Status != "ready" || rec.Title != "Library" || rec.AudioFile != "audio.wav" {
		t.Fatal("not ready for local playback")
	}
}

func TestRemovedLiveVoiceStaysPrivate(t *testing.T) {
	testLibrary(t)
	bank := core.LiveVoices{{Name: "嘉慧", Count: 1, Vector: []float64{0.2, 0.8}}}
	if err := saveLiveVoices(bank); err != nil {
		t.Fatal(err)
	}
	s := &Session{}
	r := request{Value: "嘉慧"}
	if _, e := s.liveVoice("voiceAdd", r); e == nil {
		t.Fatal("missing consent")
	}
	if _, e := s.liveVoice("voiceDelete", r); e != nil {
		t.Fatal(e)
	}
	if _, e := s.liveVoice("undoVoiceDelete", request{Value: "浩然"}); e == nil {
		t.Fatal("wrong person")
	}
	reply, err := s.liveVoice("undoVoiceDelete", r)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := json.Marshal(reply); strings.Contains(string(data), "vector") {
		t.Fatal("signature left library")
	}
	if _, e := s.liveVoice("undoVoiceDelete", r); e == nil {
		t.Fatal("restored twice")
	}
	if v, err := voiceSamples(); err != nil || len(v) != 1 || v[0].Name != r.Value {
		t.Fatal("failed to restore")
	}
}

func TestRecognitionSettings(t *testing.T) {
	testLibrary(t)
	initial := config()
	langs := initial["languages"].([]core.RecognitionLanguage)
	if len(langs) != 31 || langs[0].ID != core.AutoLanguage || initial["language"] != core.AutoLanguage {
		t.Fatal("expected auto plus 30 languages", langs, initial["language"])
	}
	for _, preset := range initial["presets"].([]service) {
		if preset.Model != "" || len(preset.Choices) != 0 {
			t.Fatal("preset disclosed a model", preset.Provider)
		}
	}
	for _, lang := range langs {
		if c := mustCall(t, "recordingLanguage", request{Value: lang.ID}).(core.F); c["language"] != lang.ID || c["systemLocale"] != core.SystemLocale(lang.ID) {
			t.Fatal(lang.ID)
		}
	}
	if _, err := run("recordingLanguage", request{Value: "invalid"}); err == nil {
		t.Fatal("unknown language accepted")
	}
	mustCall(t, "recordingLanguage", request{Value: "Cantonese"})
	for _, tc := range []struct {
		id, model string
		supported bool
	}{
		{"openai", "whisper-1", false}, {"openai", "gpt-transcribe", true}, {"zhipu", "", false}, {"groq", "", true},
	} {
		p := core.ProviderOf(tc.id)
		m := service{Provider: p.ID, URL: p.BaseURL, Model: tc.model}
		info := mustCall(t, "modelHints", request{Value: "asr", ASR: m}).(core.F)
		support := info["languageSupport"].(core.LanguageSupport)
		if support.Supported != tc.supported || (support.Note == "") != tc.supported || info["manualASR"] != (p.ManualASR != "") {
			t.Fatal(tc, support)
		}
	}
	if core.LoadSettings().Language != "Cantonese" {
		t.Fatal("preview changed the stored choice")
	}
}

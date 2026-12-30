//go:build harmony || mobile

package mobile

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// app stands in for a phone: its "M4A" is the WAV, its speech engine knows
// one sentence.
type app struct {
	t       *testing.T
	s       *Session
	mu      sync.Mutex
	replies map[int64]chan string
	events  []string
	secrets map[string]string
	asked   map[string]int
	dropped int
	next    int64
	// slow holds transcriptions back until it is closed.
	jobs, wave, mediaOnly                  bool
	offline, system, empty, builtin, voice bool
	slow                                   chan struct{}
	refuse                                 bool
	started                                chan struct{}
}

func launch(t *testing.T, home string, a *app) *app {
	t.Helper()
	if a == nil {
		a = &app{}
	}
	a.t, a.replies, a.asked, a.started = t, map[int64]chan string{}, map[string]int{}, make(chan struct{}, 9)
	loc, voice, was, lang := time.Local, core.VoiceprintDir, core.Home, i18n.Lang()
	for _, name := range []string{"TMPDIR", "GODEBUG", "SSL_CERT_DIR", "ACTAVIVA_NO_FFMPEG"} {
		t.Setenv(name, os.Getenv(name))
	}
	offers := []string{"media", "speech", "secrets"}
	if a.offline {
		offers = []string{"media", "offline"}
	}
	if a.mediaOnly {
		offers = []string{"media", "progress"}
	}
	if a.wave {
		offers = []string{"waveQueue", "secrets"}
		if a.jobs {
			offers = append(offers, "jobs")
		}
	}
	ready := make(chan struct{})
	s, err := Open(Options{Home: home, Temp: filepath.Join(home, "tmp"), Locale: "en", Zone: "Asia/Shanghai",
		Offers: offers, Secrets: maps.Clone(a.secrets)},
		func(kind Kind, id int64, data []byte) { a.hear(ready, kind, id, string(data)) })
	if err != nil {
		t.Fatal(err)
	}
	a.s = s
	close(ready)
	t.Cleanup(func() { s.Close(); time.Local, core.VoiceprintDir, core.Home = loc, voice, was; i18n.Set(lang) })
	return a
}

func (a *app) hear(ready chan struct{}, kind Kind, id int64, data string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch kind {
	case Reply:
		a.replies[id] <- data
	case Changed:
		a.events = append(a.events, data)
	case Drop:
		a.dropped++
	case Ask:
		go func() { <-ready; a.serve(id, data) }()
	}
}

func (a *app) serve(id int64, data string) {
	var q struct {
		Name string
		Args struct {
			Path, Source, Target, Feature string
			Sources                       []string
			Secrets                       map[string]string
		}
	}
	if err := json.Unmarshal([]byte(data), &q); err != nil {
		a.t.Error(err)
	}
	a.mu.Lock()
	a.asked[q.Name]++
	slow, refuse := a.slow, a.refuse
	system, empty, builtin, voice := a.system, a.empty, a.builtin, a.voice
	a.mu.Unlock()
	reply := func(v any) {
		raw, _ := json.Marshal(map[string]any{"data": v})
		a.s.Answer(id, raw)
	}
	copyTo := func(src string) {
		raw, err := os.ReadFile(src)
		if err == nil {
			err = os.WriteFile(q.Args.Target, raw, 0600)
		}
		if err != nil {
			a.s.Answer(id, []byte(`{"error":"unreadable"}`))
			return
		}
		reply(true)
	}
	switch q.Name {
	case "media.probe":
		st, err := os.Stat(q.Args.Path)
		if err != nil {
			a.s.Answer(id, []byte(`{"error":"unreadable"}`))
			return
		}
		reply(map[string]any{"audio": true, "tracks": 1, "seconds": float64(st.Size()-44) / 32000})
	case "media.wav":
		copyTo(q.Args.Source)
	case "media.m4a":
		copyTo(q.Args.Sources[0])
	case "speech.ready":
		reply(map[string]bool{"transcribe": builtin || system, "recognition": builtin, "voice": voice, "separation": voice}[q.Args.Feature])
	case "system.status":
		if system {
			reply("ready")
		} else {
			reply("missing")
		}
	case "system.recognize":
		if empty {
			reply([]any{})
		} else {
			reply([]core.F{{"start": 0, "end": 2, "text": "This is the system recognizer."}})
		}
	case "speech.diarize":
		reply(json.RawMessage(`{"segments":[{"start":0,"end":2,"duration":2,"speaker":0}],"num_speakers":1,"speaker_embeddings":[]}`))
	case "speech.embed":
		reply(make([]float64, 8))
	case "speech.transcribe":
		a.started <- struct{}{}
		if slow != nil {
			<-slow
		}
		a.s.Advance(id, .5)
		reply(map[string]any{"segments": []any{map[string]any{"start": 0, "end": 2, "text": "We open the library at nine."}}, "model": "test", "seconds": 2})
	case "secrets.save":
		if refuse {
			a.s.Answer(id, []byte(`{"error":"locked"}`))
			return
		}
		a.mu.Lock()
		a.secrets = q.Args.Secrets
		a.mu.Unlock()
		reply(true)
	default:
		a.t.Errorf("unexpected question %s", q.Name)
	}
}

func (a *app) send(method string, r any) (int64, chan string) {
	raw, err := json.Marshal(r)
	if err != nil {
		a.t.Fatal(err)
	}
	c := make(chan string, 1)
	a.mu.Lock()
	a.next++
	id := a.next
	a.replies[id] = c
	a.mu.Unlock()
	a.s.Call(id, method, raw)
	return id, c
}

func (a *app) wait(c chan string, out any) string {
	a.t.Helper()
	select {
	case raw := <-c:
		var v struct {
			Data  json.RawMessage
			Error string
		}
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			a.t.Fatal(err)
		}
		if v.Error == "" && out != nil {
			if err := json.Unmarshal(v.Data, out); err != nil {
				a.t.Fatal(err)
			}
		}
		return v.Error
	case <-time.After(20 * time.Second):
		a.t.Fatal("no reply")
		return ""
	}
}

func (a *app) call(method string, r core.F, out any) {
	a.t.Helper()
	_, c := a.send(method, r)
	if msg := a.wait(c, out); msg != "" {
		a.t.Fatalf("%s: %s", method, msg)
	}
}

func (a *app) record() string {
	a.t.Helper()
	var dir, id string
	a.call("start", core.F{"mic": true}, &dir)
	pcm := make([]byte, 64000)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(int16(6300*math.Sin(float64(i)*0.07))))
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
		a.t.Fatal(err)
	}
	a.call("finish", core.F{"value": dir}, &id)
	return id
}

type shown struct {
	Item struct {
		Status, Stage, Title, Error string
		Duration                    float64
	}
	Audio string
	Lines []core.Line
}

func (a *app) until(id, status string) shown {
	a.t.Helper()
	var v shown
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if a.call("detail", core.F{"id": id}, &v); v.Item.Status == status {
			return v
		}
	}
	a.t.Fatalf("still %s at %s: %s", v.Item.Status, v.Item.Stage, v.Item.Error)
	return v
}

func TestOfflineSpeech(t *testing.T) {
	a := launch(t, t.TempDir(), &app{offline: true})
	a.call("recordingLanguage", core.F{"value": "Japanese"}, nil)
	id := a.record()
	v := a.until(id, "ready")
	if v.Audio == "" || len(v.Lines) != 0 || a.count("media.wav") != 0 || a.count("speech.transcribe") != 0 {
		t.Fatal(v)
	}
	var bank struct{ Available bool }
	a.call("people", nil, &bank)
	if bank.Available {
		t.Fatal("missing voice model")
	}
	retry := core.F{"values": []string{id}, "value": "offline"}
	a.reject("processAudio", retry)
	a.mu.Lock()
	a.voice, a.system, a.builtin = true, true, true
	a.mu.Unlock()
	a.call("people", nil, &bank)
	if !bank.Available {
		t.Fatal("installed voice model not seen")
	}
	a.reject("processAudio", core.F{"values": []string{id}, "value": "offline", "llm": core.F{"consent": "stale"}})
	a.call("processAudio", retry, nil)
	v = a.until(id, "ready")
	if len(v.Lines) != 1 || !strings.Contains(v.Lines[0].Text, "system") || a.count("speech.transcribe") != 0 || a.count("speech.diarize") != 1 {
		t.Fatal(v)
	}
	a.reject("processAudio", retry)
	a.mu.Lock()
	a.empty, a.voice = true, false
	a.mu.Unlock()
	v = a.until(a.record(), "ready")
	if len(v.Lines) != 1 || a.count("system.recognize") != 2 || a.count("speech.transcribe") != 1 || a.count("speech.diarize") != 1 {
		t.Fatal(v)
	}
	a.mu.Lock()
	a.builtin = false
	a.mu.Unlock()
	failed := a.record()
	v = a.until(failed, "failed")
	if v.Audio == "" || len(v.Lines) != 0 || !waitingForASR(core.GetRec(failed)) {
		t.Fatal(v)
	}
	a.mu.Lock()
	a.system, a.builtin = false, true
	a.mu.Unlock()
	a.call("processAudio", core.F{"values": []string{failed}, "value": "offline"}, nil)
	v = a.until(failed, "ready")
	if len(v.Lines) != 1 || a.count("speech.transcribe") != 2 || a.count("system.recognize") != 3 {
		t.Fatal(v)
	}
}

func TestOfflineAutomaticLanguage(t *testing.T) {
	a := launch(t, t.TempDir(), &app{offline: true, system: true, builtin: true})
	a.call("recordingLanguage", core.F{"value": "auto"}, nil)
	v := a.until(a.record(), "ready")
	if len(v.Lines) != 1 || !strings.Contains(v.Lines[0].Text, "library") || a.count("speech.transcribe") != 1 || a.count("system.recognize") != 0 {
		t.Fatalf("automatic recognition was pinned to the system locale: %+v", v)
	}
	a.mu.Lock()
	a.builtin = false
	a.mu.Unlock()
	v = a.until(a.record(), "ready")
	if len(v.Lines) != 1 || !strings.Contains(v.Lines[0].Text, "system") || a.count("system.recognize") != 1 || a.count("speech.transcribe") != 1 {
		t.Fatalf("missing system-language fallback: %+v", v)
	}
}

func TestSessionMediaOnly(t *testing.T) {
	home := t.TempDir()
	a := launch(t, home, &app{mediaOnly: true})
	id := a.record()
	v := a.until(id, "ready")
	if v.Item.Error != "" || len(v.Lines) != 0 || core.GetRec(id).Stages["transcribe"] != "skipped" || a.count("media.wav") != 0 {
		t.Fatalf("unexpected processing: %+v", v)
	}
	a.s.Close()
	b := launch(t, home, nil)
	if core.GetRec(id).Status != "ready" || b.count("speech.transcribe") != 0 {
		t.Fatal("retried without asking")
	}
	b.call("requeue", core.F{"id": id, "value": "transcribe"}, nil)
	if v = b.until(id, "ready"); len(v.Lines) != 1 {
		t.Fatal("cannot transcribe later")
	}
}

func TestSessionRecordsThroughTheQueue(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	id := a.record()
	v := a.until(id, "ready")
	if len(v.Lines) != 1 || v.Lines[0].Text != "We open the library at nine." || v.Item.Duration != 2 {
		t.Fatalf("not transcribed: %+v", v)
	}
	if filepath.Base(v.Audio) != "audio.m4a" {
		t.Fatal("plays", v.Audio)
	}
	mix := filepath.Join(core.RecDir(id), "source.wav")
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(mix); os.IsNotExist(err) {
			break
		}
		if time.Now().After(end) {
			t.Fatal("kept the uncompressed mix")
		}
	}
	// The playback file is enough to transcribe again.
	a.call("requeue", core.F{"id": id, "value": "transcribe"}, nil)
	for a.count("speech.transcribe") < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	if v = a.until(id, "ready"); len(v.Lines) != 1 {
		t.Fatal("second transcription failed")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !strings.Contains(strings.Join(a.events, ""), `"name":"ready"`) {
		t.Error("the app never heard that it was ready")
	}
}

func (a *app) count(name string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked[name]
}

func TestSessionOverlappingCalls(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	id := a.record()
	a.until(id, "ready")
	var last chan string
	var waiting []chan string
	for i := range 150 {
		_, c := a.send("open", core.F{"value": "library"})
		waiting = append(waiting, c)
		_, c = a.send("newFolder", core.F{"value": fmt.Sprint("Folder ", i)})
		waiting = append(waiting, c)
		_, last = a.send("rename", core.F{"id": id, "value": fmt.Sprint("Title ", i)})
		waiting = append(waiting, last)
	}
	for _, c := range waiting {
		if msg := a.wait(c, nil); msg != "" {
			t.Fatal(msg)
		}
	}
	var shelf struct {
		Folders []struct{ Path string }
	}
	a.call("open", core.F{}, &shelf)
	if len(shelf.Folders) != 150 {
		t.Error("folders:", len(shelf.Folders))
	}
	if v := a.until(id, "ready"); v.Item.Title != "Title 149" {
		t.Error("changes ran out of order:", v.Item.Title)
	}
}

func TestSessionCancelAndDelete(t *testing.T) {
	home := t.TempDir()
	a := launch(t, home, nil)
	// A long call the user gives up on.
	id := a.record()
	a.until(id, "ready")
	block := make(chan struct{})
	entered := make(chan struct{}, 2)
	server := blockingChat(t, entered, block)
	defer close(block)
	var notice struct{ Scope string }
	m := core.F{"provider": "custom", "url": server, "model": "demo", "key": "fixture-value"}
	a.call("modelNotice", core.F{"value": "llm", "llm": m}, &notice)
	m["consent"] = notice.Scope
	a.call("llmSave", core.F{"llm": m}, nil)
	call, reply := a.send("notes", core.F{"id": id})
	<-entered
	if _, second := a.send("notes", core.F{"id": id}); a.wait(second, nil) == "" {
		t.Error("made the same notes twice at once")
	}
	a.s.Cancel(call)
	if a.wait(reply, nil) == "" {
		t.Error("a cancelled call succeeded")
	}
	// Deleting waits for what still works on the recording.
	_, reply = a.send("notes", core.F{"id": id})
	<-entered
	a.call("delete", core.F{"id": id}, nil)
	if a.wait(reply, nil) == "" {
		t.Error("notes for a deleted recording")
	}
	if _, c := a.send("detail", core.F{"id": id}); a.wait(c, nil) == "" {
		t.Error("the recording is still there")
	}
}

func TestSessionGoesOnAfterItWasKilled(t *testing.T) {
	home := t.TempDir()
	a := launch(t, home, &app{slow: make(chan struct{})})
	id := a.record()
	<-a.started
	done := make(chan struct{})
	go func() { a.s.Close(); close(done) }()
	time.Sleep(50 * time.Millisecond)
	close(a.slow)
	<-done
	if a.dropped == 0 {
		t.Error("the app wasn't told to stop")
	}
	b := launch(t, home, nil)
	if v := b.until(id, "ready"); len(v.Lines) != 1 {
		t.Fatal("lost the transcription")
	}
}

func TestSessionFollowsAMovedFolder(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "A/Library"), filepath.Join(root, "B/Library")
	a := launch(t, first, &app{slow: make(chan struct{})})
	id := a.record()
	<-a.started
	close(a.slow)
	a.until(id, "ready")
	a.s.Close()
	if err := os.MkdirAll(filepath.Dir(second), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(first, second); err != nil {
		t.Fatal(err)
	}
	b := launch(t, second, nil)
	if v := b.until(id, "ready"); !strings.HasPrefix(v.Audio, second) {
		t.Fatal("audio is still at", v.Audio)
	}
	b.call("requeue", core.F{"id": id, "value": "prepare"}, nil)
	if v := b.until(id, "ready"); len(v.Lines) != 1 {
		t.Fatal("can't process it where it is now")
	}
}

func TestSessionKeepsKeysOutOfFiles(t *testing.T) {
	home := t.TempDir()
	a := launch(t, home, nil)
	m := core.F{"provider": "custom", "url": "https://one.invalid/v1", "model": "demo", "key": "fixture-value"}
	var notice struct{ Scope string }
	a.call("modelNotice", core.F{"value": "llm", "llm": m}, &notice)
	m["consent"] = notice.Scope
	a.call("llmSave", core.F{"llm": m}, nil)
	filepath.WalkDir(home, func(path string, d os.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		if raw, _ := io.ReadAll(f); strings.Contains(string(raw), "fixture-value") {
			t.Error("the key is in", path)
		}
		return nil
	})
	a.s.Close()
	b := launch(t, home, &app{secrets: a.secrets})
	if v := core.LoadSettings(); len(v.LLMs) != 1 || v.With(v.LLMs[0]).APIKey != "fixture-value" {
		t.Fatal("the key didn't come back")
	}
	// A phone that can't keep the key must not end up with half a service.
	b.mu.Lock()
	b.refuse = true
	b.mu.Unlock()
	m["key"], m["url"] = "other-value", "https://two.invalid/v1"
	b.call("modelNotice", core.F{"value": "llm", "llm": m}, &notice)
	m["consent"] = notice.Scope
	if _, c := b.send("llmSave", core.F{"llm": m}); b.wait(c, nil) == "" {
		t.Error("saved a service without its key")
	}
	if v := core.LoadSettings(); len(v.LLMs) != 1 {
		t.Error("services:", len(v.LLMs))
	}
}

func TestSessionStartsNoPrograms(t *testing.T) {
	launch(t, t.TempDir(), nil)
	if core.HasFFmpeg() || core.Locate("anything.wav") != "" || core.Programs {
		t.Error("looks for other programs")
	}
	files, err := filepath.Glob("../core/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") || filepath.Base(path) == "programs.go" {
			continue
		}
		if raw, _ := os.ReadFile(path); strings.Contains(string(raw), `"os/exec"`) {
			t.Error(filepath.Base(path), "starts programs without core.program")
		}
	}
}

func TestSessionBadRequests(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	for method, args := range map[string]string{"open": "{", "nothing": "{}", "detail": `{"id":"../x"}`, "addMedia": `{"value":"relative.m4a"}`} {
		c := make(chan string, 1)
		a.mu.Lock()
		a.next++
		id := a.next
		a.replies[id] = c
		a.mu.Unlock()
		a.s.Call(id, method, []byte(args))
		if a.wait(c, nil) == "" {
			t.Error(method, "accepted", args)
		}
	}
	if _, err := Open(Options{Home: t.TempDir()}, nil); err == nil {
		t.Error("opened a second library")
	}
}

func blockingChat(t *testing.T, entered, block chan struct{}) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-block:
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/v1"
}

func TestPickerSkipsCopiesAndProtectsOriginal(t *testing.T) {
	a := launch(t, t.TempDir(), &app{mediaOnly: true})
	d := t.TempDir()
	type receipt struct {
		ID    string
		Known bool
	}
	var first, next receipt
	for i, name := range []string{"one.wav", "two.wav", "one.wav"} {
		path := filepath.Join(d, name)
		body := make([]byte, 64044)
		if i == 2 {
			body[2100] = 8
		}
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		a.call("pickMedia", core.F{"value": path}, &next)
		if next.ID == "" || next.Known != (i == 1) || i == 1 && next.ID != first.ID || i == 2 && next.ID == first.ID {
			t.Fatal(i, next)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = next
		}
	}
	if len(core.AllRecs("")) != 2 {
		t.Fatal("duplicate queued")
	}
	a.reject("pickMedia", core.F{"value": "relative.m4a"})
}
func TestPasteUndoPreservesLaterChanges(t *testing.T) {
	a := launch(t, t.TempDir(), &app{mediaOnly: true})
	a.call("addWord", core.F{"value": "Alpha", "values": []string{"A"}}, nil)
	var preview struct{ Undo, Added, Updated int }
	paste := func() {
		a.call("importWords", core.F{"value": "Alpha = AA\nBeta = B\nBeta = BB", "enabled": true}, &preview)
	}
	paste()
	if preview.Added != 1 || preview.Updated != 2 || preview.Undo == 0 {
		t.Fatal(preview)
	}
	a.call("undoPaste", core.F{"index": preview.Undo}, nil)
	if v := core.Vocab(); len(v) != 1 || len(v[0].Heard) != 1 || v[0].Heard[0] != "A" {
		t.Fatal(v)
	}
	a.reject("undoPaste", core.F{"index": preview.Undo})
	paste()
	a.call("addWord", core.F{"value": "Beta", "values": []string{"BBB"}}, nil)
	a.reject("undoPaste", core.F{"index": preview.Undo})
	if len(core.HeardOwners("BBB", "")) != 1 || len(core.HeardOwners("AA", "")) != 1 {
		t.Fatal("partial undo")
	}
}

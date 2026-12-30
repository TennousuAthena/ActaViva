//go:build mobile || harmony

package mobile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"actaviva/internal/core"
)

func TestWaveProcessing(t *testing.T) {
	var asr, notes, asks, lists atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			lists.Add(1)
			io.WriteString(w, `{"data":[{"id":"whisper-1"},{"id":"fixture"}]}`)
		case "/v1/audio/transcriptions":
			if !strings.Contains(string(body), "RIFF") {
				t.Error("not PCM")
			}
			asr.Add(1)
			io.WriteString(w, `{"text":"Open tomorrow.","segments":[{"start":0.5,"end":1.9,"text":"Open tomorrow."}]}`)
		case "/v1/chat/completions":
			reply := `{"kind":"meeting","summary":"Tomorrow.","topics":[{"title":"Opening hours","points":[{"text":"Open tomorrow.","evidence":["L1"]}]}],"todos":[{"owner":"Me","text":"Open the library","evidence":["L1"]}]}`
			if strings.Contains(string(body), "Use only this recording") {
				asks.Add(1)
				reply = "Tomorrow [L1]"
			} else {
				notes.Add(1)
			}
			json.NewEncoder(w).Encode(core.F{"choices": []core.F{{"message": core.F{"role": "assistant", "content": reply}, "finish_reason": "stop"}}})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	a := launch(t, t.TempDir(), &app{wave: true})
	old := a.record()
	a.until(old, "ready")
	m := service{URL: server.URL + "/v1", Provider: "custom", Model: "fixture"}
	for _, kind := range []string{"asr", "llm"} {
		a.reject(kind+"Save", core.F{kind: m})
		a.reject(kind+"List", core.F{kind: service{Provider: "custom", URL: "http://outside.invalid/v1"}})
		a.call(kind+"List", core.F{kind: m}, nil)
		a.call(kind+"Save", core.F{kind: a.approve(kind, m)}, nil)
	}
	id := a.record()
	time.Sleep(100 * time.Millisecond)
	if lists.Load() != 2 || asr.Load() != 0 || notes.Load() != 0 || core.GetRec(id).Status != "queued" {
		t.Fatal("offline or consent violation")
	}
	a.call("network", core.F{"enabled": true}, nil)
	v := a.until(id, "ready")
	if len(v.Lines) != 1 || asr.Load() != 1 || notes.Load() != 1 || len(core.GetLines(old)) != 0 {
		t.Fatalf("unexpected processing %+v", v)
	}
	var answer core.Answer
	a.call("ask", core.F{"id": id, "value": "When?"}, &answer)
	if asks.Load() != 1 || answer.Refs["L1"].T == nil || *answer.Refs["L1"].T != 0.5 {
		t.Fatal(answer)
	}
	a.reject("editNote", core.F{"id": id, "note": "summary", "was": "stale", "value": "Later."})
	a.call("editNote", core.F{"id": id, "note": "summary", "was": "Tomorrow.", "value": "Later."}, nil)
	a.call("editNote", core.F{"id": id, "note": "point", "was": "Open tomorrow.", "value": "Open later."}, nil)
	updated := core.GetRec(id)
	if updated.Summary != "Later." || len(updated.Notes.Topics[0].Points[0].Ev) != 1 || len(core.AllTodos("all")) != 1 {
		t.Fatal("lost notes or evidence")
	}
	a.call("speaker", core.F{"id": id, "index": -1, "value": "嘉慧"}, nil)
	a.call("edit", core.F{"id": id, "index": 0, "was": v.Lines[0].Text, "value": "Open later."}, nil)
	a.call("undo", core.F{"id": id}, nil)
	a.reject("voiceAdd", core.F{"id": id, "value": "浩然"})
	a.call("voiceAdd", core.F{"id": id, "value": "浩然", "enabled": true}, nil)
	a.call("voiceDelete", core.F{"value": "浩然"}, nil)
	a.call("undoVoiceDelete", core.F{"value": "浩然"}, nil)
	t.Logf("models=%d transcribe=%d notes=%d ask=%d offline=0", lists.Load(), asr.Load(), notes.Load(), asks.Load())
}

func TestWaveUnconfirmedPost(t *testing.T) {
	a := launch(t, t.TempDir(), &app{wave: true})
	id := a.record()
	a.until(id, "ready")
	core.Queue.Stop()
	if err := core.UpdateRec(id, core.F{"status": "processing", "stage": "transcribe", "stages": map[string]string{"prepare": "done"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(core.RecDir(id), "pending-transcribe"), []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.Queue.Start(); err != nil {
		t.Fatal(err)
	}
	if v := a.until(id, "failed"); v.Item.Error == "" {
		t.Fatal("missing retry guidance")
	}
}

func TestWaveCatalogFailures(t *testing.T) {
	a := launch(t, t.TempDir(), &app{wave: true})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch strings.Split(r.URL.Path, "/")[1] {
		case "slow":
			<-r.Context().Done()
		case "401":
			w.WriteHeader(401)
		case "429":
			w.WriteHeader(429)
		default:
			io.WriteString(w, `{"data":[]}`)
		}
	}))
	defer server.Close()
	for _, route := range []string{"401", "429", "empty"} {
		a.reject("llmList", core.F{"llm": service{Provider: "custom", URL: server.URL + "/" + route}})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := modelAction(ctx, "llmList", request{LLM: service{Provider: "custom", URL: server.URL + "/slow"}}); err == nil || ctx.Err() == nil {
		t.Fatal("timeout")
	}
	server.Close()
	a.reject("llmList", core.F{"llm": service{Provider: "custom", URL: server.URL}})
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
	t.Log("401=1 429=1 empty=1 timeout=1 disconnected=0")
}

func TestWaveDoesNotRerouteOfflineAudio(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"text":"Open tomorrow.","segments":[{"start":0.5,"end":1.9,"text":"Open tomorrow."}]}`)
	}))
	defer server.Close()
	a := launch(t, t.TempDir(), &app{wave: true})
	save := func(path string) service {
		m := a.approve("asr", service{URL: server.URL + path, Provider: "custom", Model: "whisper-1"})
		a.call("asrSave", core.F{"asr": m}, nil)
		return m
	}
	first := save("/a")
	id := a.record()
	second := save("/b")
	a.call("network", core.F{"enabled": true}, nil)
	a.until(id, "failed")
	a.reject("requeue", core.F{"id": id, "value": "transcribe", "asr": first})
	if calls.Load() != 0 {
		t.Fatal("changed settings rerouted audio")
	}
	a.call("requeue", core.F{"id": id, "value": "transcribe", "asr": second}, nil)
	a.until(id, "ready")
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	t.Log("changed recipient=0 explicit retry=1")
}

func TestWaveFailedUploadRequiresExplicitRetry(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" {
			t.Error(r.Method)
		}
		switch strings.Split(r.URL.Path, "/")[1] {
		case "401":
			w.WriteHeader(401)
		case "429":
			w.WriteHeader(429)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer server.Close()
	a := launch(t, t.TempDir(), &app{wave: true})
	a.call("network", core.F{"enabled": true}, nil)
	for _, code := range []string{"401", "429"} {
		service := a.approve("asr", service{Provider: "custom", URL: server.URL + "/" + code, Model: "whisper-1"})
		a.call("asrSave", core.F{"asr": service}, nil)
		before := calls.Load()
		result := a.until(a.record(), "failed")
		if calls.Load() != before+1 || result.Item.Stage != "transcribe" || result.Item.Error == "" || result.Audio == "" {
			t.Fatalf("%s: requests=%d error=%s", code, calls.Load()-before, result.Item.Error)
		}
		t.Logf("ASR %s=1 retained WAV", code)
	}
}

func TestWaveSegmentsResume(t *testing.T) {
	var count atomic.Int32
	received, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if count.Add(1) == 1 {
			close(received)
			select {
			case <-release:
			case <-time.After(8 * time.Second):
			}
		}
		io.WriteString(w, `{"text":"Library","segments":[{"start":1,"end":2,"text":"Library"}]}`)
	}))
	defer server.Close()
	a := launch(t, t.TempDir(), &app{wave: true, jobs: true})
	a.call("network", core.F{"enabled": true}, nil)
	v := service{URL: server.URL + "/v1", Provider: "custom", Model: "fixture"}
	a.call("asrSave", core.F{"asr": a.approve("asr", v)}, nil)
	var dir, id string
	a.call("start", core.F{"mic": true}, &dir)
	data := make([]byte, 32000*121)
	for i := 1; i < len(data); i += 2 {
		data[i] = 24
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), data, 0600); err != nil {
		t.Fatal(err)
	}
	a.call("finish", core.F{"value": dir}, &id)
	grant := func(on bool) {
		a.call("grantWork", core.F{"id": id, "value": "upload", "enabled": on, "was": "timeout"}, nil)
	}
	var plan []core.F
	a.call("jobPlan", nil, &plan)
	if len(plan) != 1 || plan[0]["work"] != "upload" || count.Load() != 0 {
		t.Fatal(plan)
	}
	grant(true)
	select {
	case <-received:
	case <-time.After(10 * time.Second):
		t.Fatal(core.GetRec(id).Error)
	}
	grant(false)
	close(release)
	if before := a.until(id, "queued"); before.Item.Error == "" || count.Load() != 1 {
		t.Fatal(before, count.Load())
	}
	core.Queue.Stop()
	// Simulate process loss between committing a reply and unlinking its marker.
	if err := os.WriteFile(filepath.Join(core.RecDir(id), "pending-transcribe"), []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.Queue.Start(); err != nil {
		t.Fatal(err)
	}
	grant(true)
	if after := a.until(id, "ready"); len(after.Lines) != 3 || count.Load() != 3 {
		t.Fatal(after, count.Load())
	}
}

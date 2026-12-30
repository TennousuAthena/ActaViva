//go:build harmony || mobile

package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"actaviva/internal/core"
)

func (a *app) approve(kind string, m service) service {
	a.t.Helper()
	var n core.ModelNotice
	a.call("modelNotice", core.F{"value": kind, kind: m}, &n)
	if n.Scope == "" {
		a.t.Fatal("missing scope")
	}
	m.Consent = n.Scope
	return m
}

func (a *app) reject(method string, args core.F) {
	a.t.Helper()
	_, ch := a.send(method, args)
	if a.wait(ch, nil) == "" {
		a.t.Fatal("accepted", method)
	}
}

func TestPageRecordingToCitation(t *testing.T) {
	a := launch(t, t.TempDir(), &app{mediaOnly: true})
	a.call("recordingLanguage", core.F{"value": "Cantonese"}, nil)
	id := a.record()
	a.until(id, "ready")
	if core.GetRec(id).Language != "Cantonese" {
		t.Fatal("new recording ignored the language setting")
	}
	var uploads, calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			uploads.Add(1)
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			defer f.Close()
			raw, _ := io.ReadAll(f)
			if len(raw) < 64000 || string(raw[:4]) != "RIFF" {
				t.Error("missing audio")
			}
			io.WriteString(w, `{"text":"Send the invitations tomorrow.","segments":[{"start":0.6,"end":1.8,"text":"Send the invitations tomorrow."}]}`)
		case "/v1/chat/completions":
			var q struct{ Messages []struct{ Content string } }
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Messages) < 2 {
				t.Error("no prompt")
				w.WriteHeader(400)
				return
			}
			prompt := q.Messages[0].Content
			answer := `{"kind":"meeting","title":"Invitations","summary":"Invitations go out tomorrow.","todos":[{"owner":"Me","text":"Send the invitations","due":"tomorrow (2026-12-30)","evidence":["L1"]}],"topics":[{"title":"Invitations","summary":"Send invitations","evidence":["L1"],"points":[{"text":"Send invitations","evidence":["L1"]}]}]}`
			switch {
			case strings.Contains(prompt, "Library catalog"):
				answer = `{"recordings":[{"id":"R1","why":"Invitations"}],"keywords":["invitations"]}`
			case strings.Contains(prompt, "You help the user think"):
				answer = "## Timing\n- **Tomorrow** [L1]"
			case strings.Contains(prompt, "Use only this recording"):
				if strings.Contains(prompt, "Other private recording") || !strings.Contains(prompt, "Send the invitations tomorrow.") {
					t.Error("wrong scope")
				}
				if !strings.Contains(q.Messages[len(q.Messages)-1].Content, "Last question") {
					t.Error("no follow-up context")
				}
				answer = "Tomorrow [L1]"
			case strings.Contains(prompt, "## R1"):
				answer = "Tomorrow [R1 L1]"
			}
			json.NewEncoder(w).Encode(core.F{"choices": []core.F{{"message": core.F{"role": "assistant", "content": answer}, "finish_reason": "stop"}}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	m := service{Provider: "custom", URL: srv.URL + "/v1", Model: "fixture"}
	a.reject("asrSave", core.F{"asr": m})
	a.reject("llmSave", core.F{"llm": m})
	asr := a.approve("asr", m)
	a.call("asrSave", core.F{"asr": asr, "disableSystem": true}, nil)
	a.call("llmSave", core.F{"llm": a.approve("llm", m)}, nil)
	a.call("recordingLanguage", core.F{"value": "English"}, nil)
	var shelf struct {
		AudioOnly []string
		Todos     []core.TodoRow
	}
	a.call("open", nil, &shelf)
	if len(shelf.AudioOnly) != 1 || shelf.AudioOnly[0] != id {
		t.Fatal("waiting list", shelf.AudioOnly)
	}
	a.reject("processAudio", core.F{"values": shelf.AudioOnly, "value": "stale"})
	if calls.Load() != 0 || core.GetRec(id).Status != "ready" {
		t.Fatal("sent before explicit confirmation")
	}
	a.call("processAudio", core.F{"values": shelf.AudioOnly, "value": asr.Consent}, nil)
	v := a.until(id, "ready")
	a.call("open", nil, &shelf)
	if core.GetRec(id).Language != "English" || len(v.Lines) != 1 || uploads.Load() != 1 || len(shelf.Todos) != 1 || len(shelf.AudioOnly) != 0 {
		t.Fatalf("%+v %+v uploads=%d, calls=%d", v, shelf, uploads.Load(), calls.Load())
	}
	todo := shelf.Todos[0]
	if todo.T == nil || *todo.T != v.Lines[0].Start || todo.RecID != id || todo.Title != "Invitations" {
		t.Fatalf("bad todo: %+v", todo)
	}
	for _, status := range []string{"done", "dismissed", "open"} {
		a.call("todo", core.F{"index": todo.ID, "value": status}, nil)
		got := core.AllTodos("all")
		if status == "dismissed" && len(got) != 0 || status != "dismissed" && (len(got) != 1 || got[0].Status != status) {
			t.Fatal(status, got)
		}
	}
	for _, kind := range []string{"sprout", "critique", "interrogate", "polish"} {
		var insight core.Insight
		a.call("insight", core.F{"id": id, "value": kind}, &insight)
		if insight.Kind != kind || insight.Refs["L1"].T == nil || !strings.Contains(insight.Content, "**Tomorrow**") {
			t.Fatal("insight", insight)
		}
		a.call("dropInsight", core.F{"id": id, "index": insight.ID}, nil)
		if len(core.InsightsOf(id)) > 0 {
			t.Fatal("delete insight")
		}
	}
	var answer core.Answer
	a.call("askLibrary", core.F{"value": "When?"}, &answer)
	ref := answer.Refs["R1:L1"]
	if ref.RecID != id || ref.T == nil || *ref.T != *todo.T || ref.Text != v.Lines[0].Text {
		t.Fatalf("bad citation %+v", answer)
	}
	if _, err := core.ImportLines(core.F{"title": "Other private recording", "duration": 1, "status": "ready"}, []core.Line{{Text: "Other private recording", End: 1}}); err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	a.reject("ask", core.F{"value": "When?"})
	a.reject("ask", core.F{"value": "When?", "id": "missing"})
	a.call("ask", core.F{"id": id, "value": "When?", "history": []core.Turn{{Role: "user", Text: "Last question"}}}, &answer)
	if calls.Load() != before+1 || answer.Refs["L1"].T == nil || *answer.Refs["L1"].T != *todo.T {
		t.Fatal("scope or citation changed")
	}
}

func TestPageConnectionErrors(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		switch strings.Split(r.URL.Path, "/")[1] {
		case "unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
		case "empty":
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""}}]}`)
		case "slow":
			<-r.Context().Done()
		case "models":
			io.WriteString(w, `{"data":[{"id":"whisper-1"},{"id":"fixture"}]}`)
		}
	}))
	defer srv.Close()
	m := service{Provider: "custom", URL: srv.URL, Model: "fixture"}
	var notice core.ModelNotice
	a.call("modelNotice", core.F{"llm": service{Provider: "custom", URL: "http://192.168.0.2:8000/v1", Model: "fixture"}}, &notice)
	if !notice.Reach.Plain || notice.Reach.Where != "device" {
		t.Fatal("no LAN warning")
	}
	for _, op := range []string{"asrList", "llmList"} {
		var models []core.ModelInfo
		a.call(op, core.F{op[:3]: m}, &models)
		if len(models) == 0 {
			t.Fatal("empty model list", op)
		}
	}
	for _, route := range []string{"unauthorized", "empty"} {
		m.URL = srv.URL + "/" + route
		a.reject("llmTest", core.F{"llm": m})
	}
	m.URL = srv.URL + "/slow"
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := modelAction(ctx, "llmTest", request{LLM: m})
	if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("timeout ignored", err)
	}
	srv.Close()
	a.reject("llmTest", core.F{"llm": m})
}

func TestPagePreferences(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	a.call("owner", core.F{"value": "嘉慧", "values": []string{"小慧"}}, nil)
	if s := core.LoadSettings(); s.OwnerName != "嘉慧" || len(s.OwnerAliases) != 1 {
		t.Fatal("profile missing")
	}
	id, err := core.ImportLines(core.F{"title": "Reading", "duration": 2, "status": "ready"}, []core.Line{{End: 1, Text: "浩燃明天过来。"}})
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Removed     core.VocabEntry
		Words       []core.VocabEntry
		Corrections []int64
		Kinds       []core.KindInfo
		Tags        []core.TagInfo
	}
	a.call("addWord", core.F{"value": "浩然", "values": []string{"浩燃"}}, &c)
	a.call("updateWord", core.F{"value": "浩然", "was": "浩然", "word": c.Words[0], "values": []string{"浩燃"}, "note": "名字"}, &c)
	a.call("applyWord", core.F{"value": "浩然"}, &c)
	if len(c.Corrections) != 1 || !strings.Contains(core.GetLines(id)[0].Text, "浩然") {
		t.Fatal("correction not applied")
	}
	a.call("undoWords", core.F{"corrections": c.Corrections}, nil)
	if !strings.Contains(core.GetLines(id)[0].Text, "浩燃") {
		t.Fatal("word undo failed")
	}
	a.call("dropWord", core.F{"value": "浩然"}, &c)
	if len(c.Words) != 0 || c.Removed.Note != "名字" {
		t.Fatal("lost word metadata")
	}
	a.call("restoreWord", core.F{"word": c.Removed}, &c)
	if len(c.Words) != 1 || c.Words[0].Note != "名字" {
		t.Fatal("word not restored")
	}
	var preview core.VocabImport
	a.call("importWords", core.F{"value": "嘉慧 = 佳惠"}, &preview)
	if preview.Added != 1 || len(core.Vocab()) != 1 {
		t.Fatal("preview changed word list")
	}
	a.call("importWords", core.F{"value": "嘉慧 = 佳惠", "enabled": true}, &preview)
	if len(core.Vocab()) != 2 {
		t.Fatal("import failed")
	}
	a.call("addKind", core.F{"id": "other", "value": "读书会", "was": "摘要", "color": "pink", "icon": "heart"}, &c)
	kind := c.Kinds[len(c.Kinds)-1].ID
	a.call("moveKind", core.F{"id": kind, "index": -1}, &c)
	if c.Kinds[len(c.Kinds)-2].ID != kind {
		t.Fatal("not moved")
	}
	a.call("updateKind", core.F{"id": kind, "value": "读书", "folder": "meeting", "icon": "book", "color": "blue"}, nil)
	a.call("classify", core.F{"id": id, "value": kind}, nil)
	a.call("dropKind", core.F{"id": kind, "value": "other"}, nil)
	if core.GetRec(id).Kind != "other" {
		t.Fatal("lost recording type")
	}
	a.call("addTag", core.F{"id": id, "value": "现场"}, nil)
	a.call("renameTag", core.F{"was": "现场", "value": "线下"}, nil)
	a.call("tagColor", core.F{"id": "线下", "value": "teal"}, &c)
	if len(c.Tags) != 1 || c.Tags[0].Color != "teal" || c.Tags[0].Count != 1 {
		t.Fatal("wrong tag")
	}
	a.call("dropTag", core.F{"value": "线下"}, &c)
	if len(c.Tags) != 0 || len(core.GetRec(id).Tags) != 0 {
		t.Fatal("tag retained")
	}
}

func TestPageSameHostDifferentTenant(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("old key sent to new tenant")
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`)
	}))
	defer server.Close()
	m := service{Provider: "custom", URL: server.URL + "/first", Model: "fixture", Key: "synthetic-test-value"}
	var c struct {
		Services []service
		Backup   bool
	}
	a.call("llmSave", core.F{"llm": a.approve("llm", m)}, &c)
	m = c.Services[0]
	if c.Backup || !m.Saved || m.Key != "" {
		t.Fatal("bad defaults or exposed key")
	}
	m.URL = server.URL + "/next"
	a.reject("llmSave", core.F{"llm": m})
	a.call("llmTest", core.F{"llm": m}, nil)
	a.call("llmSave", core.F{"llm": a.approve("llm", m)}, &c)
	if c.Services[0].Saved || core.LoadSettings().LLM.APIKey != "" {
		t.Fatal("different tenant inherited the key")
	}
}

func TestPageStopAndRetry(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	id, err := core.ImportLines(core.F{"title": "Opening time", "duration": 4, "status": "ready"}, []core.Line{{Text: "Open at nine", Start: 2, End: 4}})
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 1)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if calls.Add(1) <= 2 {
			entered <- struct{}{}
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
				t.Error("HTTP request survived cancellation")
			}
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"At nine [L1]"}}]}`)
	}))
	defer server.Close()
	m := a.approve("llm", service{Provider: "custom", URL: server.URL + "/v1", Model: "fixture"})
	a.call("llmSave", core.F{"llm": m}, nil)
	q := core.F{"id": id, "value": "When?", "llm": m}
	for _, method := range []string{"llmTest", "ask"} {
		call, reply := a.send(method, q)
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("did not contact fixture")
		}
		a.s.Cancel(call)
		if a.wait(reply, nil) == "" {
			t.Fatal("ignored cancellation", method)
		}
	}
	var answer core.Answer
	a.call("ask", q, &answer)
	if calls.Load() != 3 || answer.Refs["L1"].T == nil || *answer.Refs["L1"].T != 2 {
		t.Fatal("retry lost the original scope or citation")
	}
}

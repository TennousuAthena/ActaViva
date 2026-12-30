//go:build harmony || mobile

package mobile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"actaviva/internal/core"
)

func TestNamedSamples(t *testing.T) {
	a := launch(t, t.TempDir(), nil)
	var dir, id string
	a.call("start", core.F{"mic": true}, &dir)
	pcm := make([]byte, 32000*50)
	for i := range pcm {
		pcm[i] = byte(i)
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
		t.Fatal(err)
	}
	a.call("finish", core.F{"value": dir, "enabled": true, "turns": []core.LiveLine{{End: 24, Name: "嘉慧", Text: "Discuss the schedule"}, {Index: 1, Start: 25, End: 49, Speaker: 1, Name: "浩然", Text: "Friday"}}}, &id)
	a.until(id, "ready")
	a.reject("enroll", core.F{"id": id, "value": "嘉慧"})
	if len(core.VoiceIDs()) > 0 || a.count("speech.embed") != 0 {
		t.Fatal("no consent")
	}
	for i, name := range []string{"嘉慧", "浩然"} {
		a.call("enroll", core.F{"id": id, "index": i, "enabled": true, "value": name}, nil)
	}
	var view struct {
		Available bool
		People    []core.Person
		Samples   map[string][]struct{ Path string }
	}
	a.call("people", nil, &view)
	vid := core.VoiceOf("嘉慧")
	if !view.Available || len(view.Samples) != 2 || len(view.Samples[vid]) != 1 {
		t.Fatalf("unexpected samples: %+v", view)
	}
	path := view.Samples[vid][0].Path
	if st, err := os.Stat(path); err != nil || st.Size() < 32000 {
		t.Fatal("sample missing", err)
	}
	a.reject("forgetVoice", core.F{"was": "浩然", "value": vid})
	var token string
	a.call("forgetVoice", core.F{"was": "嘉慧", "value": vid}, &token)
	if core.VoiceOf("嘉慧") != "" || core.GetRec(id).Speakers["0"] != "嘉慧" {
		t.Fatal("removal changed name")
	}
	a.call("restoreVoice", core.F{"value": token}, nil)
	if core.VoiceOf("嘉慧") != vid {
		t.Fatal("restore")
	}
	a.reject("mergePeople", core.F{"was": "嘉慧", "value": "浩然"})
	a.call("mergePeople", core.F{"was": "嘉慧", "value": "浩然", "enabled": true}, nil)
	if len(core.VoiceIDs()) != 1 || len(core.Samples(core.VoiceOf("浩然"))) != 2 {
		t.Fatal("merged samples")
	}
}

func TestEditingAndMarkdown(t *testing.T) {
	a := launch(t, t.TempDir(), &app{mediaOnly: true})
	id, err := core.ImportLines(core.F{"title": "Words", "duration": 10, "status": "ready", "notes": core.Notes{Summary: "Summary"}}, []core.Line{{Text: "Opening", End: 4}, {Text: "Friday", Speaker: 1, Start: 5, End: 10}})
	if err != nil {
		t.Fatal(err)
	}
	a.reject("enroll", core.F{"id": id, "value": "嘉慧", "enabled": true})
	a.call("speaker", core.F{"id": id, "value": "嘉慧"}, nil)
	if core.GetRec(id).Speakers["0"] != "嘉慧" {
		t.Fatal("rename")
	}
	var notes, full string
	a.call("copyNotes", core.F{"id": id}, &notes)
	a.call("export", core.F{"id": id}, &full)
	if !strings.Contains(notes, "Summary") || strings.Contains(notes, "Friday") || strings.HasPrefix(notes, "---") || !strings.Contains(full, "Friday") {
		t.Fatal(notes, full)
	}
	if err := core.UpdateRec(id, core.F{"status": "processing"}); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"speaker", "edit", "undo"} {
		a.reject(method, core.F{"id": id, "value": "浩然", "was": "Opening"})
	}
}

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Use a separate queue for each run, just as a CLI invocation does.
func runBatch(t *testing.T) []*Recording {
	t.Helper()
	p := &Pipeline{wake: make(chan struct{}, 8)}
	if err := p.StartBatch(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	deadline := time.After(12 * time.Second)
	for len(AllRecs("WHERE status IN ('queued','processing')")) > 0 {
		select {
		case <-deadline:
			t.Fatal("queue did not finish")
		case <-time.After(10 * time.Millisecond):
		}
	}
	failed, err := p.BatchFailures()
	if err != nil {
		t.Fatal(err)
	}
	return failed
}

func TestTranscriptOnlyAndNotesFailure(t *testing.T) {
	library(t)
	t.Setenv("ACTAVIVA_NO_FFMPEG", "1")
	path := filepath.Join(t.TempDir(), "meeting.json")
	if err := os.WriteFile(path, []byte(`{"engine":"demo","segments":[{"start":1.5,"end":6.5,"text":"We should check the minutes before Friday."}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := AddTranscript(path, "")
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	if err = Requeue(id, "transcribe"); err == nil {
		t.Fatal("the JSON source was accepted as audio")
	}
	if err = Requeue(id, "bogus"); err == nil {
		t.Fatal("unknown stage accepted")
	}
	if failed := runBatch(t); len(failed) > 0 {
		t.Fatal(failed[0].Error)
	}
	r := GetRec(id)
	if r.Status != "ready" || r.Stages["prepare"] != "skipped" || r.NotesStatus != "none" || r.AudioFile != "" || recordingAudio(r) != "" || len(GetLines(id)) != 1 || r.Duration != 6.5 {
		t.Fatalf("%+v", r)
	}
	if dup, err := AddTranscript(path, ""); dup != "" || err != nil {
		t.Fatal(dup, err)
	}
	// A transcript from a previous version that still needs prepare.
	if state, err := stagePrepare(t.Context(), r, nil); err != nil || state != "skipped" {
		t.Fatal(state, err)
	}
	bad := newFakeLLM(t, 401, "")
	if err := SaveSettings(services(custom("notes", bad.URL, "invalid"))); err != nil {
		t.Fatal(err)
	}
	if err = Requeue(id, "notes"); err != nil {
		t.Fatal(err)
	}
	failed := runBatch(t)
	if len(failed) != 1 || failed[0].ID != id || failed[0].NotesStatus != "failed" || failed[0].Status != "ready" || failed[0].Error == "" {
		t.Fatalf("failure missing: %+v", GetRec(id))
	}
	if len(runBatch(t)) != 0 {
		t.Error("old error counted in empty batch")
	}
}

func TestBatchScansBeforeEmptyQueue(t *testing.T) {
	library(t)
	if !HasFFmpeg() {
		t.Skip("needs FFmpeg for a media import")
	}
	f := &fakeASR{answer: func(n int, r asrRequest) (int, string) { return 200, `{"text":"A sample."}` }}
	folder := t.TempDir()
	s := defaults()
	s.Watch.Folders = []string{folder}
	s.ASR = ASRSettings{Provider: "custom", BaseURL: f.start(t) + "/v1", Model: "whisper-1"}
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-time.Minute)
	for _, name := range []string{"ready.wav", "new.wav"} {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, testSpeech, 0o600); err != nil {
			t.Fatal(err)
		}
		if name == "ready.wav" {
			if err := os.Chtimes(path, when, when); err != nil {
				t.Fatal(err)
			}
		}
	}
	if failures := runBatch(t); len(failures) != 0 {
		t.Fatal(failures[0].Error)
	}
	recs := AllRecs("")
	if len(recs) != 1 || recs[0].SourceName != "ready.wav" || recs[0].Status != "ready" {
		t.Fatal(recs)
	}
	if len(runBatch(t)) != 0 || len(AllRecs("")) != 1 {
		t.Fatal("duplicate import")
	}
}

func TestBatchUnreadableFolder(t *testing.T) {
	library(t)
	s := defaults()
	s.Watch.Folders = []string{filepath.Join(t.TempDir(), "missing")}
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{wake: make(chan struct{}, 8)}
	if err := p.StartBatch(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	if _, err := p.BatchFailures(); err == nil {
		t.Fatal("unreadable watch folder was reported as an empty queue")
	}
}

func TestBatchExport(t *testing.T) {
	library(t)
	old := t.TempDir()
	if _, err := UpdateSettings(func(s *Settings) { s.Export.Folder = old }); err != nil {
		t.Fatal(err)
	}
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := ExportAll(notDir); err == nil || n != 0 || LoadSettings().Export.Folder != old {
		t.Fatal(n, err)
	}
	for _, name := range []string{"one", "two"} {
		if _, err := InsertRec(F{"id": name, "title": name, "status": "ready", "recorded_at": "2026-04-01T09:15:00+08:00"}); err != nil {
			t.Fatal(err)
		}
	}
	folder := t.TempDir()
	if _, err := WriteFolder("one"); err != nil {
		t.Fatal(err)
	}
	first := exportIndex(old)["one"]
	block := filepath.Join(folder, strings.Replace(first, "one.md", "two.md", 1))
	if err := os.Mkdir(block, 0o755); err != nil {
		t.Fatal(err)
	}
	n, err := ExportAll(folder)
	if n != 1 || err == nil || !strings.Contains(err.Error(), "1 条失败") || LoadSettings().Export.Folder != old || exportIndex(old)["one"] != first {
		t.Fatalf("partial %d %v", n, err)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if n, err := ExportAll(folder); err != nil || n != 2 || LoadSettings().Export.Folder != folder {
		t.Fatal(n, err)
	}
	files, err := os.ReadDir(folder)
	if err != nil || len(files) != 2 {
		t.Fatalf("leftovers %v: %v", files, err)
	}
}

// The old desktop's single-instance ID differs. Its library lock still
// excludes both kinds of worker even when two applications are running.
func TestOldDesktopOwnsQueue(t *testing.T) {
	library(t)
	old, err := os.OpenFile(filepath.Join(Home, ".pipeline.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := tryLock(old); err != nil {
		t.Fatal(err)
	}
	p := &Pipeline{wake: make(chan struct{}, 8)}
	defer p.Stop()
	if p.Start() == nil || p.StartBatch() == nil {
		t.Fatal("another application owns the queue")
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
}

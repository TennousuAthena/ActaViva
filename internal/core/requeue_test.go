package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRequeueImportedTranscript(t *testing.T) {
	library(t)
	id, err := InsertRec(F{"title": "Imported", "status": "ready", "stages": F{"prepare": "imported", "transcribe": "imported", "merge": "imported", "notes": "done"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = Requeue(id, "transcribe"); err == nil {
		t.Fatal("queued a transcript with no audio")
	}
	if err = os.MkdirAll(RecDir(id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(RecDir(id), "audio.m4a"), []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = Requeue(id, "transcribe"); err != nil {
		t.Fatal(err)
	}
	rec := GetRec(id)
	if rec.Status != "queued" || NextStage(rec) != "transcribe" || rec.Stages["merge"] != "" || rec.Stages["notes"] != "" {
		t.Fatalf("queued state %s, stages %v", rec.Status, rec.Stages)
	}
}

func TestRequeueRefusesUnknownStage(t *testing.T) {
	library(t)
	id, err := InsertRec(F{"title": "Meeting", "status": "ready", "stages": F{"notes": "done"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = Requeue(id, "bogus"); err == nil {
		t.Fatal("queued from a stage that doesn't exist")
	}
	if rec := GetRec(id); rec.Status != "ready" {
		t.Fatalf("status %s", rec.Status)
	}
}

// A transcript imported without its recording is kept by the JSON's path,
// which must not be decoded as sound.
func TestPrepareSkipsTranscriptWithoutAudio(t *testing.T) {
	library(t)
	src := filepath.Join(t.TempDir(), "meeting.json")
	if err := os.WriteFile(src, []byte(`{"engine":"x","segments":[{"start":0,"end":1,"text":"你好"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := AddTranscript(src, "")
	if err != nil || id == "" {
		t.Fatalf("import: %q, %v", id, err)
	}
	state, err := stagePrepare(t.Context(), GetRec(id), func(float64) {})
	if err != nil || state != "skipped" {
		t.Fatalf("prepare: %q, %v", state, err)
	}
	empty := filepath.Join(t.TempDir(), "empty.json")
	if err := os.WriteFile(empty, []byte(`{"engine":"x","segments":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := AddTranscript(empty, ""); err == nil {
		t.Fatalf("imported an empty transcript as %q", id)
	}
}

func TestSavedKeyStaysWithItsAddress(t *testing.T) {
	s := Settings{Keys: map[string]string{"openai": "ko"}}
	s.ASR = ASRSettings{Provider: "custom", BaseURL: "https://a.example/v1", APIKey: "ka"}
	for _, c := range []struct{ provider, base, want string }{
		{"custom", "https://a.example/v2", "ka"},
		{"custom", "https://elsewhere.example/v1", ""},
		{"custom", "", ""},
		{"openai", "", "ko"},
		{"openai", "https://proxy.example/v1", ""},
	} {
		if got := s.SavedKey(c.provider, c.base); got != c.want {
			t.Errorf("%s %s: %q, not %q", c.provider, c.base, got, c.want)
		}
	}
}

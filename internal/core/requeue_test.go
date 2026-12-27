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

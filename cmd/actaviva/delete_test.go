package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"actaviva/internal/core"
)

func TestDeleteCancelAndConfirm(t *testing.T) {
	oldHome, oldVP := core.Home, core.VoiceprintDir
	core.Home = t.TempDir()
	core.VoiceprintDir = filepath.Join(core.Home, "voiceprints")
	t.Cleanup(func() {
		core.Close()
		core.Home, core.VoiceprintDir = oldHome, oldVP
	})
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}

	id, err := core.AddSample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(core.RecDir(id), "audio.wav")
	if _, err := os.Stat(audioPath); err != nil {
		t.Fatalf("expected sample audio file: %v", err)
	}
	origLines := len(core.GetLines(id))
	origTodos := len((Library{}).Todos("open"))
	if origLines == 0 || origTodos == 0 {
		t.Fatalf("expected sample lines (%d) and todos (%d)", origLines, origTodos)
	}
	if res := (Library{}).Search("报名表单"); len(res.Recordings) != 1 {
		t.Fatalf("expected sample searchable before delete: %+v", res.Recordings)
	}

	origConfirm := confirmDelete
	t.Cleanup(func() { confirmDelete = origConfirm })

	// 1. Cancel must leave recording, lines, todos, audio, and search hits intact.
	confirmDelete = func(context.Context, string) (bool, error) { return false, nil }
	deleted, err := (Library{}).Delete(context.Background(), id)
	if err != nil || deleted {
		t.Fatalf("cancel delete: deleted=%v err=%v", deleted, err)
	}
	if core.GetRec(id) == nil || len(core.GetLines(id)) != origLines {
		t.Fatalf("cancel removed recording or lines")
	}
	if todos := (Library{}).Todos("open"); len(todos) != origTodos {
		t.Fatalf("cancel changed todos: got %d want %d", len(todos), origTodos)
	}
	if _, err := os.Stat(audioPath); err != nil {
		t.Fatalf("cancel removed audio: %v", err)
	}
	if res := (Library{}).Search("报名表单"); len(res.Recordings) != 1 {
		t.Fatalf("cancel changed search results: %+v", res.Recordings)
	}

	// 2. Confirm must remove recording, lines, todos, audio directory, and search hits.
	confirmDelete = func(context.Context, string) (bool, error) { return true, nil }
	deleted, err = (Library{}).Delete(context.Background(), id)
	if err != nil || !deleted {
		t.Fatalf("confirm delete: deleted=%v err=%v", deleted, err)
	}
	if core.GetRec(id) != nil {
		t.Fatalf("recording still exists after confirm delete")
	}
	if lines := core.GetLines(id); len(lines) != 0 {
		t.Fatalf("lines remain after confirm delete: %+v", lines)
	}
	if todos := (Library{}).Todos("all"); len(todos) != 0 {
		t.Fatalf("todos remain after confirm delete: %+v", todos)
	}
	if _, err := os.Stat(core.RecDir(id)); !os.IsNotExist(err) {
		t.Fatalf("recording directory still exists: %v", err)
	}
	if res := (Library{}).Search("报名表单"); len(res.Recordings) != 0 {
		t.Fatalf("search still returns deleted recording: %+v", res.Recordings)
	}
}

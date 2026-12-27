package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareExportFolder(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "export")
	if _, err := PrepareExportFolder(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareExportFolder(folder); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "recording.wav")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareExportFolder(path); err == nil {
		t.Fatal("accepted a file as an export folder")
	}
}

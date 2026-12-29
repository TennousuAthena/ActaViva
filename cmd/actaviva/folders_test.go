package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateFolder(t *testing.T) {
	config := t.TempDir()
	old := filepath.Join(config, previousID)
	ancient := filepath.Join(config, "记得")
	current := filepath.Join(config, desktopID)
	library := filepath.Join(config, "ActaViva")
	put := func(dir, name, value string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := func(dir, name, value string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != value {
			t.Fatalf("%s/%s: %q, %v", dir, name, data, err)
		}
	}
	put(library, "actaviva.db", "untouched")
	put(ancient, "locale", "en")
	put(ancient, "nested/first", "one")
	put(old, "locale", "zh-Hant")
	put(old, "window-state.json", "old")
	put(old, "nested/second", "two")
	if stateFolder(config, false, false) != current || stateFolder(config, true, true) != current+".dev" {
		t.Fatal("wrong state directory")
	}
	want(old, "locale", "zh-Hant")
	want(ancient, "nested/first", "one")
	put(current, "window-state.json", "new")
	put(current, "nested/third", "three")
	if err := os.Link(filepath.Join(old, "locale"), filepath.Join(current, "locale")); err != nil {
		t.Fatal(err)
	}
	stateFolder(config, true, false)
	if _, err := os.Lstat(filepath.Join(old, "locale")); !os.IsNotExist(err) {
		t.Fatal("interrupted link not cleaned up")
	}
	// The old GUI runs again. New state wins, both conflicting copies stay.
	put(old, "locale", "zh-Hans")
	put(old, "recent-documents.json", "later")
	stateFolder(config, true, false)
	stateFolder(config, true, false)
	want(old, "locale", "zh-Hans")
	want(ancient, "locale", "en")
	want(current, "locale", "zh-Hant")
	want(current, "nested/first", "one")
	want(current, "nested/second", "two")
	want(current, "nested/third", "three")
	want(current, "window-state.json", "new")
	want(old, "window-state.json", "old")
	want(current, "recent-documents.json", "later")
	want(library, "actaviva.db", "untouched")
}

func TestStateSkipsLinks(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "old"), filepath.Join(root, "new")
	library := t.TempDir()
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "state"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(library, target); err != nil {
		t.Skip(err)
	}
	moveMissing(source, target)
	if _, err := os.Stat(filepath.Join(library, "state")); !os.IsNotExist(err) {
		t.Fatal("followed destination link")
	}
	moveMissing(target, filepath.Join(root, "other"))
	if _, err := os.Lstat(filepath.Join(root, "other")); !os.IsNotExist(err) {
		t.Fatal("followed source link")
	}
}

func TestAncientStateAndAutostart(t *testing.T) {
	for _, dir := range []string{"记得", previousID} {
		config := t.TempDir()
		old := filepath.Join(config, dir)
		if err := os.Mkdir(old, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(old, "window-state.json"), []byte("unique"), 0o600); err != nil {
			t.Fatal(err)
		}
		state := stateFolder(config, true, false)
		got, err := os.ReadFile(filepath.Join(state, "window-state.json"))
		if err != nil || string(got) != "unique" {
			t.Fatalf("%s: %q %v", dir, got, err)
		}
		if _, err := os.Lstat(old); !os.IsNotExist(err) {
			t.Fatalf("old directory still present: %v", err)
		}
	}
	config := t.TempDir()
	before, after := filepath.Join(config, previousID+".desktop"), filepath.Join(config, desktopID+".desktop")
	const disabled = "[Desktop Entry]\nHidden=true\nX-GNOME-Autostart-enabled=false\n"
	if err := os.WriteFile(before, []byte(disabled), 0o600); err != nil {
		t.Fatal(err)
	}
	moveMissing(before, after)
	if got, err := os.ReadFile(after); err != nil || string(got) != disabled {
		t.Fatal("lost disabled startup state")
	}
}

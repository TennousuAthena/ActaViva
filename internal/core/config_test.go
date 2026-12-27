package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMoveLibrary(t *testing.T) {
	base := t.TempDir()
	from, to := filepath.Join(base, "Jide"), filepath.Join(base, "ActaViva")
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	write(filepath.Join(from, "jide.db"), "db")
	write(filepath.Join(from, "jide.db-wal"), "wal")
	write(filepath.Join(from, "settings.json"), "{}")
	write(filepath.Join(from, "recordings", "r1", "audio.m4a"), "audio")

	if err := MoveLibrary(from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatalf("the old folder is still there: %v", err)
	}
	for name, want := range map[string]string{
		"actaviva.db": "db", "actaviva.db-wal": "wal", "settings.json": "{}", "recordings/r1/audio.m4a": "audio",
	} {
		if got := read(filepath.Join(to, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(to, "jide.db")); !os.IsNotExist(err) {
		t.Error("jide.db is still there")
	}

	// A move that stopped before the database was renamed is finished.
	if err := os.Rename(filepath.Join(to, "actaviva.db"), filepath.Join(to, "jide.db")); err != nil {
		t.Fatal(err)
	}
	if err := MoveLibrary(from, to); err != nil {
		t.Fatal(err)
	}
	if got := read(filepath.Join(to, "actaviva.db")); got != "db" {
		t.Errorf("after finishing, actaviva.db = %q", got)
	}
	if got := read(filepath.Join(to, "actaviva.db-wal")); got != "wal" {
		t.Errorf("after finishing, actaviva.db-wal = %q", got)
	}

	// With both folders there, neither is touched.
	write(filepath.Join(from, "jide.db"), "other")
	if err := MoveLibrary(from, to); err != nil {
		t.Fatal(err)
	}
	if got := read(filepath.Join(from, "jide.db")); got != "other" {
		t.Errorf("the old library changed: %q", got)
	}
	if got := read(filepath.Join(to, "actaviva.db")); got != "db" {
		t.Errorf("the library changed: %q", got)
	}
}

// Tests never move a library, whatever they call: the real one is in the
// default place they would see.
func TestNoMoveWhileTesting(t *testing.T) {
	base := t.TempDir()
	savedHome, savedDefault, savedOld := Home, defaultHome, oldHome
	t.Cleanup(func() { Home, defaultHome, oldHome = savedHome, savedDefault, savedOld })
	Home, oldHome = filepath.Join(base, "ActaViva"), filepath.Join(base, "Jide")
	defaultHome = Home
	if err := os.MkdirAll(oldHome, 0o755); err != nil {
		t.Fatal(err)
	}
	LoadSettings()
	if !isDir(oldHome) || isDir(Home) {
		t.Fatal("a test moved the library")
	}
}

// On macOS a new library uses the built-in engine and older ones keep oMLX.
// Elsewhere the user picks a service before the first transcription.
func TestTranscriptionDefaults(t *testing.T) {
	saved := Home
	t.Cleanup(func() { Home = saved })
	Home = t.TempDir()
	want, existing := "", ""
	if runtime.GOOS == "darwin" {
		want, existing = "builtin", "omlx"
	}
	if got := LoadSettings().ASR.Provider; got != want {
		t.Errorf("a new library: %q, want %q", got, want)
	}
	if err := os.WriteFile(SettingsPath(), []byte(`{"voice_names": {"user": "我"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings().ASR.Provider; got != existing {
		t.Errorf("a library from before: %q, want %q", got, existing)
	}
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"actaviva/internal/core"
)

func TestCLICommands(t *testing.T) {
	for _, a := range []string{"--version", "--help", "process", "typo", "--bad"} {
		if !cliLaunch([]string{a}) {
			t.Errorf("%s would open the GUI", a)
		}
	}
	for _, a := range []string{"actaviva://r/example", "jide://r/example", "file:///tmp/sound.wav", "clip.M4A", "-psn_0_1"} {
		if cliLaunch([]string{a}) {
			t.Errorf("%s would open the CLI", a)
		}
	}
	if cliLaunch(nil) || runCLI([]string{"--version"}) != 0 {
		t.Error("launch/version")
	}
	for _, args := range [][]string{{"unknown"}, {"--nope"}, {"list", "--lmit", "2"}, {"list", "--limit=zero"}, {"list", "--limit", "0"}, {"list", "--limit"}, {"list", "--limit=2", "--limit=3"}, {"import", "a.wav", "--speakers=-1"}, {"show", "id", "--json=oops"}, {"show"}, {"process", "other"}, {"ask", "question", "--rec", "--json"}, {"reprocess", "any", "--from", "bogus"}} {
		if got := runCLI(args); got != 2 {
			t.Errorf("%v exited %d", args, got)
		}
	}
	pos, flags, err := splitArgs("list", []string{"--folder", "Project/Reviews", "--limit=2"})
	if err != nil || len(pos) != 0 || flags["limit"] != "2" || flags["folder"] != "Project/Reviews" {
		t.Fatal(pos, flags, err)
	}
	pos, _, err = splitArgs("search", []string{"--", "--limit"})
	if err != nil || len(pos) != 1 || pos[0] != "--limit" {
		t.Fatal(pos, err)
	}
}

func TestCLIReprocessUpdatesLanguage(t *testing.T) {
	isolatedHome(t)
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	id, err := core.InsertRec(core.F{
		"title": "CLI Reprocess", "status": "ready", "language": "Chinese",
		"stages": core.F{"prepare": "done", "transcribe": "done", "diarize": "done", "identify": "done", "merge": "done", "notes": "done", "index": "done"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.UpdateSettings(func(s *core.Settings) { s.Language = "Japanese" }); err != nil {
		t.Fatal(err)
	}
	core.Close()

	if code := runCLI([]string{"reprocess", id, "--from", "notes"}); code != 0 {
		t.Fatalf("reprocess notes exited %d", code)
	}
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	if got := core.GetRec(id).Language; got != "Chinese" {
		t.Fatalf("reprocess --from notes changed language to %q", got)
	}
	core.Close()

	if code := runCLI([]string{"reprocess", id, "--from", "transcribe"}); code != 0 {
		t.Fatalf("reprocess transcribe exited %d", code)
	}
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if got := core.GetRec(id).Language; got != "Japanese" {
		t.Fatalf("reprocess --from transcribe language = %q, want Japanese", got)
	}
}

// Exercise the file locks and SQLite claims across independent processes.
func TestConcurrentCLIImport(t *testing.T) {
	if root := os.Getenv("ACTAVIVA_TEST_IMPORT"); root != "" {
		if runCLI([]string{"import-transcripts", root}) != 0 {
			t.Fatal("concurrent import failed")
		}
		if _, err := core.UpdateSettings(func(s *core.Settings) { s.Watch.Interval++ }); err != nil {
			t.Fatal(err)
		}
		return
	}
	isolatedHome(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "one.json"), []byte(`{"segments":[{"text":"fixture","start":0,"end":1}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ACTAVIVA_HOME", core.Home)
	t.Setenv("ACTAVIVA_VOICEPRINTS", core.VoiceprintDir)
	t.Setenv("ACTAVIVA_TEST_IMPORT", dir)
	initial := core.LoadSettings().Watch.Interval
	var jobs sync.WaitGroup
	for range 12 {
		jobs.Go(func() {
			child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestConcurrentCLIImport$")
			if out, e := child.CombinedOutput(); e != nil {
				t.Errorf("%v: %s", e, out)
			}
		})
	}
	jobs.Wait()
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	dirs, e := os.ReadDir(core.RecordingsDir())
	if e != nil || len(dirs) != 1 || len(core.AllRecs("")) != 1 || core.LoadSettings().Watch.Interval != initial+12 {
		t.Fatal("duplicate source or lost settings update", e)
	}
}

func TestCLITranscriptExit(t *testing.T) {
	isolatedHome(t)
	if err := core.Open(); err != nil {
		if strings.Contains(err.Error(), "Sqlitecore is not built") {
			t.Skipf("no SQLite native module: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(core.Close)
	oldChange, oldLibrary := core.OnChange, core.OnLibraryChange
	t.Cleanup(func() { core.OnChange, core.OnLibraryChange = oldChange, oldLibrary })
	dir := t.TempDir()
	for _, c := range []struct {
		body string
		code int
	}{
		{"{", 1}, {`{"segments":[]}`, 1}, {`{"segments":[{"text":"  "}]}`, 1},
		{`{"segments":[{"start":0,"end":2,"text":"A meeting"}]}`, 0},
		{`{"segments":[{"start":0,"end":2,"text":"A meeting"}]}`, 0},
	} {
		if err := os.WriteFile(filepath.Join(dir, "one.json"), []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if code := runCLI([]string{"import-transcripts", dir}); code != c.code {
			t.Errorf("%s exited %d", c.body, code)
		}
	}
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	if n := len(core.AllRecs("")); n != 1 {
		t.Fatalf("imported %d recordings", n)
	}
}

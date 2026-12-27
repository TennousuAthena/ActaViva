package main

import (
	"os"
	"path/filepath"
	"strings"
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

package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// library opens an empty library of the test's own.
func library(t *testing.T) {
	t.Helper()
	home, prints := Home, VoiceprintDir
	Home = t.TempDir()
	VoiceprintDir = Home + "/voiceprints"
	if err := Open(); err != nil {
		Home, VoiceprintDir = home, prints
		t.Fatalf("open test library: %v", err)
	}
	t.Cleanup(func() { Close(); Home, VoiceprintDir = home, prints })
}

// A new library has no AI service of anyone's, begins its guide once, and
// gets a sample that works like any recording.
func TestNewLibrary(t *testing.T) {
	library(t)
	if !FreshLibrary() {
		t.Fatal("an empty library is new")
	}
	if s := LoadSettings(); LLMConfigured(s.LLM) || s.LLM.BaseURL != "" || LLMProvider(s.LLM) != "" {
		t.Errorf("a new library has an AI service: %+v", s.LLM)
	}
	if err := BeginGuide(); err != nil {
		t.Fatal(err)
	}
	if FreshLibrary() || LoadSettings().Guide != "new" {
		t.Error("the guide has begun")
	}
	id, err := AddSample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := AddSample(t.Context()); again != id || SampleID() != id {
		t.Error("one sample is enough")
	}
	rec, lines := GetRec(id), GetLines(id)
	if rec.Status != "ready" || rec.Notes == nil || !slices.Contains(rec.Tags, SampleTag) || len(lines) != len(sampleScript) {
		t.Fatalf("the sample: %+v, %d lines", rec, len(lines))
	}
	for i, l := range lines {
		if l.End <= l.Start || i > 0 && l.Start < lines[i-1].End {
			t.Errorf("line %d: %.2f to %.2f", i, l.Start, l.End)
		}
	}
	// Every item of the notes cites lines there are, at the first one's time.
	check := func(what string, ev []int, at *float64) {
		if len(ev) == 0 || slices.Max(ev) >= len(lines) || at == nil || *at != lines[ev[0]].Start {
			t.Errorf("%s cites %v at %v", what, ev, at)
		}
	}
	for _, tp := range rec.Notes.Topics {
		check(tp.Title, tp.Ev, &tp.Start)
		for _, p := range tp.Points {
			check(p.Text, p.Ev, p.T)
		}
	}
	for _, x := range slices.Concat(rec.Notes.Conclusions, rec.Notes.Todos, rec.Notes.Questions) {
		check(x.Text, x.Ev, x.T)
	}
	row, _ := DB.Q1("SELECT count(*) AS n, sum(owner='我') AS mine FROM todos WHERE rec_id=?", id)
	if row.I("n") != 3 || row.I("mine") != 1 {
		t.Errorf("to-dos: %d, mine %d", row.I("n"), row.I("mine"))
	}
	t.Logf("%.1f s, sound %v", rec.Duration, rec.AudioFile != "")
	if err := DeleteRec(id); err != nil || SampleID() != "" {
		t.Errorf("deleting it: %v", err)
	}
}

func TestSampleDates(t *testing.T) {
	lines := make([]Line, len(sampleScript))
	for day := 21; day <= 27; day++ { // Monday to Sunday
		n := sampleNotes(lines, time.Date(2026, 12, day, 9, 0, 0, 0, time.Local))
		if due := n.Todos[0].Due; !strings.Contains(due, "2026-12-28") {
			t.Errorf("the Monday after 12-%d: %s", day, due)
		}
	}
}

package core

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"actaviva/internal/i18n"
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
// can opt in to a text sample.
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
	t.Logf("%.1f s, playback %s", rec.Duration, rec.AudioFile)
	if err := DeleteRec(id); err != nil || SampleID() != "" {
		t.Errorf("deleting it: %v", err)
	}
}

func TestSampleDates(t *testing.T) {
	lines := make([]Line, len(sampleScript))
	for day := 21; day <= 27; day++ { // Monday to Sunday
		n := sampleNotes(lines, time.Date(2026, 12, day, 9, 0, 0, 0, time.Local), i18n.Hans, "我")
		if due := n.Todos[0].Due; !strings.Contains(due, "2026-12-28") {
			t.Errorf("the Monday after 12-%d: %s", day, due)
		}
	}
}

func TestSampleLanguages(t *testing.T) {
	t.Setenv("ACTAVIVA_NO_FFMPEG", "1")
	defer i18n.Set(i18n.Lang())
	for _, lang := range i18n.Languages() {
		t.Run(lang, func(t *testing.T) {
			i18n.Set(lang)
			library(t)
			id, err := AddSample(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			r, lines := GetRec(id), GetLines(id)
			if r == nil || !r.IsSilentSample() || r.Duration <= 0 || r.AudioFile != "audio.wav" || len(lines) != len(sampleScript) || r.Notes == nil || len(r.Notes.Todos) != 3 {
				t.Fatalf("incomplete sample: %s", id)
			}
			audio := filepath.Join(RecDir(id), r.AudioFile)
			w, err := openWAV(audio)
			checkArchive(t, err)
			defer w.f.Close()
			if w.duration() != r.Duration || lines[len(lines)-1].End != r.Duration {
				t.Fatalf("length %v, duration %v, last line %v", w.duration(), r.Duration, lines[len(lines)-1])
			}
			pcm, err := w.read(0, w.frames)
			checkArchive(t, err)
			if len(pcm) == 0 || slices.ContainsFunc(pcm, func(b byte) bool { return b != 0 }) {
				t.Fatal("expected silence")
			}
			t.Logf("%s %.3f seconds, %d silent frames", lang, r.Duration, w.frames)
			if again, err := AddSample(t.Context()); err != nil || again != id || len(AllRecs("")) != 1 {
				t.Fatalf("duplicate sample: %s %v", again, err)
			}
			for i, l := range lines {
				if l.Text != tr(sampleScript[i].text) || l.Speaker != sampleScript[i].speaker || l.Start < 0 || l.End <= l.Start || l.End > r.Duration || i > 0 && l.Start <= lines[i-1].End {
					t.Errorf("line %d: %+v", i, l)
				}
			}
		})
	}
}

func TestSampleIdentity(t *testing.T) {
	library(t)
	id, err := AddSample(t.Context())
	checkArchive(t, err)
	check := func() {
		t.Helper()
		r := GetRec(id)
		if r == nil || !r.IsSilentSample() || SampleID() != id || !isFile(filepath.Join(RecDir(id), r.AudioFile)) {
			t.Fatalf("lost silent sample %s in %s", id, Home)
		}
		again, err := AddSample(t.Context())
		if err != nil || again != id || len(AllRecs("")) != 1 {
			t.Fatalf("expected only %s, got %s: %v", id, again, err)
		}
	}
	checkArchive(t, UpdateRec(id, F{"title": "New title", "title_locked": 1, "tags": []string{}}))
	check()

	before := GetLines(id)
	for stage := range mediaStage {
		if err := Requeue(id, stage); err != ErrSilentSample {
			t.Fatalf("stage %s: %v", stage, err)
		}
	}
	if _, err := AddVoiceFromSpeaker("嘉慧", id, 1); err != ErrSilentSample {
		t.Fatal(err)
	}
	if _, err := AddVoiceFromFile("嘉慧", GetRec(id).SourcePath); err != ErrSilent {
		t.Fatal(err)
	}
	if _, err := SplitByVoice(t.Context(), id, 0, 1, nil); err != ErrSilentSample {
		t.Fatal(err)
	}
	if err := StartReidentify([]string{id}); err != ErrSilentSample {
		t.Fatal(err)
	}
	if err := RelinkSource(t.Context(), id, "other.wav"); err != ErrSilentSample {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, GetLines(id)) || GetRec(id).Status != "ready" || len(VoiceIDs()) != 0 {
		t.Fatal("audio actions changed the library")
	}
	if _, err := EditLines(id, 0, 1, before[0].Text, []EditPart{{Speaker: 0, Text: "Edited"}}); err != nil {
		t.Fatal(err)
	}
	if GetLines(id)[0].Text != "Edited" {
		t.Fatal("edit not saved")
	}
	check()
	checkArchive(t, ApplyNotes(id, &Notes{Model: "other", Summary: "New notes"}))
	if got := GetRec(id).NotesModel; got != "other" {
		t.Fatalf("notes model: %s", got)
	}
	check()

	archive := filepath.Join(t.TempDir(), "sample.actaviva")
	mustWrite(t, archive, exportFixture(t))
	Close()
	library(t)
	data, err := os.ReadFile(archive)
	checkArchive(t, err)
	checkArchive(t, restoreFixture(t, data))
	check()

	// A sandbox can move without the app migrating absolute paths.
	Close()
	moved := filepath.Join(t.TempDir(), "moved")
	checkArchive(t, os.Rename(Home, moved))
	Home, VoiceprintDir = moved, filepath.Join(moved, "voiceprints")
	checkArchive(t, Open())
	check()
}

func TestSampleOptIn(t *testing.T) {
	library(t)
	if err := BeginGuide(); err != nil {
		t.Fatal(err)
	}
	if err := EndGuide(); err != nil {
		t.Fatal(err)
	}
	reopen(t)
	if LoadSettings().Guide != "done" || SampleID() != "" || len(AllRecs("")) != 0 {
		t.Fatal("skipping imported a recording")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := AddSample(ctx); err != context.Canceled {
		t.Fatal(err)
	}
	// A storage failure near the end must roll back the recording, lines and audio.
	if _, err := DB.X("CREATE TRIGGER fail_sample BEFORE INSERT ON todos BEGIN SELECT RAISE(ABORT,'storage failed'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddSample(t.Context()); err == nil {
		t.Fatal("import ignored a to-do failure")
	}
	dirs, err := os.ReadDir(RecordingsDir())
	if err != nil || len(dirs) != 0 || len(AllRecs("")) != 0 {
		t.Fatalf("partial sample: %v %v", dirs, err)
	}
	if _, err := DB.X("DROP TRIGGER fail_sample"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddSample(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestLegacySample(t *testing.T) {
	library(t)
	id, err := InsertRec(F{"title": "Original", "notes_model": SampleTag, "status": "ready"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := AddSample(t.Context())
	if err != nil || again != id {
		t.Fatalf("old sample replaced: %s %v", again, err)
	}
	if r := GetRec(id); r.IsSilentSample() || r.AudioFile != "" || r.Title != "Original" {
		t.Fatal("legacy sample changed")
	}
	// Older spoken examples used the same notes tag and a local M4A.
	audio := filepath.Join(RecDir(id), "audio.m4a")
	checkArchive(t, os.MkdirAll(RecDir(id), 0700))
	mustWrite(t, audio, []byte("original"))
	checkArchive(t, UpdateRec(id, F{"source_path": audio, "audio_file": "audio.m4a"}))
	if again, err := AddSample(t.Context()); err != nil || again != id || GetRec(id).IsSilentSample() {
		t.Fatalf("legacy audio replaced: %v", err)
	}
	if data, err := os.ReadFile(audio); err != nil || string(data) != "original" {
		t.Fatal("changed legacy audio")
	}
	checkArchive(t, DeleteRec(id))
	if SampleID() != "" || isFile(audio) {
		t.Fatal("legacy sample not removed")
	}
}

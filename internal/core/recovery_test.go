package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if e := os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
}
func mustExec(t *testing.T, q string, a ...any) {
	t.Helper()
	if _, e := DB.X(q, a...); e != nil {
		t.Fatal(e)
	}
}
func reopen(t *testing.T) {
	t.Helper()
	Close()
	if err := Open(); err != nil {
		t.Fatal(err)
	}
}

type countedProbe struct {
	MediaEngine
	calls int
}

func (p *countedProbe) Probe(ctx context.Context, path string) (MediaInfo, error) {
	p.calls++
	return MediaInfo{Audio: true, Seconds: 1}, nil
}
func useProbe(t *testing.T) *countedProbe {
	prev := Media
	p := &countedProbe{}
	Media = p
	t.Cleanup(func() { Media = prev })
	return p
}

func TestInboxCommitRecoveryAndIDs(t *testing.T) {
	library(t)
	p := useProbe(t)
	path := filepath.Join(InboxDir(), "one.wav")
	mustWrite(t, path, testSpeech)
	mustExec(t, "CREATE TRIGGER refuse BEFORE INSERT ON recordings BEGIN SELECT RAISE(ABORT,'fixture'); END")
	if _, e := AddMedia(path, "", "", true, 0); e == nil {
		t.Fatal("database fault ignored")
	}
	dirs, _ := os.ReadDir(RecordingsDir())
	if len(dirs) != 0 || !isFile(path) || isFile(inboxJournal()) {
		t.Fatal("incomplete rollback")
	}
	mustExec(t, "DROP TRIGGER refuse")
	id, err := AddMedia(path, "", "", true, 0)
	if err != nil || isFile(path) || p.calls != 2 {
		t.Fatal(err, p.calls)
	}
	// Both a historical directory and a row without files must be skipped.
	if _, err = InsertRec(F{"id": "old"}); err != nil {
		t.Fatal(err)
	}
	next := []string{id, "old", "fresh"}
	out, err := reserveID(func() string { v := next[0]; next = next[1:]; return v })
	if err != nil || out != "fresh" {
		t.Fatal(out, err)
	}
	// Crash after commit, with a second delivery at the same name.
	mustWrite(t, path, testSpeech)
	st, _ := os.Stat(path)
	j := inboxCopy{id, filepath.Base(path), fileStamp(st), digest(testSpeech)}
	raw, _ := json.Marshal(j)
	mustWrite(t, inboxJournal(), raw)
	claimed := filepath.Join(InboxDir(), "."+id+".claimed")
	if err = os.Rename(path, claimed); err != nil {
		t.Fatal(err)
	}
	second := wavBytes(make([]byte, 64000), 16000, 0, 0)
	mustWrite(t, path, second)
	reopen(t)
	if isFile(claimed) {
		t.Fatal("left a pending claim")
	}
	id2, err := AddMedia(path, "", "", true, 0)
	if err != nil || id2 == id {
		t.Fatal(id2, err)
	}
	for n, want := range map[string][]byte{id: testSpeech, id2: second} {
		if got, e := os.ReadFile(GetRec(n).SourcePath); e != nil || !bytes.Equal(got, want) {
			t.Fatalf("lost input %s", n)
		}
	}
	// Crash before commit: the old copy isn't a recording and is cleaned.
	mustWrite(t, path, testSpeech)
	j.ID = out
	raw, _ = json.Marshal(j)
	mustWrite(t, inboxJournal(), raw)
	mustWrite(t, filepath.Join(RecDir(out), "source.wav"), testSpeech)
	reopen(t)
	if !isFile(path) || isDir(RecDir(out)) || isFile(inboxJournal()) {
		t.Fatal("interrupted import not recovered")
	}
}
func TestConcurrentTranscriptAndLegacyDuplicates(t *testing.T) {
	library(t)
	path := filepath.Join(t.TempDir(), "2026-02-31 120000.notes.json")
	mustWrite(t, path, []byte(`{"duration_sec":1,"segments":[{"text":"First","start":0,"end":5},{"text":"Last","start":1,"end":2}]}`))
	st, _ := os.Stat(path)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 12 {
		wg.Go(func() {
			<-start
			if _, e := AddTranscript(path, ""); e != nil {
				t.Error(e)
			}
		})
	}
	close(start)
	wg.Wait()
	rs := AllRecs("")
	dirs, _ := os.ReadDir(RecordingsDir())
	if len(rs) != 1 || len(dirs) != 1 || rs[0].Duration != 5 || rs[0].RecordedAt != localISO(st.ModTime()) || !strings.HasSuffix(rs[0].Title, ".notes") {
		t.Fatal("source, date, title or duration", len(rs), len(dirs))
	}
	for _, pair := range []string{`"start":-1,"end":1`, `"start":3,"end":2`} {
		mustWrite(t, path, []byte(`{"segments":[{"text":"invalid",`+pair+`}]}`))
		if _, e := AddTranscript(path, ""); e == nil {
			t.Fatal("invalid time accepted")
		}
	}
	mustExec(t, "DROP TRIGGER claim_source")
	mustExec(t, "DROP TRIGGER change_source")
	mustExec(t, "UPDATE recordings SET source_key=''")
	mustExec(t, "INSERT INTO recordings(id,source_path,created_at,updated_at) VALUES('legacy',?,'','')", path)
	mustExec(t, "PRAGMA user_version=5")
	reopen(t)
	if len(AllRecs("")) != 2 {
		t.Fatal("legacy duplicate lost")
	}
	if err := DeleteRec(rs[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, e := InsertRec(F{"source_path": path}); e == nil || KnownMedia(path) != "legacy" {
		t.Fatal("remaining source unprotected")
	}
}
func TestWatchIgnoresDeletedVersion(t *testing.T) {
	library(t)
	useProbe(t)
	folder := t.TempDir()
	file := filepath.Join(folder, "watch.wav")
	mustWrite(t, file, testSpeech)
	if _, err := UpdateSettings(func(s *Settings) { s.Watch.Folders = []string{folder} }); err != nil {
		t.Fatal(err)
	}
	scan := func(count int) {
		t.Helper()
		if _, err := Queue.scan(map[string]string{}); err != nil || len(AllRecs("")) != count {
			t.Fatal(count, err)
		}
	}
	when := time.Now().Add(-time.Minute)
	if e := os.Chtimes(file, when, when); e != nil {
		t.Fatal(e)
	}
	scan(1)
	if e := DeleteRec(KnownMedia(file)); e != nil {
		t.Fatal(e)
	}
	reopen(t)
	scan(0)
	when = when.Add(-time.Minute)
	if e := os.Chtimes(file, when, when); e != nil {
		t.Fatal(e)
	}
	scan(1)
}
func TestSettingsSerializedAndRecoverable(t *testing.T) {
	library(t)
	stale := LoadSettings()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			_, err := UpdateSettings(func(s *Settings) { s.Watch.Interval++; s.VoiceNames[fmt.Sprint(i)] = "Fixture" })
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if s := LoadSettings(); s.Watch.Interval != 46 || len(s.VoiceNames) != 17 {
		t.Fatal("lost update")
	}
	if err := SaveSettings(stale); err == nil {
		t.Fatal("accepted stale snapshot")
	}
	broken := []byte(`{"owner_name":`)
	mustWrite(t, SettingsPath(), broken)
	if _, err := UpdateSettings(func(s *Settings) { t.Fatal("should not mutate defaults") }); err == nil {
		t.Fatal("corrupt settings accepted")
	}
	if b, _ := os.ReadFile(SettingsPath()); !bytes.Equal(b, broken) {
		t.Fatal("damaged data lost")
	}
	if err := RestoreSettings(); err != nil || LoadSettings().Watch.Interval != 46 {
		t.Fatal("restore", err)
	}
}
func TestExportPreservesExternalChanges(t *testing.T) {
	id := meeting(t)
	dir := t.TempDir()
	if _, e := UpdateSettings(func(s *Settings) { s.Export.Folder = dir }); e != nil {
		t.Fatal(e)
	}
	for _, rename := range []bool{false, true} {
		path, e := WriteFolder(id)
		if e != nil {
			t.Fatal(e)
		}
		mustWrite(t, path, []byte("manual changes"))
		if rename {
			if e = UpdateRec(id, F{"title": "New title"}); e != nil {
				t.Fatal(e)
			}
			_, e = WriteFolder(id)
		} else {
			_, e = SetTags(id, []string{"demo"})
		}
		if !errors.Is(e, errManualExport) || GetRec(id).ExportError == "" {
			t.Fatal("no conflict", e)
		}
		if b, _ := os.ReadFile(path); string(b) != "manual changes" {
			t.Fatal("manual file lost")
		}
		fresh, e := WriteFolder(id)
		if e != nil || fresh == path || GetRec(id).ExportError != "" {
			t.Fatal("retry", e)
		}
	}
	file := filepath.Join(dir, "blocked")
	mustWrite(t, file, nil)
	_, _ = UpdateSettings(func(s *Settings) { s.Export.Folder = file })
	if _, e := SetTags(id, nil); e == nil {
		t.Fatal("silent failure")
	}
}
func TestTranscriptReplacementAndCorrectionRollback(t *testing.T) {
	library(t)
	id, err := insertRec(F{"title": "Old", "status": "ready"}, []Line{{Text: "blue", End: 1}, {Text: "blue", Start: 1, End: 2}})
	if err != nil {
		t.Fatal(err)
	}
	notes := &Notes{Summary: "blue Approved", Todos: []Item{{Text: "blue task", Ev: []int{1}}}, Conclusions: []Item{{Text: "Approved", Ev: []int{1}}}}
	if err = ApplyNotes(id, notes); err != nil {
		t.Fatal(err)
	}
	Refresh(id)
	mustExec(t, "CREATE TRIGGER refuse BEFORE UPDATE ON lines WHEN OLD.idx=1 BEGIN SELECT RAISE(ABORT,'fixture'); END")
	if _, e := Correct(id, "blue", "green", true); e == nil || GetLines(id)[0].Text != "blue" || LastEdit(id) != 0 || len(FindIn(id, "green")) > 0 || GetRec(id).Summary != "blue Approved" {
		t.Fatal("partial fix", e)
	}
	mustExec(t, "DROP TRIGGER refuse")
	c, e := Correct(id, "blue", "red", true)
	if e != nil {
		t.Fatal(e)
	}
	if e = UpdateRec(id, F{"title": "New", "title_locked": 1}); e != nil {
		t.Fatal(e)
	}
	if n, e := Undo(id, c.ID); n != 2 || e != nil || GetRec(id).Title != "New" || !GetRec(id).TitleLocked || GetRec(id).Summary != "blue Approved" {
		t.Fatal("undo", n, e)
	}
	old := GetRec(id)
	if err = ReplaceLines(id, []Line{{Text: "Reject", End: 1}}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(applyNotes(id, notes, old.TranscriptVersion), errStale) {
		t.Fatal("old generator won")
	}
	if r := GetRec(id); r.Notes != nil || r.NotesStatus != "none" || r.Summary != "" || len(TodosOf(id)) > 0 || len(Search("Approved", nil, 0).Recordings) > 0 || strings.Contains(Markdown(id, true), "Approved") {
		t.Fatal("old notes still active")
	}
	history, err := TranscriptHistory(id)
	b, _ := json.Marshal(history)
	if err != nil || len(history) != 1 || !bytes.Contains(b, []byte("Approved")) || !bytes.Contains(b, []byte("blue task")) {
		t.Fatal("history", err)
	}
}
func TestSearchPagesTitleAndUnicode(t *testing.T) {
	library(t)
	lines := testLines(2100)
	for i := range lines {
		lines[i].Text = "project"
	}
	a, e := insertRec(F{"title": "QA speech fixture"}, lines)
	if e != nil {
		t.Fatal(e)
	}
	b, e := insertRec(F{"title": "Other"}, []Line{{Text: "project ÉCOLE"}})
	if e != nil {
		t.Fatal(e)
	}
	r := Search("project", nil, 0)
	if len(r.Recordings) != 2 || r.Recordings[0].Total != 2100 || len(FindIn(a, "project")) != 2100 || len(FindIn(b, "école")) != 1 {
		t.Fatal("truncated or mismatched")
	}
	if r = SearchPage("project", nil, 4, 1, 1, 0); r.Total != 2 || r.Recordings[0].ID != b {
		t.Fatal(r)
	}
	if r = Search("speech fixture", nil, 0); len(r.Recordings) != 1 || r.Recordings[0].ID != a {
		t.Fatal("title")
	}
	if page := SearchPage("project", []string{a}, 60, 0, 1, 2099); len(page.Recordings) != 1 || len(page.Recordings[0].Lines) != 1 || page.Recordings[0].Lines[0].Idx != 2099 {
		t.Fatal("last result missing")
	}
	if joinSpoken([]string{"checklist.", "The", "designs", "。", "明天"}) != "checklist. The designs。明天" {
		t.Fatal("word spacing")
	}
}
func TestMediaIdentityCacheAndTracks(t *testing.T) {
	library(t)
	if !HasFFmpeg() || findTool("ffprobe") == "" {
		t.Skip("requires FFmpeg")
	}
	prev := Media
	Media = nil
	t.Cleanup(func() { Media = prev })
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	folder := filepath.Join(home, "Downloads")
	if e := os.Mkdir(folder, 0700); e != nil {
		t.Fatal(e)
	}
	name := NewID() + "meeting.wav"
	src := filepath.Join(home, name)
	other := filepath.Join(folder, name)
	mustWrite(t, src, testSpeech)
	mustWrite(t, other, wavBytes(make([]byte, 96000), 16000, 0, 0))
	if Locate(strings.Replace(name, "meeting", "meet[io]ng", 1)) != "" || Locate(name) != other {
		t.Fatal("literal root search")
	}
	id, err := AddMedia(src, "", "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if e := os.Remove(src); e != nil {
		t.Fatal(e)
	}
	prepare := func() error { _, err := stagePrepare(t.Context(), GetRec(id), nil); return err }
	if e := prepare(); e == nil || GetRec(id).SourcePath != src {
		t.Fatal("bound unrelated recording")
	}
	mustWrite(t, other, testSpeech)
	if e := prepare(); e != nil || GetRec(id).SourcePath != other {
		t.Fatal("verified recovery", e)
	}
	audio := filepath.Join(RecDir(id), "audio.m4a")
	mustWrite(t, audio, nil)
	if e := prepare(); e != nil || ProbeDuration(audio) <= 0 {
		t.Fatal("cache", e)
	}
	for _, data := range [][]byte{nil, []byte("not a recording")} {
		mustWrite(t, src, data)
		if _, e := AddMedia(src, "", "", false, 0); e == nil {
			t.Fatal("invalid audio accepted")
		}
	}
	silent := filepath.Join(home, "silent.mp4")
	if out, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=32x32:duration=1", "-c:v", "mpeg4", silent).CombinedOutput(); e != nil {
		t.Fatal(string(out), e)
	}
	if _, e := AddMedia(silent, "", "", false, 0); !errors.Is(e, errNoSound) {
		t.Fatal("video without audio", e)
	}
	mkv := filepath.Join(home, "two.mkv")
	if out, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=1", "-f", "lavfi", "-i", "sine=duration=2", "-map", "0:a", "-map", "1:a", "-c:a", "pcm_s16le", mkv).CombinedOutput(); e != nil {
		t.Fatal(string(out), e)
	}
	for track := range 2 {
		id, err = AddMediaTrack(mkv, "", "", false, 0, track)
		if err != nil {
			t.Fatal(err)
		}
		if e := prepare(); e != nil {
			t.Fatal(e)
		}
		r := GetRec(id)
		if r.TrackCount != 2 || math.Abs(r.Duration-float64(track+1)) > .15 {
			t.Fatal("wrong stream", r.Duration)
		}
	}
}
func TestRebasePrivateSourcesOnly(t *testing.T) {
	library(t)
	useProbe(t)
	before := Home
	after := filepath.Join(t.TempDir(), "ActaViva")
	src := filepath.Join(InboxDir(), "pending.wav")
	mustWrite(t, src, testSpeech)
	id, err := AddMedia(src, "", "", true, 0)
	if err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "other.wav")
	mustWrite(t, external, testSpeech)
	ref, err := AddMedia(external, "", "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	Close()
	if err = os.Rename(DBPath(), filepath.Join(Home, "jide.db")); err != nil {
		t.Fatal(err)
	}
	if err = MoveLibrary(before, after); err != nil {
		t.Fatal(err)
	}
	Home = after
	reopen(t)
	reopen(t)
	if !isFile(GetRec(id).SourcePath) || GetRec(ref).SourcePath != external {
		t.Fatal("source not migrated safely")
	}
	if HasFFmpeg() && findTool("ffprobe") != "" {
		Media = nil
		if _, e := stagePrepare(t.Context(), GetRec(id), nil); e != nil || GetRec(id).AudioHash == "" {
			t.Fatal("pending audio after migration", e)
		}
	}
}

func TestImportedPlaybackRepairAndEdit(t *testing.T) {
	library(t)
	useProbe(t)
	path := filepath.Join(t.TempDir(), "import.json")
	mustWrite(t, path, []byte(`{"segments":[{"text":"initial","start":0,"end":2}]}`))
	id, err := AddTranscript(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if failed := runBatch(t); len(failed) > 0 {
		t.Fatal(failed)
	}
	parts := []EditPart{{Speaker: -1, Text: "sapphire milestone, 明天见。"}}
	if _, err = EditLines(id, 0, 1, "initial", parts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(Markdown(id, true), parts[0].Text) {
		t.Fatal("word boundary lost in export")
	}
	source := filepath.Join(t.TempDir(), "fixture.wav")
	mustWrite(t, source, testSpeech)
	if err = RelinkSource(t.Context(), id, source); err != nil {
		t.Fatal(err)
	}
	r := GetRec(id)
	if NextStage(r) != "prepare" || r.Stages["transcribe"] != "imported" || !finished(r.Stages["index"]) || GetLines(id)[0].Text != parts[0].Text {
		t.Fatal("relink invalidated transcript")
	}
}

func TestRewrittenParagraphKeepsWordBoundaries(t *testing.T) {
	library(t)
	old := testLines(16)
	for i := range old {
		old[i].Speaker = 0
		old[i].Text = fmt.Sprintf("project %d", i)
	}
	id, err := insertRec(F{"status": "ready"}, old)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sapphire milestone, 明天见。", "中文 English，继续。", "Library 12:30 p.m.", "one two three four five"} {
		if _, err = EditLines(id, 0, len(old), joinText(old), []EditPart{{Speaker: 0, Text: want}}); err != nil {
			t.Fatal(err)
		}
		if got := joinSpoken(texts(id)); got != want || !strings.Contains(Markdown(id, true), want) {
			t.Errorf("got %q, want %q", got, want)
		}
		if _, err = UndoLast(id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArchiveRemovesGeneratedTitle(t *testing.T) {
	library(t)
	id, err := insertRec(F{"source_name": "fixture.wav"}, []Line{{Text: "Old", End: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err = ApplyNotes(id, &Notes{Title: "Approved", Summary: "Approved"}); err != nil {
		t.Fatal(err)
	}
	Refresh(id)
	if err = ReplaceLines(id, []Line{{Text: "Reject", End: 1}}); err != nil {
		t.Fatal(err)
	}
	if GetRec(id).Title != "fixture" || len(Search("Approved", nil, 0).Recordings) > 0 || strings.Contains(Markdown(id, true), "Approved") {
		t.Fatal("obsolete generated title")
	}
}

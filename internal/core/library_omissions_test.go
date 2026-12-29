package core

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func archiveReport(t *testing.T) ([]byte, []LibrarySkip) {
	t.Helper()
	var b bytes.Buffer
	list, e := ExportLibraryReport(t.Context(), &b, LibraryPreferences{}, nil)
	checkArchive(t, e)
	z, e := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()-32))
	checkArchive(t, e)
	f, e := z.Open("manifest.json")
	checkArchive(t, e)
	defer f.Close()
	var m libraryManifest
	checkArchive(t, json.NewDecoder(f).Decode(&m))
	if len(list) == 0 || !reflect.DeepEqual(m.Skipped, list) {
		t.Fatalf("report differs from manifest: %+v %+v", list, m.Skipped)
	}
	for _, v := range list {
		if v.File != "" && m.Files[v.File] != "" {
			t.Fatal("skipped file still present", v)
		}
	}
	return b.Bytes(), list
}

func TestLibraryArchiveOmissions(t *testing.T) {
	library(t)
	const date = "2026-01-02"
	var ids []string
	add := func(title, name string, audio bool) string {
		id := NewID()
		ids = append(ids, id)
		data := F{"id": id, "title": title, "recorded_at": date, "source_path": filepath.Join(RecDir(id), name), "status": "ready"}
		if audio {
			data["audio_file"] = name
		}
		_, e := insertRec(data, []Line{{Text: "retained transcript", Start: 0, End: 1}})
		checkArchive(t, e)
		checkArchive(t, UpdateRec(id, F{"notes": &Notes{Summary: "retained note"}}))
		_, e = DB.X("INSERT INTO todos(rec_id,text,status,created_at) VALUES(?,'retained task','done','now')", id)
		checkArchive(t, e)
		return "recordings/" + id + "/" + name
	}
	good := add("intact", "audio.wav", true)
	wave := wavBytes(make([]byte, 32000), 16000, 0, 0)
	fixtureFile(t, good, wave)
	missing := add("missing", "audio.wav", true)
	fixtureFile(t, add("bad wave", "audio.wav", true), []byte("broken"))
	add("invalid name", "../bad.wav", true)
	fixtureFile(t, add("hidden", ".hidden.wav", true), wave)
	fixtureFile(t, add("truncated audio", "audio.wav", true), wave[:100])
	if runtime.GOOS != "windows" {
		name := add("unreadable", "audio.wav", true)
		fixtureFile(t, name, wave)
		checkArchive(t, os.Chmod(filepath.Join(Home, name), 0000))
		name = add("link", "audio.wav", true)
		checkArchive(t, os.MkdirAll(filepath.Dir(filepath.Join(Home, name)), 0700))
		checkArchive(t, os.Symlink(filepath.Join(Home, good), filepath.Join(Home, name)))
	}
	for _, field := range []string{`"duration_sec":"10"`, `"language":["zh"]`, `"text":["a"]`, `"model":{"id":"x"}`} {
		fixtureFile(t, add(field, "transcript.json", false), []byte(`{"segments":[{"start":0,"end":1,"text":"a"}],`+field+`}`))
	}
	_, e := DB.X("INSERT INTO transcript_history(rec_id,saved_at,snapshot) VALUES(?,'now','bad')", ids[1])
	checkArchive(t, e)
	fixtureFile(t, "inputs", []byte("not an input"))
	fixtureFile(t, "live-voices.json", []byte("{"))
	fixtureFile(t, "recordings/"+ids[0]+"/bad.xyz", []byte("bad"))
	_, e = DB.X(`INSERT INTO people(name,avatar,created_at) VALUES('嘉慧','{"photo":"missing.jpg"}','now')`)
	checkArchive(t, e)
	data, list := archiveReport(t)
	found := map[string]bool{}
	for _, v := range list {
		if v.Recording != "" && (v.Title == "" || v.Date != date) {
			t.Fatal(v)
		}
		if v.Title == "hidden" && found[v.Title] {
			t.Fatal("duplicate omission")
		}
		found[v.Title] = true
		found[v.File] = true
		found[v.Kind] = true
		if v.Title == "hidden" && v.Kind != "audio" {
			t.Fatal("misreported invalid filename")
		}
		if v.Kind == "history" && v.History == 0 {
			t.Fatal(v)
		}
	}
	for _, id := range ids[1:] {
		if !found[GetRec(id).Title] {
			t.Fatal("omission not reported", id, list)
		}
	}
	for _, k := range []string{missing, "audio", "history", "inputs", "live-voices.json", "avatars/missing.jpg", "attachment"} {
		if !found[k] {
			t.Fatal(k, list)
		}
	}
	Close()
	library(t)
	checkArchive(t, restoreFixture(t, data))
	for i, id := range ids {
		r := GetRec(id)
		lines := GetLines(id)
		tasks := TodosOf(id)
		if r == nil || r.Notes == nil || r.Notes.Summary != "retained note" || len(lines) != 1 || lines[0].Text != "retained transcript" || len(tasks) != 1 || tasks[0].Status != "done" {
			t.Fatal("lost database content", id)
		}
		if i == 0 {
			if r.AudioFile != "audio.wav" || !isFile(r.SourcePath) {
				t.Fatal("lost intact audio")
			}
		} else if r.AudioFile != "" || r.SourcePath != "" {
			t.Fatal("dangling file reference", r.AudioFile, r.SourcePath)
		}
	}
	if isFile(filepath.Join(Home, "inputs")) || isFile(filepath.Join(Home, "live-voices.json")) {
		t.Fatal("restored corrupt preferences")
	}
	raw, e := DB.Q1("SELECT avatar FROM people")
	checkArchive(t, e)
	if raw.S("avatar") != "" {
		t.Fatal("dangling avatar")
	}
}

func TestLibraryArchiveEvolvingSettings(t *testing.T) {
	library(t)
	b := exportFixture(t)
	for _, doc := range []string{`{"owner_name":"嘉慧"}`, `{ "owner_name":"嘉慧", "future_field":{"unrecognized":true} }`} {
		data := rewriteArchive(t, b, func(_ *libraryManifest, f map[string][]byte) { f["settings.json"] = []byte(doc) })
		Close()
		library(t)
		checkArchive(t, restoreFixture(t, data))
		if s := LoadSettings(); s.OwnerName != "嘉慧" || s.AgentNet != "off" {
			t.Fatal("lost old preferences")
		}
	}
	for _, doc := range []string{`{"llm":{"api_key":"forbidden"}}`, `{"asr":{"consent":"no"}}`, `{"llms":[{"base_url":"https://example.org?token=forbidden"}]}`, `{"keys":{"custom":"no"}}`, `{"agent_net":"lan"}`, `{"watch":{"folders":["../escape"]}}`, `{"media_token":"no"}`} {
		data := rewriteArchive(t, b, func(_ *libraryManifest, f map[string][]byte) { f["settings.json"] = []byte(doc) })
		if restoreFixture(t, data) == nil {
			t.Fatal("accepted unsafe settings")
		}
	}
	fixtureFile(t, "settings.json", []byte("bad"))
	data, list := archiveReport(t)
	if list[0].Kind != "settings" {
		t.Fatal(list)
	}
	Close()
	library(t)
	checkArchive(t, restoreFixture(t, data))
	if s := LoadSettings(); s.Agent != "off" || s.AgentNet != "off" {
		t.Fatal("unsafe fallback")
	}
}

type fullArchive struct{}

func (fullArchive) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
func TestLibraryArchiveFatalErrors(t *testing.T) {
	library(t)
	id := NewID()
	name := "recordings/" + id + "/audio.wav"
	fixtureFile(t, name, wavBytes(make([]byte, 1<<20), 16000, 0, 0))
	_, e := InsertRec(F{"id": id, "title": "changed", "audio_file": "audio.wav"})
	checkArchive(t, e)
	e = ExportLibrary(t.Context(), fullArchive{}, LibraryPreferences{}, nil)
	if !errors.Is(e, ErrArchiveWrite) || !errors.Is(e, syscall.ENOSPC) {
		t.Fatal(e)
	}
	changed := false
	e = ExportLibrary(t.Context(), io.Discard, LibraryPreferences{}, func(done, total int64) {
		if done > 0 && !changed {
			changed = true
			fixtureFile(t, name, []byte("modified"))
		}
	})
	if !errors.Is(e, ErrArchiveChanged) {
		t.Fatal("mutation silently accepted", e)
	}
	_, e = DB.X("DROP TABLE vocab")
	checkArchive(t, e)
	e = ExportLibrary(t.Context(), io.Discard, LibraryPreferences{}, nil)
	if !errors.Is(e, ErrArchiveDatabase) {
		t.Fatal("SQL error ignored", e)
	}
}

func TestLibraryArchiveMissingPayloadRequiresReport(t *testing.T) {
	library(t)
	id := NewID()
	name := "recordings/" + id + "/audio.wav"
	_, e := InsertRec(F{"id": id, "title": "missing", "audio_file": "audio.wav"})
	checkArchive(t, e)
	data := exportFixture(t)
	undeclared := rewriteArchive(t, data, func(m *libraryManifest, _ map[string][]byte) { m.Skipped = nil })
	fragment := rewriteArchive(t, data, func(m *libraryManifest, f map[string][]byte) {
		m.Skipped[0].Incomplete = true
		f[name] = []byte(strings.Repeat("a", 64))
	})
	Close()
	library(t)
	if restoreFixture(t, undeclared) == nil {
		t.Fatal("missing payload accepted without a report")
	}
	checkArchive(t, restoreFixture(t, fragment))
	if r := GetRec(id); r == nil || r.AudioFile != "" || isFile(filepath.Join(Home, name)) {
		t.Fatal("restored partial audio")
	}
}

// This is the actual format emitted by 0.9.0. Do not regenerate this file
// with a newer writer. It contains two invented records and 20 ms of silence.
func TestLibraryArchiveReads090(t *testing.T) {
	library(t)
	data, e := os.ReadFile("testdata/library-0.9.0.actaviva")
	checkArchive(t, e)
	if digest(data) != "1dedbbb45ca5b02c96af26e83430da403e48affa65a7cf10800b884db81b7bb4" {
		t.Fatal("the frozen 0.9.0 fixture changed")
	}
	prefs, e := ImportLibrary(t.Context(), bytes.NewReader(data), int64(len(data)), nil)
	checkArchive(t, e)
	if prefs.Language != "zh-Hans" || prefs.Appearance != 1 {
		t.Fatal(prefs)
	}
	Close()
	checkArchive(t, Open())
	r := GetRec("synthetic")
	if r == nil || r.Title != "纸船实验" || r.Kind != "demo" || r.Folder != "样例" || len(r.Tags) != 1 || r.Tags[0] != "测试" || r.Notes == nil || r.Notes.Summary != "试航成功" || r.SourcePath != filepath.Join(RecDir("synthetic"), "audio.wav") {
		t.Fatal("incomplete recording")
	}
	if m := GetRec("missing"); m == nil || m.AudioFile != "" || m.SourcePath != "" || len(GetLines(m.ID)) != 1 || GetLines(m.ID)[0].Text != "保留这段文字" {
		t.Fatal("lost recording without audio")
	}
	if len(GetLines(r.ID)) != 1 || GetLines(r.ID)[0].Text != "蓝色纸船" || len(TodosOf(r.ID)) != 1 || TodosOf(r.ID)[0].Status != "done" || len(InsightsOf(r.ID)) != 1 {
		t.Fatal("incomplete transcript, tasks or insights")
	}
	h, e := TranscriptHistory(r.ID)
	checkArchive(t, e)
	if len(h) != 1 || !bytes.Contains(h[0]["snapshot"].(json.RawMessage), []byte("旧任务")) || !bytes.Contains(h[0]["snapshot"].(json.RawMessage), []byte("修改前")) {
		t.Fatal("missing original revision")
	}
	for _, table := range []string{"voice_samples", "voices", "people", "folders", "vocab", "corrections", "notes_fts"} {
		row, e := DB.Q1("SELECT count(*) AS n FROM " + table)
		checkArchive(t, e)
		if row.I("n") == 0 {
			t.Fatal(table)
		}
	}
	cfg := LoadSettings()
	if cfg.OwnerName != "嘉慧" || cfg.TagColors["测试"] != "red" || len(cfg.Kinds) == 0 || cfg.Kinds[0].ID != "demo" || cfg.AgentNet != "off" {
		t.Fatal("lost settings")
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)-32))
	checkArchive(t, e)
	for _, f := range z.File {
		if f.Name == "manifest.json" || f.Name == "database.jsonl" || f.Name == "settings.json" {
			continue
		}
		raw, e := os.ReadFile(filepath.Join(Home, f.Name))
		checkArchive(t, e)
		saved, e := f.Open()
		checkArchive(t, e)
		expected, e := io.ReadAll(saved)
		saved.Close()
		checkArchive(t, e)
		if !bytes.Equal(raw, expected) {
			t.Fatal("changed file", f.Name)
		}
	}
}

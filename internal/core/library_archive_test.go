package core

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func checkArchive(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func fixtureFile(t *testing.T, name string, data []byte) {
	t.Helper()
	p := filepath.Join(Home, name)
	checkArchive(t, os.MkdirAll(filepath.Dir(p), 0700))
	checkArchive(t, os.WriteFile(p, data, 0600))
}
func exportFixture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	checkArchive(t, ExportLibrary(t.Context(), &b, LibraryPreferences{"en", 1}, nil))
	return b.Bytes()
}
func restoreFixture(t *testing.T, data []byte) error {
	t.Helper()
	_, err := ImportLibrary(t.Context(), bytes.NewReader(data), int64(len(data)), nil)
	return err
}
func savedRows(t *testing.T) map[string][]Row {
	out := map[string][]Row{}
	for _, table := range archiveTables {
		rows, err := DB.Q("SELECT * FROM " + table + " ORDER BY rowid")
		checkArchive(t, err)
		for _, r := range rows {
			for _, field := range []string{"source_path", "source_key", "snapshot"} {
				if _, ok := r[field]; ok {
					if field == "snapshot" {
						checkArchive(t, historySource(r, false, nil))
					} else {
						r[field] = filepath.Base(r.S(field))
					}
				}
			}
		}
		out[table] = rows
	}
	return out
}
func TestLibraryArchiveRoundTrip(t *testing.T) {
	library(t)
	s := LoadSettings()
	s.OwnerName = "嘉慧"
	s.Kinds = []KindDef{{ID: "field", Name: "走访", Base: "meeting"}}
	s.TagColors = map[string]string{"走访": "red"}
	s.Appearance = "dark"
	s.OwnerAliases = []string{"小嘉"}
	s.Keys = map[string]string{"custom": "secret-provider"}
	s.AgentKey = "secret-mcp"
	s.MediaToken = "secret-media"
	s.Server = map[string]any{"key": "secret-server"}
	s.ASR = ASRSettings{Provider: "custom", APIKey: "secret-asr", BaseURL: "https://example.org/v1?key=secret-url", Consent: "secret-consent"}
	s.LLMs = []LLMService{{ID: "first", Provider: "custom", APIKey: "secret-text", Model: "test", BaseURL: "https://user" + ":" + "secret-url" + "@example.org/v1", Consent: "secret-consent"}}
	checkArchive(t, SaveSettings(s))
	fixtureFile(t, "settings.json.bak", []byte("secret-backup"))
	fixtureFile(t, "agent.running", []byte("secret-agent"))
	id := NewID()
	rel := "recordings/" + id + "/audio.wav"
	src := filepath.Join(Home, rel)
	wave := wavBytes(make([]byte, 1<<20), 16000, 0, 0)
	files := map[string][]byte{rel: wave, "recordings/" + id + "/live-map.json": []byte("[]"), "avatars/photo.jpg": {1, 2, 3}, "live-voices.json": []byte(`[{"vector":[1,2],"name":"嘉慧","count":1}]`), "voiceprints/guest.coreml.npy": {4, 5}, "voices/guest/clip.wav": wave[:200], "inputs": []byte("both,live")}
	for name, data := range files {
		fixtureFile(t, name, data)
	}
	_, err := insertRec(F{"id": id, "title": "Visit", "status": "ready", "audio_file": "audio.wav", "source_path": src, "tags": []string{"走访"}, "kind": "field", "folder": "Work/Visit"}, testLines(2))
	checkArchive(t, err)
	checkArchive(t, ReplaceLines(id, []Line{{Start: 0, End: 1, Text: "library transcript"}}))
	checkArchive(t, UpdateRec(id, F{"notes": &Notes{Summary: "library summary", Conclusions: []Item{{Text: "done"}}}, "speakers": map[string]string{"0": "嘉慧"}}))
	checkArchive(t, IndexNotes(id))
	for _, sql := range []string{
		"INSERT INTO folders VALUES('Work','now'),('Work/Visit','now')",
		"INSERT INTO people(name,voiceprint,avatar,created_at) VALUES('嘉慧','guest','{\"photo\":\"photo.jpg\"}','now')",
		"INSERT INTO voices(id,updated_at) VALUES('guest','now')",
		"INSERT INTO voice_samples(id,voice,rec_id,created_at) VALUES('clip','guest',?,'now')",
		"INSERT INTO todos(rec_id,text,status,evidence,created_at,done_at) VALUES(?,'send','done','[0]','now','later')",
		"INSERT INTO corrections(rec_id,heard,word,changes,created_at) VALUES(?,'old','new','[]','now')",
		"INSERT INTO insights(rec_id,kind,content,created_at) VALUES(?,'summary','answer','now')",
		"INSERT INTO vocab(word,note,updated_at) VALUES('word','memo','now')",
	} {
		var args []any
		if strings.Contains(sql, "?") {
			args = []any{id}
		}
		_, err = DB.X(sql, args...)
		checkArchive(t, err)
	}
	want := savedRows(t)
	raw := exportFixture(t)
	for _, bad := range []string{"secret-", "\"api_key\"", "\"agent_key\"", Home} {
		if bytes.Contains(raw, []byte(bad)) {
			t.Fatalf("archive leaks %s", bad)
		}
	}
	Close()
	library(t)
	prefs, err := ImportLibrary(t.Context(), bytes.NewReader(raw), int64(len(raw)), nil)
	checkArchive(t, err)
	if prefs.Language != "en" || prefs.Appearance != 1 {
		t.Fatal(prefs)
	}
	Close()
	checkArchive(t, Open())
	if got := savedRows(t); !reflect.DeepEqual(got, want) {
		for table, r := range want {
			if !reflect.DeepEqual(got[table], r) {
				t.Errorf("%s got %#v want %#v", table, got[table], r)
			}
		}
	}
	for name, b := range files {
		saved, e := os.ReadFile(filepath.Join(Home, name))
		checkArchive(t, e)
		if !bytes.Equal(saved, b) {
			t.Fatal(name)
		}
	}
	settings := LoadSettings()
	if settings.OwnerName != "嘉慧" || settings.TagColors["走访"] != "red" || settings.Kinds[0].ID != "field" || settings.AgentKey != "" || settings.ASR.APIKey != "" || settings.LLMs[0].APIKey != "" || len(settings.Keys) > 0 || settings.ASR.BaseURL != "https://example.org/v1" || settings.Appearance != "dark" {
		t.Fatal("settings not restored safely")
	}
	got := GetRec(id)
	if got.SourcePath != filepath.Join(Home, rel) || got.AudioFile != "audio.wav" {
		t.Fatal("recording cannot be played at new path")
	}
	wav, err := openWAV(got.SourcePath)
	checkArchive(t, err)
	wav.f.Close()
	if wav.duration() <= 0 {
		t.Fatal("empty audio")
	}
	for _, table := range []string{"lines_fts", "notes_fts"} {
		r, e := DB.Q1("SELECT rec_id FROM " + table + " WHERE text LIKE '%library%'")
		checkArchive(t, e)
		if r.S("rec_id") != id {
			t.Fatal(table)
		}
	}
	checkArchive(t, UpdateRec(id, F{"title": "local"}))
	local := savedRows(t)
	checkArchive(t, restoreFixture(t, raw))
	if !reflect.DeepEqual(local, savedRows(t)) {
		t.Fatal("merge overwrote or duplicated local data")
	}
}

// Rebuild all hashes, including the outer digest, so the malformed payload
// actually reaches the path, policy and row validators.
func rewriteArchive(t *testing.T, b []byte, change func(*libraryManifest, map[string][]byte), corrupt ...string) []byte {
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)-32))
	checkArchive(t, e)
	var m libraryManifest
	files := map[string][]byte{}
	for _, f := range z.File {
		r, e := f.Open()
		checkArchive(t, e)
		data, e := io.ReadAll(r)
		checkArchive(t, e)
		r.Close()
		if f.Name == "manifest.json" {
			checkArchive(t, json.Unmarshal(data, &m))
		} else {
			files[f.Name] = data
		}
	}
	change(&m, files)
	m.Files = map[string]string{}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, data := range files {
		f, e := w.CreateHeader(&zip.FileHeader{Name: name})
		checkArchive(t, e)
		_, e = f.Write(data)
		checkArchive(t, e)
		h := sha256.Sum256(data)
		m.Files[name] = hex.EncodeToString(h[:])
	}
	for _, name := range corrupt {
		m.Files[name] = strings.Repeat("0", 64)
	}
	f, e := w.CreateHeader(&zip.FileHeader{Name: "manifest.json"})
	checkArchive(t, e)
	checkArchive(t, json.NewEncoder(f).Encode(m))
	checkArchive(t, w.Close())
	h := sha256.Sum256(out.Bytes())
	out.Write(h[:])
	return out.Bytes()
}
func TestLibraryArchiveRejectsInvalidInput(t *testing.T) {
	library(t)
	id, e := insertRec(F{"title": "source"}, testLines(2))
	checkArchive(t, e)
	raw := exportFixture(t)
	Close()
	library(t)
	_, e = InsertRec(F{"title": "existing"})
	checkArchive(t, e)
	s := LoadSettings()
	s.AgentKey = "keep-local"
	checkArchive(t, SaveSettings(s))
	before := savedRows(t)
	bad := bytes.Clone(raw)
	bad[len(bad)/2] ^= 1
	cases := [][]byte{bad, raw[:len(raw)-1], raw[:len(raw)/2], rewriteArchive(t, raw, func(m *libraryManifest, _ map[string][]byte) { m.Version++ }), rewriteArchive(t, raw, func(_ *libraryManifest, f map[string][]byte) { f["settings.json"] = []byte(`{"agent_key":"inject"}`) }), rewriteArchive(t, raw, func(_ *libraryManifest, f map[string][]byte) {
		f["database.jsonl"] = bytes.ReplaceAll(f["database.jsonl"], []byte(id), []byte("../bad"))
	})}
	cases = append(cases, rewriteArchive(t, raw, func(*libraryManifest, map[string][]byte) {}, "database.jsonl"))
	for _, name := range []string{"../escape", "/absolute", "recordings/../escape.wav", "recordings/abc/..\\evil.wav", "settings.json.bak", "C:/file", "avatars/../x.jpg"} {
		cases = append(cases, rewriteArchive(t, raw, func(_ *libraryManifest, f map[string][]byte) { f[name] = []byte("bad") }))
	}
	for i, data := range cases {
		if restoreFixture(t, data) == nil {
			t.Fatalf("accepted %d", i)
		}
		if !reflect.DeepEqual(before, savedRows(t)) || LoadSettings().AgentKey != "keep-local" {
			t.Fatal("changed destination")
		}
	}
	checkArchive(t, restoreFixture(t, raw))
	if len(AllRecs("")) != 2 || LoadSettings().AgentKey != "keep-local" {
		t.Fatal("merge lost existing settings or recordings")
	}
}

type stopWriter int

func (w *stopWriter) Write(b []byte) (int, error) {
	if len(b) > int(*w) {
		return 0, io.ErrClosedPipe
	}
	*w -= stopWriter(len(b))
	return len(b), nil
}
func TestLibraryArchiveCancellation(t *testing.T) {
	library(t)
	id := NewID()
	name := "recordings/" + id + "/audio.wav"
	fixtureFile(t, name, wavBytes(make([]byte, 2<<20), 16000, 0, 0))
	_, err := InsertRec(F{"id": id, "title": "original", "audio_file": "audio.wav"})
	checkArchive(t, err)
	limited := stopWriter(600000)
	if !errors.Is(ExportLibrary(t.Context(), &limited, LibraryPreferences{}, nil), io.ErrClosedPipe) {
		t.Fatal("write interruption ignored")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = ExportLibrary(ctx, io.Discard, LibraryPreferences{}, func(done, total int64) {
		if done > 0 && done < total {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var data bytes.Buffer
	changed := false
	err = ExportLibrary(t.Context(), &data, LibraryPreferences{}, func(done, total int64) {
		if done > 0 && !changed {
			changed = true
			checkArchive(t, UpdateRec(id, F{"title": "changed"}))
			if _, e := NewLive(LiveMeta{}); e == nil {
				t.Fatal("capture during export")
			}
		}
	})
	checkArchive(t, err)
	if !changed || GetRec(id).Title != "changed" {
		t.Fatal("concurrent edit failed")
	}
	_, err = NewLive(LiveMeta{PCM16: true})
	checkArchive(t, err)
	if ExportLibrary(t.Context(), io.Discard, LibraryPreferences{}, nil) == nil {
		t.Fatal("pending recording accepted")
	}
	Close()
	library(t)
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	_, err = ImportLibrary(ctx, bytes.NewReader(data.Bytes()), int64(data.Len()), func(done, total int64) {
		if done > int64(data.Len()) {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || GetRec(id) != nil || isFile(filepath.Join(Home, name)) {
		t.Fatal("cancelled import changed library")
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	_, err = ImportLibrary(ctx, bytes.NewReader(data.Bytes()), int64(data.Len()), func(done, total int64) {
		if isFile(filepath.Join(Home, name)) {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || GetRec(id) != nil || isFile(filepath.Join(Home, name)) || isFile(SettingsPath()) {
		t.Fatal("rollback after file installation failed")
	}
	checkArchive(t, restoreFixture(t, data.Bytes()))
	if GetRec(id).Title != "original" {
		t.Fatal("snapshot inconsistent")
	}
}

func TestLibraryArchiveImportedTranscript(t *testing.T) {
	library(t)
	id := NewID()
	dir := "recordings/" + id + "/"
	doc := []byte(`{"segments":[{"start":0,"end":1,"text":"hello","speaker":0}],"speakers":{"0":"嘉慧"},"source_file":"/old/absolute/path","api_key":"secret-metadata"}`)
	fixtureFile(t, dir+"transcript.json", doc)
	fixtureFile(t, dir+"asr/audio.json", doc)
	fixtureFile(t, dir+"asr/audio.md", []byte("# Transcript\n\n- source: /old/absolute/path\nhello"))
	_, err := insertRec(F{"id": id, "title": "imported", "source_path": filepath.Join(RecDir(id), "transcript.json"), "status": "ready"}, testLines(2))
	checkArchive(t, err)
	_, err = DB.X("UPDATE lines SET rowid=rowid+10 WHERE rec_id=? AND idx=0", id)
	checkArchive(t, err)
	raw := exportFixture(t)
	if bytes.Contains(raw, []byte("/old/absolute")) || bytes.Contains(raw, []byte("secret-metadata")) {
		t.Fatal("original file metadata leaked")
	}
	Close()
	library(t)
	checkArchive(t, restoreFixture(t, raw))
	rec := GetRec(id)
	if rec == nil || rec.SourcePath != filepath.Join(RecDir(id), "transcript.json") {
		t.Fatal("missing relocated JSON")
	}
	for _, name := range []string{"transcript.json", "asr/audio.json", "asr/audio.md"} {
		data, e := os.ReadFile(filepath.Join(RecDir(id), name))
		checkArchive(t, e)
		if !bytes.Contains(data, []byte("hello")) {
			t.Fatal(name)
		}
	}
}

func TestLibraryArchiveHostLinks(t *testing.T) {
	library(t)
	id := NewID()
	name := "recordings/" + id + "/audio.wav"
	fixtureFile(t, name, wavBytes(make([]byte, 320), 16000, 0, 0))
	_, err := InsertRec(F{"id": id, "title": "link", "audio_file": "audio.wav"})
	checkArchive(t, err)
	data := exportFixture(t)
	Close()
	library(t)
	outside := t.TempDir()
	if err = os.Symlink(outside, RecDir(id)); err != nil {
		t.Skip("symlink unavailable")
	}
	if restoreFixture(t, data) == nil || GetRec(id) != nil || isFile(filepath.Join(outside, "audio.wav")) {
		t.Fatal("followed destination link")
	}
	skipped, e := ExportLibraryReport(t.Context(), io.Discard, LibraryPreferences{}, nil)
	checkArchive(t, e)
	if len(skipped) != 1 || skipped[0].Reason != "link" {
		t.Fatal("unreported source link", skipped)
	}
}

package core

// ZIP64 stored entries, logical rows (never executable SQL or a SQLite
// database), a SHA-256 manifest and a final digest over the entire ZIP.
// Checksums detect damage, not authorship. Never trust the archive paths.
import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"actaviva/internal/i18n"
	"actaviva/internal/sqlite"
)

const archiveVersion = 1
const archiveSchema = 6 // Archive schema introduced for 0.9.x (frozen 0.9.0 fixture), independent of the live DB.

var archiveTables = []string{"recordings", "lines", "todos", "insights", "corrections", "transcript_history", "folders", "vocab", "people", "voices", "voice_samples"}

// LibraryPreferences are ArkUI preferences stored outside Home. A future
// importer can apply them after a successful restore.
type LibraryPreferences struct {
	Language   string `json:"language"`
	Appearance int    `json:"appearance"`
}

func (p LibraryPreferences) valid() bool {
	return slices.Contains([]string{"", "system", "zh-Hans", "zh-Hant", "en"}, p.Language) && p.Appearance >= -1 && p.Appearance <= 1
}

type libraryManifest struct {
	Version     int                `json:"version"`
	Schema      int                `json:"schema"`
	Preferences LibraryPreferences `json:"preferences"`
	Files       map[string]string  `json:"sha256"`
	Skipped     []LibrarySkip      `json:"skipped,omitempty"`
}
type archiveRow struct {
	Table  string `json:"table"`
	Values Row    `json:"values"`
}

// ArchiveProgress reports bytes transferred, with total zero while preparing.
type ArchiveProgress func(done, total int64)
type transfer struct {
	ctx         context.Context
	progress    ArchiveProgress
	done, total int64
	buf         []byte
}

func (t *transfer) tick(n int64) error {
	t.done += n
	if t.progress != nil {
		t.progress(t.done, t.total)
	}
	return t.ctx.Err()
}
func (t *transfer) copy(w io.Writer, r io.Reader) error {
	if t.buf == nil {
		t.buf = make([]byte, 256<<10)
	}
	for {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		n, err := r.Read(t.buf)
		if n > 0 {
			m, e := w.Write(t.buf[:n])
			if e != nil {
				return e
			}
			if n != m {
				return io.ErrShortWrite
			}
			if e = t.tick(int64(n)); e != nil {
				return e
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func transferLock() (*os.File, error) {
	if err := os.MkdirAll(Home, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(Home, ".transfer.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = tryLock(f); err != nil {
		f.Close()
		return nil, i18n.Error("录音库正在迁移，请稍后重试")
	}
	return f, nil
}
func checkSessions() error {
	entries, err := os.ReadDir(LiveRoot())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			return i18n.Error("请先停止录音，或在录音库中恢复未保存的录音")
		}
	}
	return nil
}

func portableURL(s string) string {
	if s == "" {
		return ""
	}
	u, e := url.Parse(s)
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	u.ForceQuery = false
	return u.String()
}

// Never copy raw settings, backups, service approvals, host-specific folders,
// authentication tokens or the network listener configuration verbatim.
func portableSettings(s Settings) ([]byte, error) {
	s.Keys = nil
	s.Server = nil
	s.MediaToken = ""
	s.AgentKey = ""
	s.AgentNet = "off"
	s.ASR.APIKey = ""
	s.ASR.Consent = ""
	s.ASR.BaseURL = portableURL(s.ASR.BaseURL)
	s.LLM.APIKey = ""
	s.LLM.UseOMLXKey = false
	s.LLM.BaseURL = portableURL(s.LLM.BaseURL)
	s.LLMs = slices.Clone(s.LLMs)
	for i := range s.LLMs {
		v := &s.LLMs[i]
		v.APIKey = ""
		v.Consent = ""
		v.BaseURL = portableURL(v.BaseURL)
	}
	s.Watch.Folders = nil
	s.Export.Folder = ""
	for key := range s.VoiceNames {
		if !archiveComponent(key) {
			return nil, os.ErrInvalid
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	// The compatibility copy of the default service normally emits an empty key.
	var obj map[string]json.RawMessage
	if err = json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	var legacy map[string]json.RawMessage
	if err = json.Unmarshal(obj["llm"], &legacy); err != nil {
		return nil, err
	}
	delete(legacy, "api_key")
	obj["llm"], err = json.Marshal(legacy)
	if err != nil {
		return nil, err
	}
	return json.Marshal(obj)
}

func archiveComponent(s string) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsAny(s, `<>"|?*`) && len(s) <= 255 && !strings.HasPrefix(s, ".") && !strings.ContainsAny(s, "/\\:\x00") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ") && filepath.IsLocal(s)
}
func archivePath(name string) bool {
	if !fs.ValidPath(name) || len(name) > 1024 {
		return false
	}
	parts := strings.Split(name, "/")
	for _, v := range parts {
		if !archiveComponent(v) {
			return false
		}
	}
	leaf := path.Base(name)
	ext := strings.ToLower(path.Ext(name))
	switch parts[0] {
	case "settings.json", "database.jsonl", "inputs", "live-voices.json":
		return len(parts) == 1
	case "avatars":
		return len(parts) == 2 && slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp"}, ext)
	case "voices":
		return len(parts) == 3 && ext == ".wav"
	case "voiceprints":
		return len(parts) == 2 && (ext == ".wav" || ext == ".npy")
	case "recordings":
		if len(parts) == 4 {
			return parts[2] == "asr" && slices.Contains([]string{".json", ".md", ".srt", ".txt"}, ext)
		}
		return len(parts) == 3 && (MediaExts[ext] || leaf == "live-map.json" || leaf == "diarization.json" || leaf == "transcript.json")
	}
	return false
}

func relativeRecording(id, src, audio string) (string, error) {
	if !archiveComponent(id) || audio != "" && (!archiveComponent(audio) || !MediaExts[strings.ToLower(path.Ext(audio))]) {
		return "", os.ErrInvalid
	}
	if src == "" {
		return "", nil
	}
	if filepath.Dir(src) != RecDir(id) {
		src = audio
	} else {
		src = filepath.Base(src)
	}
	if src == "" {
		return "", nil
	}
	if !archiveComponent(src) || !archivePath("recordings/"+id+"/"+src) {
		return "", os.ErrInvalid
	}
	return "recordings/" + id + "/" + src, nil
}

// Historical snapshots contain a copy of the old source path.
func historySource(row Row, restore bool, payload map[string]string) error {
	var snapshot map[string]json.RawMessage
	if e := json.Unmarshal([]byte(row.S("snapshot")), &snapshot); e != nil {
		return e
	}
	var rec Recording
	if e := json.Unmarshal(snapshot["recording"], &rec); e != nil {
		return e
	}
	var lines []Line
	var tasks []Row
	if rec.ID != row.S("rec_id") || json.Unmarshal(snapshot["lines"], &lines) != nil || json.Unmarshal(snapshot["todos"], &tasks) != nil {
		return os.ErrInvalid
	}
	var err error
	if restore {
		src := rec.SourcePath
		rec.SourcePath, err = restoredSource(rec.ID, src, rec.AudioFile)
		if payload != nil {
			if payload[src] == "" {
				rec.SourcePath = ""
			}
			if payload["recordings/"+rec.ID+"/"+rec.AudioFile] == "" {
				rec.AudioFile = ""
			}
		}
	} else {
		rec.SourcePath, err = relativeRecording(rec.ID, rec.SourcePath, rec.AudioFile)
	}
	if err != nil {
		return err
	}
	snapshot["recording"], err = json.Marshal(rec)
	if err != nil {
		return err
	}
	b, err := json.Marshal(snapshot)
	row["snapshot"] = string(b)
	return err
}

func (t *transfer) snapshot(w io.Writer, x *archiveInventory) error {
	if DB == nil || schemaVersion != archiveSchema {
		return ErrArchiveDatabase
	}
	return DB.Tx(func(tx *sqlite.Tx) error {
		// Gaps would change the meaning of evidence and undo history. Reject
		// inconsistent database rows rather than producing an unrestorable file.
		bad, e := TxQ(tx, "SELECT rec_id FROM lines GROUP BY rec_id HAVING min(idx)<>0 OR max(idx)<>count(*)-1 OR min(typeof(idx)='integer')=0 LIMIT 1")
		if e != nil {
			return e
		}
		if len(bad) != 0 {
			return ErrArchiveDatabase
		}
		for _, table := range archiveTables {
			var last int64
			first := true
			for {
				if err := t.tick(0); err != nil {
					return err
				}
				q := "SELECT rowid AS cursor,* FROM " + table
				var args []any
				if !first {
					q += " WHERE rowid>?"
					args = []any{last}
				}
				first = false
				rows, err := TxQ(tx, q+" ORDER BY rowid LIMIT 128", args...)
				if err != nil {
					return err
				}
				if len(rows) == 0 {
					break
				}
				for _, r := range rows {
					last = r.I("cursor")
					delete(r, "cursor")
					id, ref := r.S("id"), r.S("rec_id")
					switch table {
					case "recordings":
						if err = x.recording(r); err != nil {
							return err
						}
					case "lines", "todos", "insights", "corrections", "transcript_history":
						if _, ok := x.recordings[ref]; !ok && !(table == "insights" && ref == "") {
							x.skip("", "", table, "orphan", r.I("id"))
							continue
						}
						if table == "transcript_history" && historySource(r, false, nil) != nil {
							x.skip(ref, "", "history", "invalid", r.I("id"))
							continue
						}
					case "people":
						if photo := photoOf(r.S("avatar")); photo != "" {
							if archivePath("avatars/" + photo) {
								x.required["avatars/"+photo] = true
							} else {
								r["avatar"] = ""
								x.skip("", "", "avatar", "invalid", 0)
							}
						}
						if v := r.S("voiceprint"); v != "" && !archiveComponent(v) {
							r["voiceprint"] = ""
							x.skip("", "", "voice", "invalid", 0)
						}
					case "voices", "voice_samples":
						if !archiveComponent(id) || table == "voice_samples" && !archiveComponent(r.S("voice")) {
							x.skip("", "", "voice", "invalid", 0)
							continue
						}
						if src := r.S("source"); src != "" {
							r["source"] = filepath.Base(src)
						}
					}
					b, err := json.Marshal(archiveRow{table, r})
					if err != nil || len(b) >= 256<<20 {
						return ErrArchiveDatabase
					}
					if _, err = w.Write(append(b, '\n')); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

type archiveFile struct {
	name string
	info fs.FileInfo
}

// Imported JSON may contain arbitrary metadata including the original device's
// paths or credentials. Keep only transcript fields. Generated Markdown has a
// source line before the transcript. Strip the path there too.
func (t *transfer) copyEntry(w io.Writer, f *os.File, item archiveFile) error {
	size := item.info.Size()
	r := io.LimitReader(f, size)
	name := item.name
	if strings.HasPrefix(name, "recordings/") && (path.Base(name) == "transcript.json" || strings.Contains(name, "/asr/")) {
		switch strings.ToLower(path.Ext(name)) {
		case ".json":
			var doc struct {
				transcriptFile
				Model  string  `json:"model,omitempty"`
				Text   string  `json:"text,omitempty"`
				Speech float64 `json:"speech_sec,omitempty"`
				Chunks int     `json:"chunk_count,omitempty"`
			}
			if size > 64<<20 {
				return os.ErrInvalid
			}
			dec := json.NewDecoder(r)
			if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF || doc.Segments == nil {
				return os.ErrInvalid
			}
			doc.SourceFile, doc.SourceName = "", ""
			if _, ok := doc.Engine.(string); !ok {
				doc.Engine = nil
			}
			if err := json.NewEncoder(w).Encode(doc); err != nil {
				return err
			}
			return t.tick(size)
		case ".md":
			br := bufio.NewReaderSize(r, 64<<10)
			for range 3 {
				line, err := br.ReadSlice('\n')
				if err != nil && err != io.EOF {
					return err
				}
				if !bytes.HasPrefix(line, []byte("- source: ")) {
					if _, err := w.Write(line); err != nil {
						return err
					}
				}
				if err := t.tick(int64(len(line))); err != nil {
					return err
				}
			}
			r = br
		}
	}
	return t.copy(w, r)
}

func (t *transfer) inventory(x *archiveInventory) ([]archiveFile, error) {
	var files []archiveFile
	for _, dir := range []string{"recordings", "avatars", "voices", "voiceprints", "live-voices.json", "inputs"} {
		base := filepath.Join(Home, dir)
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, e error) error {
			if e != nil && p == base && errors.Is(e, fs.ErrNotExist) {
				return nil
			}
			if err := t.tick(0); err != nil {
				return err
			}
			name, err := filepath.Rel(Home, p)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			if e != nil {
				x.skipFile(name, "unreadable")
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				x.skipFile(name, "link")
				return nil
			}
			if d.IsDir() {
				if p != base && dir == "recordings" && filepath.Dir(p) == base {
					if _, ok := x.recordings[d.Name()]; !ok {
						return fs.SkipDir
					}
				}
				if x.required[name] || dir == "live-voices.json" || dir == "inputs" || (dir == "recordings" && p != base && filepath.Dir(p) != base && d.Name() != "asr") {
					x.skipFile(name, "invalid")
					return fs.SkipDir
				}
				return nil
			}
			if !archivePath(name) {
				x.skipFile(name, "invalid")
				return nil
			}
			info, e := d.Info()
			if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0444 == 0 {
				x.skipFile(name, "unreadable")
				return nil
			}
			delete(x.required, name)
			t.total += info.Size()
			files = append(files, archiveFile{name, info})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for name := range x.required {
		x.skipFile(name, "missing")
	}
	return files, nil
}

// ExportLibrary streams to the destination. Call ExportLibraryReport to
// display the same omissions that are written into the manifest.
func ExportLibrary(ctx context.Context, dst io.Writer, prefs LibraryPreferences, progress ArchiveProgress) error {
	_, err := ExportLibraryReport(ctx, dst, prefs, progress)
	return err
}
func ExportLibraryReport(ctx context.Context, dst io.Writer, prefs LibraryPreferences, progress ArchiveProgress) ([]LibrarySkip, error) {
	x := archiveInventory{recordings: map[string]archiveRecording{}, required: map[string]bool{}, skipped: []LibrarySkip{}}
	t := transfer{ctx: ctx, progress: progress}
	if err := t.export(dst, prefs, &x); err != nil {
		return nil, err
	}
	return x.skipped, nil
}

func (t *transfer) export(dst io.Writer, prefs LibraryPreferences, x *archiveInventory) error {
	lock, err := transferLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = checkSessions(); err != nil {
		return err
	}
	if !prefs.valid() {
		return os.ErrInvalid
	}
	if err = t.tick(0); err != nil {
		return err
	}
	root, err := os.OpenRoot(Home)
	if err != nil {
		return err
	}
	defer root.Close()
	raw, settingsFile, err := x.settings(root)
	if err != nil {
		return err
	}
	m := libraryManifest{Version: archiveVersion, Schema: archiveSchema, Preferences: prefs, Files: map[string]string{}}
	sum := sha256.New()
	z := zip.NewWriter(io.MultiWriter(dst, sum))
	entry := func(name string, write func(io.Writer) error) (bool, error) {
		hash := sha256.New()
		w := &attachmentWriter{open: func() (io.Writer, error) {
			output, e := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
			if e != nil {
				return nil, e
			}
			return io.MultiWriter(output, hash), nil
		}}
		e := write(w)
		if e == nil && w.writer == nil {
			_, e = w.Write(nil)
		}
		if w.writer != nil {
			m.Files[name] = hex.EncodeToString(hash.Sum(nil))
		}
		return w.writer != nil, e
	}
	if _, err = entry("settings.json", func(w io.Writer) error { _, e := w.Write(raw); return e }); err != nil {
		return err
	}
	if _, err = entry("database.jsonl", func(w io.Writer) error { return t.snapshot(w, x) }); err != nil {
		if errors.Is(err, ErrArchiveWrite) || t.ctx.Err() != nil {
			return err
		}
		return errors.Join(ErrArchiveDatabase, err)
	}
	files, err := t.inventory(x)
	if err != nil {
		return err
	}
	for _, item := range files {
		if err = t.ctx.Err(); err != nil {
			return err
		}
		if !item.unchanged(root) {
			return ErrArchiveChanged
		}
		start := t.done
		started, e := entry(item.name, func(w io.Writer) error {
			f, e := root.Open(filepath.FromSlash(item.name))
			if e != nil {
				return e
			}
			defer f.Close()
			if info, e := f.Stat(); e != nil || !sameArchiveFile(item.info, info) {
				return ErrArchiveChanged
			}
			return t.copyAttachment(w, f, item)
		})
		if t.ctx.Err() != nil {
			return t.ctx.Err()
		}
		if errors.Is(e, ErrArchiveWrite) || errors.Is(e, ErrArchiveChanged) {
			return e
		}
		if !item.unchanged(root) || e == nil && t.done-start != item.info.Size() {
			return ErrArchiveChanged
		}
		if e != nil {
			reason := "unreadable"
			if errors.Is(e, os.ErrInvalid) {
				reason = "invalid"
			}
			x.skipFile(item.name, reason)
			x.skipped[len(x.skipped)-1].Incomplete = started
			if err = t.tick(item.info.Size() - (t.done - start)); err != nil {
				return err
			}
		}
	}
	if settingsFile != nil {
		files = append(files, *settingsFile)
	}
	for _, item := range files {
		if err = t.ctx.Err(); err != nil {
			return err
		}
		if !item.unchanged(root) {
			return ErrArchiveChanged
		}
	}
	if err = t.tick(0); err != nil {
		return err
	}
	m.Skipped = x.skipped
	b, err := json.Marshal(m)
	if err != nil || len(b) > 128<<20 || len(m.Files) >= 1000000 {
		return os.ErrInvalid
	}
	if _, err = m.omissions(); err != nil {
		return err
	}
	w, err := z.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	if err == nil {
		_, err = w.Write(b)
	}
	if err == nil {
		err = z.Close()
	}
	if err != nil {
		return errors.Join(ErrArchiveWrite, err)
	}
	if err = t.ctx.Err(); err != nil {
		return err
	}
	if _, err = io.Copy(dst, bytes.NewReader(sum.Sum(nil))); err != nil {
		return errors.Join(ErrArchiveWrite, err)
	}
	return t.ctx.Err()
}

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

	"actaviva/internal/i18n"
	"actaviva/internal/sqlite"
)

const archiveVersion = 1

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
	return s != "" && len(s) <= 255 && !strings.HasPrefix(s, ".") && !strings.ContainsAny(s, "/\\:\x00") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ") && filepath.IsLocal(s)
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
func historySource(row Row, restore bool) error {
	var snapshot map[string]json.RawMessage
	if e := json.Unmarshal([]byte(row.S("snapshot")), &snapshot); e != nil {
		return e
	}
	var rec Recording
	if e := json.Unmarshal(snapshot["recording"], &rec); e != nil {
		return e
	}
	if rec.ID != row.S("rec_id") {
		return os.ErrInvalid
	}
	var err error
	if restore {
		rec.SourcePath, err = restoredSource(rec.ID, rec.SourcePath, rec.AudioFile)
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

func (t *transfer) snapshot(w io.Writer, required map[string]bool, ids map[string]bool) error {
	enc := json.NewEncoder(w)
	return DB.Tx(func(tx *sqlite.Tx) error {
		for _, table := range archiveTables {
			var last int64
			for {
				if err := t.tick(0); err != nil {
					return err
				}
				rows, err := TxQ(tx, "SELECT rowid AS cursor,* FROM "+table+" WHERE rowid>? ORDER BY rowid LIMIT 128", last)
				if err != nil {
					return err
				}
				if len(rows) == 0 {
					break
				}
				for _, r := range rows {
					last = r.I("cursor")
					delete(r, "cursor")
					switch table {
					case "recordings":
						id, a := r.S("id"), r.S("audio_file")
						src, err := relativeRecording(id, r.S("source_path"), a)
						if err != nil {
							return err
						}
						ids[id] = true
						r["source_path"] = src
						r["source_key"] = ""
						if a != "" {
							required["recordings/"+id+"/"+a] = true
						}
						if src != "" {
							required[src] = true
						}
					case "transcript_history":
						if err = historySource(r, false); err != nil {
							return err
						}
					case "people":
						if photo := photoOf(r.S("avatar")); photo != "" {
							required["avatars/"+photo] = true
						}
					case "voice_samples":
						if src := r.S("source"); src != "" {
							r["source"] = filepath.Base(src)
						}
					}
					if err = enc.Encode(archiveRow{table, r}); err != nil {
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
			if dec.Decode(&doc) != nil || dec.Decode(new(any)) != io.EOF {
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

func (t *transfer) inventory(ids, required map[string]bool) ([]archiveFile, error) {
	var files []archiveFile
	for _, dir := range []string{"recordings", "avatars", "voices", "voiceprints", "live-voices.json", "inputs"} {
		base := filepath.Join(Home, dir)
		err := filepath.WalkDir(base, func(p string, d fs.DirEntry, e error) error {
			if e != nil {
				if p == base && errors.Is(e, fs.ErrNotExist) {
					return nil
				}
				return e
			}
			if err := t.tick(0); err != nil {
				return err
			}
			name, err := filepath.Rel(Home, p)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			if d.Type()&fs.ModeSymlink != 0 {
				return os.ErrInvalid
			}
			if d.IsDir() {
				if dir == "recordings" && p != base && ((filepath.Dir(p) == base && !ids[d.Name()]) || (filepath.Dir(p) != base && d.Name() != "asr")) {
					return fs.SkipDir
				}
				return nil
			}
			if !archivePath(name) {
				return nil
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() {
				return os.ErrInvalid
			}
			delete(required, name)
			t.total += info.Size()
			files = append(files, archiveFile{name, info})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(required) > 0 {
		return nil, os.ErrNotExist
	}
	return files, nil
}

// ExportLibrary streams directly to the destination. The DB transaction ends
// before copying any media. Changed or missing files invalidate the export.
func ExportLibrary(ctx context.Context, dst io.Writer, prefs LibraryPreferences, progress ArchiveProgress) error {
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
	t := transfer{ctx: ctx, progress: progress}
	if err = t.tick(0); err != nil {
		return err
	}
	if fi, err := os.Lstat(SettingsPath()); err == nil && !fi.Mode().IsRegular() {
		return os.ErrInvalid
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	settings, err := readSettings()
	if err != nil {
		return err
	}
	raw, err := portableSettings(settings)
	if err != nil {
		return err
	}
	m := libraryManifest{archiveVersion, schemaVersion, prefs, map[string]string{}}
	sum := sha256.New()
	z := zip.NewWriter(io.MultiWriter(dst, sum))
	add := func(name string, write func(io.Writer) error) error {
		w, e := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if e != nil {
			return e
		}
		hash := sha256.New()
		if e = write(io.MultiWriter(w, hash)); e != nil {
			return e
		}
		m.Files[name] = hex.EncodeToString(hash.Sum(nil))
		return nil
	}
	if err = add("settings.json", func(w io.Writer) error { _, e := w.Write(raw); return e }); err != nil {
		return err
	}
	ids, required := map[string]bool{}, map[string]bool{}
	if err = add("database.jsonl", func(w io.Writer) error { return t.snapshot(w, required, ids) }); err != nil {
		return err
	}
	files, err := t.inventory(ids, required)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(Home)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, item := range files {
		err = add(item.name, func(w io.Writer) error {
			f, e := root.Open(filepath.FromSlash(item.name))
			if e != nil {
				return e
			}
			defer f.Close()
			start := t.done
			if e = t.copyEntry(w, f, item); e != nil {
				return e
			}
			info, e := f.Stat()
			if e != nil {
				return e
			}
			if t.done-start != item.info.Size() || !os.SameFile(item.info, info) || info.Size() != item.info.Size() || !info.ModTime().Equal(item.info.ModTime()) {
				return os.ErrInvalid
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if err = t.tick(0); err != nil {
		return err
	}
	w, err := z.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Store})
	if err != nil {
		return err
	}
	if err = json.NewEncoder(w).Encode(m); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	_, err = io.Copy(dst, bytes.NewReader(sum.Sum(nil)))
	return err
}

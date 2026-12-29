package core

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
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"actaviva/internal/sqlite"
)

var errArchive = errors.New("invalid recording library archive")

// ImportLibrary stages each file once on the destination filesystem. Only
// after every digest has been verified are rows inserted in a transaction
// and files linked into place without replacing any existing name. Existing
// recording IDs keep their complete local version, including dependent rows.
func ImportLibrary(ctx context.Context, src io.ReaderAt, size int64, progress ArchiveProgress) (LibraryPreferences, error) {
	var empty LibraryPreferences
	lock, err := transferLock()
	if err != nil {
		return empty, err
	}
	defer lock.Close()
	if err = checkSessions(); err != nil {
		return empty, err
	}
	if size <= sha256.Size || size > 1<<50 {
		return empty, errArchive
	}
	t := transfer{ctx: ctx, progress: progress, total: 2 * size}
	n := size - sha256.Size
	hash := sha256.New()
	if err = t.copy(hash, io.NewSectionReader(src, 0, n)); err != nil {
		return empty, err
	}
	var tail [sha256.Size]byte
	if _, err = src.ReadAt(tail[:], n); err != nil || !bytes.Equal(tail[:], hash.Sum(nil)) {
		return empty, errArchive
	}
	z, err := zip.NewReader(src, n)
	if err != nil {
		return empty, err
	}
	if len(z.File) < 3 || len(z.File) > 1000000 {
		return empty, errArchive
	}
	last := z.File[len(z.File)-1]
	if last.Name != "manifest.json" || last.Method != zip.Store || last.UncompressedSize64 > 128<<20 || !last.Mode().IsRegular() {
		return empty, errArchive
	}
	r, err := last.Open()
	if err != nil {
		return empty, err
	}
	raw, err := io.ReadAll(io.LimitReader(r, 128<<20+1))
	r.Close()
	var m libraryManifest
	if err != nil || json.Unmarshal(raw, &m) != nil || m.Version != archiveVersion || m.Schema != archiveSchema || !m.Preferences.valid() || len(m.Files) != len(z.File)-1 || m.Files["settings.json"] == "" || m.Files["database.jsonl"] == "" {
		return empty, errArchive
	}
	omitted, err := m.omissions()
	if err != nil {
		return empty, err
	}
	stage, err := os.MkdirTemp(Home, ".restore-*")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(stage)
	var used uint64
	seen := map[string]bool{}
	for _, f := range z.File[:len(z.File)-1] {
		name := f.Name
		if !archivePath(name) || seen[name] || m.Files[name] == "" || f.Method != zip.Store || !f.Mode().IsRegular() || f.CompressedSize64 != f.UncompressedSize64 || f.UncompressedSize64 > uint64(n)-used {
			return empty, errArchive
		}
		if (name == "settings.json" || name == "live-voices.json" || name == "inputs") && f.UncompressedSize64 > 32<<20 {
			return empty, errArchive
		}
		used += f.UncompressedSize64
		seen[name] = true
		if err = t.extract(f, stage, m.Files[name], omitted[name]); err != nil {
			return empty, err
		}
	}
	for name := range omitted {
		delete(m.Files, name)
	}
	if err = validatePreferences(stage); err != nil {
		return empty, err
	}
	if err = t.restore(stage, m.Files, omitted); err != nil {
		return empty, err
	}
	return m.Preferences, nil
}

func (t *transfer) extract(f *zip.File, stage, expected string, discard bool) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	if discard {
		h := sha256.New()
		if err = t.copy(h, r); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != expected {
			return errArchive
		}
		return nil
	}
	p := filepath.Join(stage, filepath.FromSlash(f.Name))
	if err = os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	err = t.copy(io.MultiWriter(out, h), r)
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if hex.EncodeToString(h.Sum(nil)) != expected {
		return errArchive
	}
	return nil
}

func validatePreferences(stage string) error {
	p := filepath.Join(stage, "settings.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	// Decode known fields only. A future Settings struct may contain more
	// fields or new defaults. Reject secrets and host capabilities, then
	// write a sanitized document so unknown fields cannot become active.
	s := defaults()
	if !validSettings(raw) || json.Unmarshal(raw, &s) != nil || !allowedPreferences(s) {
		return errArchive
	}
	safe, err := portableSettings(s)
	if err != nil {
		return errArchive
	}
	if err = os.WriteFile(p, safe, 0600); err != nil {
		return err
	}
	if err = restrictSettings(p); err != nil {
		return err
	}
	for _, name := range []string{"inputs", "live-voices.json"} {
		b, e := os.ReadFile(filepath.Join(stage, name))
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if !validAuxiliary(name, b) {
			return errArchive
		}
	}
	return nil
}

func allowedPreferences(s Settings) bool {
	if len(s.Keys) != 0 || len(s.Server) != 0 || s.MediaToken != "" || s.AgentKey != "" || (s.AgentNet != "" && s.AgentNet != "off") || s.Export.Folder != "" || len(s.Watch.Folders) != 0 {
		return false
	}
	if s.ASR.APIKey != "" || s.ASR.Consent != "" || s.ASR.BaseURL != portableURL(s.ASR.BaseURL) || s.LLM.APIKey != "" || s.LLM.UseOMLXKey || s.LLM.BaseURL != portableURL(s.LLM.BaseURL) {
		return false
	}
	for _, v := range s.LLMs {
		if v.APIKey != "" || v.Consent != "" || v.BaseURL != portableURL(v.BaseURL) {
			return false
		}
	}
	return true
}

func restoredSource(id, src, audio string) (string, error) {
	if _, e := relativeRecording(id, "", audio); e != nil {
		return "", e
	}
	if src == "" {
		return "", nil
	}
	if !archivePath(src) || path.Dir(src) != "recordings/"+id {
		return "", errArchive
	}
	return filepath.Join(Home, filepath.FromSlash(src)), nil
}

// SQL identifiers come exclusively from the local schema. No statement or
// column name supplied by the archive is executed.
type archiveInsert struct {
	columns   []string
	statement string
}

func archiveInserts(tx *sqlite.Tx) (map[string]archiveInsert, error) {
	out := map[string]archiveInsert{}
	for _, name := range archiveTables {
		rows, err := TxQ(tx, "SELECT name FROM pragma_table_info(?) ORDER BY cid", name)
		if err != nil {
			return nil, err
		}
		var columns []string
		for _, r := range rows {
			columns = append(columns, r.S("name"))
		}
		if len(columns) == 0 {
			return nil, errArchive
		}
		statement := "INSERT INTO " + name + " (" + strings.Join(columns, ",") + ") VALUES (?" + strings.Repeat(",?", len(columns)-1) + ")"
		switch name {
		case "folders", "vocab", "people", "voices", "voice_samples":
			statement += " ON CONFLICT DO NOTHING"
		}
		out[name] = archiveInsert{columns, statement}
	}
	return out, nil
}
func (a archiveInsert) insert(tx *sqlite.Tx, r Row) error {
	if len(r) != len(a.columns) {
		return errArchive
	}
	values := make([]any, len(a.columns))
	for i, k := range a.columns {
		v, ok := r[k]
		if !ok {
			return errArchive
		}
		switch n := v.(type) {
		case nil, string:
		case json.Number:
			if j, e := n.Int64(); e == nil {
				v = j
			} else if f, e := n.Float64(); e == nil {
				v = f
			} else {
				return errArchive
			}
		default:
			return errArchive
		}
		values[i] = v
	}
	_, err := tx.Execute(a.statement, values...)
	return err
}

func (t *transfer) restoreRows(tx *sqlite.Tx, stage string, files map[string]string, omitted, added map[string]bool) error {
	db, err := os.Open(filepath.Join(stage, "database.jsonl"))
	if err != nil {
		return err
	}
	defer db.Close()
	inserts, err := archiveInserts(tx)
	if err != nil {
		return err
	}
	rows, err := TxQ(tx, "SELECT id FROM recordings")
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for _, r := range rows {
		present[r.S("id")] = true
	}
	// rowid order can differ from transcript order after edits. The primary
	// key rejects duplicates, so count and max suffice to detect a gap.
	counts, lengths := map[string]int64{}, map[string]int64{}
	scan := bufio.NewScanner(db)
	scan.Buffer(make([]byte, 65536), 256<<20)
	for scan.Scan() {
		if err = t.tick(0); err != nil {
			return err
		}
		var record archiveRow
		dec := json.NewDecoder(bytes.NewReader(scan.Bytes()))
		dec.UseNumber()
		if dec.Decode(&record) != nil || dec.Decode(new(any)) != io.EOF {
			return errArchive
		}
		spec, ok := inserts[record.Table]
		if !ok {
			return errArchive
		}
		r := record.Values
		id := r.S("id")
		ref := r.S("rec_id")
		switch record.Table {
		case "recordings":
			if _, dup := added[id]; dup {
				return errArchive
			}
			src, a := r.S("source_path"), r.S("audio_file")
			local, e := restoredSource(id, src, a)
			if e != nil {
				return errArchive
			}
			if omitted[src] {
				local = ""
				src = ""
				r["source_hash"] = ""
			}
			if omitted["recordings/"+id+"/"+a] {
				a = ""
				r["audio_file"], r["audio_hash"] = "", ""
			}
			if r.S("source_key") != "" || src != "" && files[src] == "" || a != "" && files["recordings/"+id+"/"+a] == "" {
				return errArchive
			}
			r["source_path"] = local
			r["source_key"] = sourceKey(local)
			added[id] = !present[id]
			if present[id] {
				continue
			}
		case "lines", "todos", "insights", "corrections", "transcript_history":
			if ref != "" || record.Table != "insights" {
				insert, known := added[ref]
				if !known {
					return errArchive
				}
				if !insert {
					continue
				}
			} else if len(present) > 0 {
				continue
			}
			if record.Table == "lines" {
				idx, e := r["idx"].(json.Number)
				if !e {
					return errArchive
				}
				i, err := idx.Int64()
				if err != nil || i < 0 {
					return errArchive
				}
				counts[ref]++
				lengths[ref] = max(lengths[ref], i+1)
				text := r.S("text")
				if _, err = tx.Execute("INSERT INTO lines_fts(text,py,rec_id,idx) VALUES(?,?,?,?)", text, PinyinKey(text), ref, i); err != nil {
					return err
				}
			} else if len(present) > 0 {
				r["id"] = nil
			}
			if record.Table == "transcript_history" {
				if err = historySource(r, true, files); err != nil {
					return err
				}
			}
		case "people":
			if omitted["avatars/"+photoOf(r.S("avatar"))] {
				r["avatar"] = ""
			}
			if p := photoOf(r.S("avatar")); p != "" && (!archiveComponent(p) || files["avatars/"+p] == "") {
				return errArchive
			}
			if v := r.S("voiceprint"); v != "" && !archiveComponent(v) {
				return errArchive
			}
		case "voices", "voice_samples":
			if !archiveComponent(id) || record.Table == "voice_samples" && !archiveComponent(r.S("voice")) {
				return errArchive
			}
		}
		if err = spec.insert(tx, r); err != nil {
			return err
		}
		if record.Table == "recordings" {
			if err = indexNotes(tx, id, decodeRec(r).Notes); err != nil {
				return err
			}
		}
	}
	for ref, count := range counts {
		if lengths[ref] != count {
			return errArchive
		}
	}
	return scan.Err()
}

func (t *transfer) restore(stage string, files map[string]string, omitted map[string]bool) error {
	lock, err := libraryLock("settings")
	if err != nil {
		return err
	}
	defer lock.Close()
	root, err := os.OpenRoot(Home)
	if err != nil {
		return err
	}
	defer root.Close()
	var installed []string
	err = DB.Tx(func(tx *sqlite.Tx) error {
		added := map[string]bool{}
		if e := t.restoreRows(tx, stage, files, omitted, added); e != nil {
			return e
		}
		for name := range files {
			if err := t.ctx.Err(); err != nil {
				return err
			}
			if name == "database.jsonl" {
				continue
			}
			parts := strings.Split(name, "/")
			if parts[0] == "recordings" {
				insert, ok := added[parts[1]]
				if !ok {
					return errArchive
				}
				if !insert {
					continue
				}
			}
			dir := ""
			for _, part := range parts[:len(parts)-1] {
				dir = filepath.Join(dir, part)
				fi, e := root.Lstat(dir)
				if errors.Is(e, fs.ErrNotExist) {
					if e = root.Mkdir(dir, 0700); e != nil {
						return e
					}
					installed = append(installed, dir)
				} else if e != nil || !fi.IsDir() {
					return errArchive
				}
			}
			dest := filepath.FromSlash(name)
			if fi, e := root.Lstat(dest); e == nil {
				if !fi.Mode().IsRegular() || parts[0] == "recordings" {
					return errArchive
				}
				continue
			} else if !errors.Is(e, fs.ErrNotExist) {
				return e
			}
			if err := root.Link(filepath.Join(filepath.Base(stage), dest), dest); err != nil {
				return err
			}
			installed = append(installed, dest)
			if e := t.tick(0); e != nil {
				return e
			}
		}
		return t.ctx.Err()
	})
	if err != nil {
		for _, name := range slices.Backward(installed) {
			_ = root.Remove(name)
		}
	}
	return err
}

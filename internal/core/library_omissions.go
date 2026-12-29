package core

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

var (
	ErrArchiveChanged  = errors.New("library file changed during export")
	ErrArchiveDatabase = errors.New("cannot read library database")
	ErrArchiveWrite    = errors.New("cannot write library archive")
)

// LibrarySkip describes one unavailable attachment or history entry. File is
// always a safe relative name, never the original path of an unsafe entry.
type LibrarySkip struct {
	Kind       string `json:"kind"`
	Reason     string `json:"reason"`
	File       string `json:"file,omitempty"`
	Recording  string `json:"recording,omitempty"`
	Title      string `json:"title,omitempty"`
	Date       string `json:"date,omitempty"`
	History    int64  `json:"history,omitempty"`
	Incomplete bool   `json:"incomplete,omitempty"`
}

type archiveRecording struct{ title, date, audio string }
type archiveInventory struct {
	recordings map[string]archiveRecording
	required   map[string]bool
	skipped    []LibrarySkip
}

func (x *archiveInventory) skip(id, name, kind, reason string, history int64) {
	rec := x.recordings[id]
	if name != "" {
		delete(x.required, name)
		if rec.audio != "" && name == "recordings/"+id+"/"+rec.audio {
			// An invalid audio filename was already reported with its database row.
			if !archivePath(name) {
				return
			}
			kind = "audio"
		}
		if !archivePath(name) {
			name = ""
		}
	}
	x.skipped = append(x.skipped, LibrarySkip{Recording: id, Title: rec.title, Date: rec.date, Kind: kind, Reason: reason, File: name, History: history})
}
func (x *archiveInventory) skipFile(name, reason string) {
	parts := strings.Split(name, "/")
	kind, id := "attachment", ""
	if parts[0] == "recordings" && len(parts) > 1 {
		if _, ok := x.recordings[parts[1]]; ok {
			id = parts[1]
		}
	}
	switch parts[0] {
	case "inputs", "settings.json":
		kind = "settings"
	case "live-voices.json", "voices", "voiceprints":
		kind = "voice"
	case "avatars":
		kind = "avatar"
	}
	x.skip(id, name, kind, reason, 0)
}

func (x *archiveInventory) recording(r Row) error {
	id, a := r.S("id"), r.S("audio_file")
	if !archiveComponent(id) {
		return os.ErrInvalid
	}
	date := r.S("recorded_at")
	if date == "" {
		date = r.S("created_at")
	}
	x.recordings[id] = archiveRecording{r.S("title"), date, a}
	if _, err := relativeRecording(id, "", a); err != nil {
		x.skip(id, "", "audio", "invalid", 0)
		a = ""
		r["audio_file"], r["audio_hash"] = "", ""
	}
	src, err := relativeRecording(id, r.S("source_path"), a)
	if err != nil {
		if x.recordings[id].audio != filepath.Base(r.S("source_path")) {
			x.skip(id, "", "attachment", "invalid", 0)
		}
		src = ""
	}
	r["source_path"], r["source_key"] = src, ""
	if a != "" {
		x.required["recordings/"+id+"/"+a] = true
	}
	if src != "" {
		x.required[src] = true
	}
	return nil
}

// A dangling reference is permitted only if the exporter explicitly reported
// the omission. Never accept a missing payload just because it is optional.
func (m *libraryManifest) omissions() (map[string]bool, error) {
	omitted := map[string]bool{}
	for _, sk := range m.Skipped {
		if sk.File == "" {
			if sk.Incomplete {
				return nil, errArchive
			}
			continue
		}
		if !archivePath(sk.File) || sk.File == "database.jsonl" || sk.File == "settings.json" || (m.Files[sk.File] != "") != sk.Incomplete {
			return nil, errArchive
		}
		omitted[sk.File] = true
	}
	return omitted, nil
}
func validAuxiliary(name string, b []byte) bool {
	switch name {
	case "live-voices.json":
		var bank LiveVoices
		return json.Unmarshal(b, &bank) == nil && bank != nil
	case "inputs":
		return slices.Contains([]string{"mic", "system", "both", "mic,live", "system,live", "both,live"}, string(b))
	}
	return json.Valid(b)
}

func sameArchiveFile(a, b fs.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode()
}
func (item archiveFile) unchanged(root *os.Root) bool {
	fi, e := root.Lstat(filepath.FromSlash(item.name))
	return e == nil && sameArchiveFile(item.info, fi)
}

// Delay creating a ZIP entry until the first successful write. A late read
// error on a non-seekable output leaves a checksummed fragment. The manifest
// marks it incomplete and the importer verifies and discards it.
type attachmentWriter struct {
	open   func() (io.Writer, error)
	writer io.Writer
}

func (w *attachmentWriter) Write(b []byte) (int, error) {
	if w.writer == nil {
		var err error
		w.writer, err = w.open()
		if err != nil {
			return 0, errors.Join(ErrArchiveWrite, err)
		}
	}
	n, e := w.writer.Write(b)
	if e != nil {
		return n, errors.Join(ErrArchiveWrite, e)
	}
	if n != len(b) {
		return n, errors.Join(ErrArchiveWrite, io.ErrShortWrite)
	}
	return n, nil
}

// Validate small preferences with the same rules used at restore time. Audio
// stays on the streaming path, including the recorder's canonical PCM WAV.
func (t *transfer) copyAttachment(w io.Writer, f *os.File, item archiveFile) error {
	name := item.name
	size := item.info.Size()
	if size == 0 {
		return os.ErrInvalid
	}
	if name == "inputs" || name == "live-voices.json" || path.Base(name) == "live-map.json" || path.Base(name) == "diarization.json" {
		if size > 32<<20 {
			return os.ErrInvalid
		}
		b, e := io.ReadAll(io.LimitReader(f, size))
		if e != nil {
			return e
		}
		if !validAuxiliary(name, b) {
			return os.ErrInvalid
		}
		return t.copy(w, bytes.NewReader(b))
	}
	if strings.HasPrefix(name, "recordings/") && path.Base(name) == "audio.wav" {
		wav, e := readWAVHeader(f)
		var sizeField [4]byte
		if e != nil || wav.frames <= 0 || wav.rate != 16000 {
			return os.ErrInvalid
		}
		if _, e = f.ReadAt(sizeField[:], wav.offset-4); e != nil || int64(binary.LittleEndian.Uint32(sizeField[:])) > size-wav.offset {
			return os.ErrInvalid
		}
	}
	return t.copyEntry(w, f, item)
}

func (x *archiveInventory) settings(root *os.Root) ([]byte, *archiveFile, error) {
	const name = "settings.json"
	info, e := root.Lstat(name)
	var item *archiveFile
	var s Settings
	if e == nil && info.Mode().IsRegular() && info.Size() <= 32<<20 {
		item = &archiveFile{name, info}
		s, e = readSettings()
		if !item.unchanged(root) {
			return nil, nil, ErrArchiveChanged
		}
	} else if errors.Is(e, fs.ErrNotExist) {
		s, e = readSettings()
	} else {
		e = os.ErrInvalid
	}
	if e == nil {
		for key := range s.VoiceNames {
			if !archiveComponent(key) {
				delete(s.VoiceNames, key)
				x.skip("", "", "voice", "invalid", 0)
			}
		}
		raw, err := portableSettings(s)
		if err == nil && len(raw) <= 32<<20 {
			return raw, item, nil
		}
	}
	x.skip("", "", "settings", "invalid", 0)
	s = defaults()
	s.Agent = "off"
	raw, err := portableSettings(s)
	return raw, item, err
}

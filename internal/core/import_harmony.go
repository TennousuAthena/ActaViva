//go:build harmony || mobile

package core

import (
	"os"
	"path/filepath"
	"strings"

	"actaviva/internal/i18n"
)

// ImportLines commits an offline transcript with its searchable lines.
func ImportLines(fields F, lines []Line) (string, error) { return insertRec(fields, lines) }

// ImportWave takes ownership of a normalized file in the app's private inbox.
func ImportWave(path, title, folder string) (string, error) {
	return importWave(path, title, folder, "")
}

// ImportPickedWave keeps the source hash for the picker's duplicate check,
// while playback and transcription use the native decoder's private WAV.
func ImportPickedWave(path, original, title, folder string) (string, error) {
	hash, err := fileHash(original)
	if err != nil {
		return "", err
	}
	return importWave(path, title, folder, hash)
}

func importWave(path, title, folder, sourceHash string) (string, error) {
	w, err := openWAV(path)
	if err != nil {
		return "", i18n.Error("无法读取音频：%v", err)
	}
	w.f.Close()
	if w.frames <= 0 {
		return "", ErrSilent
	}
	id, err := reserveRecording()
	if err != nil {
		return "", err
	}
	dir := RecDir(id)
	dest := filepath.Join(dir, "audio.wav")
	if err = copyFile(path, dest); err == nil {
		fields := F{"id": id, "title": title, "kind": "auto", "status": "ready", "source_path": dest, "source_hash": sourceHash, "source_name": title + ".wav", "audio_file": "audio.wav", "duration": w.duration(), "language": CanonicalLanguage(LoadSettings().Language), "folder": folder, "recorded_at": NowISO()}
		queueWave(fields)
		_, err = InsertRec(fields)
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	if WaveQueue {
		Queue.Kick()
		changed(id)
	}
	_ = os.Remove(path)
	return id, nil
}

// ExistingImport compares the picker's single authorized file with matching
// sandbox copies. Never keep the picker URI or read a JSON source_file.
func ExistingImport(name string, transcript bool) (string, error) {
	file, incoming := "audio.wav", "incoming.wav"
	if transcript {
		file, incoming = "transcript.json", "incoming.json"
	} else {
		name = strings.TrimSuffix(name, filepath.Ext(name)) + ".wav"
	}
	rows, err := DB.Q("SELECT id FROM recordings WHERE source_name=? ORDER BY recorded_at DESC", name)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	path := filepath.Join(Home, incoming)
	in, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	var hash string
	for _, candidate := range rows {
		id := candidate.S("id")
		if !filepath.IsLocal(id) || id != filepath.Base(id) || id == "." {
			continue
		}
		p := filepath.Join(RecDir(id), file)
		st, err := os.Lstat(p)
		if err != nil || !st.Mode().IsRegular() || st.Size() != in.Size() {
			continue
		}
		if hash == "" {
			hash, err = fileHash(path)
			if err != nil {
				return "", err
			}
		}
		if stored, err := fileHash(p); err == nil && hash == stored {
			return id, nil
		}
	}
	return "", nil
}

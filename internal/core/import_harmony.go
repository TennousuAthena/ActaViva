//go:build harmony

package core

import (
	"os"
	"path/filepath"

	"actaviva/internal/i18n"
)

// ImportLines commits an offline transcript with its searchable lines.
func ImportLines(fields F, lines []Line) (string, error) { return insertRec(fields, lines) }

// ImportWave takes ownership of a normalized file in the app's private inbox.
func ImportWave(path, title, folder string) (string, error) {
	w, err := openWAV(path)
	if err != nil {
		return "", i18n.Error("无法读取音频：%v", err)
	}
	w.f.Close()
	if w.frames <= 0 {
		return "", ErrSilent
	}
	id := NewID()
	dir := RecDir(id)
	if err = os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, "audio.wav")
	if err = os.Rename(path, dest); err == nil {
		_, err = InsertRec(F{"id": id, "title": title, "kind": "auto", "status": "ready", "source_path": dest, "source_name": title + ".wav", "audio_file": "audio.wav", "duration": w.duration(), "folder": folder, "recorded_at": NowISO()})
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return id, nil
}

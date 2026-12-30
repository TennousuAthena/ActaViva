package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// A PCM recorder appends samples as they arrive. Stream the tracks into a
// standard WAV without ever holding a meeting in RAM. Keep the source until
// the row exists, and journal its ID before writing anything to the library.
func finishPCM(ctx context.Context, dir string, m LiveMeta, started time.Time) (string, error) {
	if m.Recording == "" {
		var err error
		m.Recording, err = reserveRecording()
		if err != nil {
			return "", err
		}
		b, err := json.Marshal(m)
		if err != nil {
			return "", err
		}
		tmp := filepath.Join(dir, "live.json.tmp")
		if err = os.WriteFile(tmp, b, 0600); err != nil {
			return "", err
		}
		if err = os.Rename(tmp, filepath.Join(dir, "live.json")); err != nil {
			return "", err
		}
	}
	id := m.Recording
	if filepath.Base(id) != id || (len(id) != 12 && len(id) != 26) {
		return "", os.ErrInvalid
	}
	var tracks []*os.File
	closeTracks := func() {
		for _, f := range tracks {
			_ = f.Close()
		}
		tracks = nil
	}
	defer closeTracks()
	for i, name := range []string{"mic.pcm", "system.pcm"} {
		if (i == 0 && !m.Microphone) || (i == 1 && !m.System) {
			continue
		}
		f, err := os.Open(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		tracks = append(tracks, f)
	}
	if err := os.MkdirAll(RecDir(id), 0700); err != nil {
		return "", err
	}
	path := filepath.Join(RecDir(id), "audio.wav")
	size, err := mixPCM(ctx, path, tracks)
	closeTracks()
	if err != nil {
		_ = os.Remove(path)
		_ = os.Remove(RecDir(id))
		if errors.Is(err, ErrSilent) {
			_ = os.RemoveAll(dir)
		}
		return "", err
	}
	title := LiveTitle(started)
	fields := F{"id": id, "recorded_at": localISO(started), "title": title, "kind": "auto", "status": "ready", "source_name": title + ".wav", "audio_file": "audio.wav", "source_path": path, "duration": float64(size) / 32000, "language": CanonicalLanguage(LoadSettings().Language), "folder": m.Folder}
	if m.Title != "" {
		fields["title"], fields["title_locked"] = m.Title, 1
	}
	_, err = InsertRec(fields)
	if err != nil {
		return "", err
	}
	_ = os.RemoveAll(dir)
	return id, nil
}

func mixPCM(ctx context.Context, path string, tracks []*os.File) (int64, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	const block = 32000
	header := wavBytes(nil, 16000, 0, 0)
	if _, err = f.Write(header); err != nil {
		return 0, err
	}
	buf := make([]byte, block)
	out := make([]byte, block)
	var total int64
	audible := false
	for {
		if err = ctx.Err(); err != nil {
			return 0, err
		}
		clear(out)
		count := 0
		for _, src := range tracks {
			n, e := io.ReadFull(src, buf)
			if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
				return 0, e
			}
			n -= n % 2
			count = max(count, n)
			for i := 0; i < n; i += 2 {
				v := int(int16(binary.LittleEndian.Uint16(buf[i:]))) + int(int16(binary.LittleEndian.Uint16(out[i:])))
				if v != 0 {
					audible = true
				}
				binary.LittleEndian.PutUint16(out[i:], uint16(max(-32768, min(32767, v))))
			}
		}
		if count == 0 {
			break
		}
		total += int64(count)
		if total > 1<<32-44 {
			return 0, os.ErrInvalid
		}
		if _, err = f.Write(out[:count]); err != nil {
			return 0, err
		}
	}
	if !audible {
		return 0, ErrSilent
	}
	binary.LittleEndian.PutUint32(header[4:], uint32(total+36))
	binary.LittleEndian.PutUint32(header[40:], uint32(total))
	if _, err = f.WriteAt(header, 0); err != nil {
		return 0, err
	}
	if err = f.Sync(); err != nil {
		return 0, err
	}
	return total, f.Close()
}

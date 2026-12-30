package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	// A client with its own media engine runs the processing queue, which
	// makes the playback file. Without one the mix itself is what plays.
	queued := Media != nil
	name := "audio.wav"
	if queued {
		name = mixedSource
	}
	path := filepath.Join(RecDir(id), name)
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
	// Commit the interruption log alongside the audio before the row. If the
	// copy fails or the process dies, the original still belongs to the live folder.
	if data, readErr := os.ReadFile(filepath.Join(dir, interruptionFile)); readErr == nil {
		if err := os.WriteFile(filepath.Join(RecDir(id), interruptionFile), data, 0600); err != nil {
			return "", err
		}
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return "", readErr
	}
	title := LiveTitle(started)
	fields := F{"id": id, "recorded_at": localISO(started), "title": title, "kind": "auto", "status": "ready", "source_name": title + ".wav", "audio_file": name, "source_path": path, "duration": float64(size) / 32000, "language": CanonicalLanguage(LoadSettings().Language), "folder": m.Folder}
	if m.Title != "" {
		fields["title"], fields["title_locked"] = m.Title, 1
	}
	if queued {
		fields["status"], fields["audio_file"] = "queued", ""
	}
	var lines []Line
	if queued {
		lines, err = prepareLiveTurns(dir, id, float64(size)/32000, fields)
		if err != nil {
			return "", err
		}
	}
	queueWave(fields)
	_, err = insertRec(fields, lines)
	if err != nil {
		return "", err
	}
	_ = os.RemoveAll(dir)
	if queued || WaveQueue {
		if len(lines) > 0 {
			AutoFix(id)
		}
		Queue.Kick()
		changed(id)
	}
	return id, nil
}

const mixedSource = "source.wav"
const interruptionFile = "interruptions.json"

// RecordingInterruption keeps wall time separate from the sample clock. A
// missing end means capture was stopped or killed before it resumed.
type RecordingInterruption struct {
	Frame       int64    `json:"frame"`
	Interrupted float64  `json:"interrupted"`
	Resumed     *float64 `json:"resumed,omitempty"`
}

func RecordingInterruptions(id string) []RecordingInterruption {
	var gaps []RecordingInterruption
	if data, err := os.ReadFile(filepath.Join(RecDir(id), interruptionFile)); err == nil {
		if json.Unmarshal(data, &gaps) != nil {
			return nil
		}
	}
	return gaps
}

// DropMix frees the uncompressed mix of a recording made here once its
// playback file is known to be whole: an hour is 115 MB against 29 MB. From
// then on the playback file is the source.
func DropMix(id string) {
	rec := GetRec(id)
	if rec == nil || rec.Status != "ready" || rec.AudioHash == "" {
		return
	}
	path, audio := filepath.Join(RecDir(id), mixedSource), filepath.Join(RecDir(id), "audio.m4a")
	if rec.SourcePath != path || !isFile(path) || usablePlayback(audio, rec.AudioHash) <= 0 {
		return
	}
	if err := UpdateRec(id, F{"source_path": audio, "source_hash": rec.AudioHash}); err != nil {
		return
	}
	_ = os.Remove(path)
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

const liveTurnsFile = "live-turns.json"

type confirmedTurns struct {
	Turns    []LiveLine `json:"turns"`
	Complete bool       `json:"complete"`
}

// StageLiveTurns journals confirmed speech for FinishLive, including a later
// retry after process termination. No draft or speaker vector is persisted.
func StageLiveTurns(dir string, turns []LiveLine, complete bool) error {
	if filepath.Dir(dir) != LiveRoot() || len(turns) == 0 {
		return os.ErrInvalid
	}
	data, err := json.Marshal(confirmedTurns{turns, complete})
	if err != nil {
		return err
	}
	return writePrivate(filepath.Join(dir, liveTurnsFile), data)
}

// A complete preview enters the same transaction as the new recording. A
// gap leaves a separate, unindexed preview and a normal transcription job.
func prepareLiveTurns(dir, id string, duration float64, fields F) ([]Line, error) {
	data, err := os.ReadFile(filepath.Join(dir, liveTurnsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var speech confirmedTurns
	if err = json.Unmarshal(data, &speech); err != nil {
		return nil, err
	}
	if len(speech.Turns) == 0 {
		return nil, nil
	}
	complete := speech.Complete
	if _, err = os.Stat(filepath.Join(dir, interruptionFile)); !errors.Is(err, os.ErrNotExist) {
		complete = false
	}
	lines := make([]Line, 0, len(speech.Turns))
	names := map[string]string{}
	for i, t := range speech.Turns {
		if t.Index != i || t.Start < 0 || t.End < t.Start || t.End > duration || (i > 0 && t.Start < speech.Turns[i-1].Start) || strings.TrimSpace(t.Text) == "" {
			complete = false
		}
		lines = append(lines, Line{Idx: i, Start: t.Start, End: t.End, Text: t.Text, Speaker: t.Speaker})
		if t.Speaker >= 0 && t.Name != "" {
			names[strconv.Itoa(t.Speaker)] = t.Name
		}
	}
	if topics := LiveOutline(speech.Turns); len(topics) > 0 {
		if err = writeLiveOutline(id, topics); err != nil {
			return nil, err
		}
	}
	if !complete {
		speech.Complete = false
		data, err = json.Marshal(speech)
		if err != nil {
			return nil, err
		}
		return nil, writePrivate(filepath.Join(RecDir(id), liveTurnsFile), data)
	}
	fields["stages"], fields["speakers"] = importedStages, names
	return lines, nil
}

func PartialLiveTurns(id string) []LiveLine {
	var speech confirmedTurns
	if data, err := os.ReadFile(filepath.Join(RecDir(id), liveTurnsFile)); err == nil && json.Unmarshal(data, &speech) == nil && !speech.Complete {
		return speech.Turns
	}
	return nil
}

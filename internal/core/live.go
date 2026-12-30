package core

// Recording from this Mac. While it records, a recording lives in a folder
// of its own (live/<when it started>/): the microphone's track, mic.aac, and
// the system's, system.aac, each written as the sound comes so a crash
// keeps them. Once it stops, the two become one file of the library, which
// the queue transcribes as any other.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The silence policy shared by native recorders. Levels are RMS fractions
// of full scale. Time excludes pauses.
const (
	SilenceAfter     = 10 * time.Minute
	SilenceCountdown = 60 * time.Second
	SpeechLevel      = 0.02
)

// LiveMeta is what a live folder says about its recording.
type LiveMeta struct {
	// PCM16 marks a native 16 kHz mono recorder. Desktop tracks are AAC.
	PCM16      bool   `json:"pcm16,omitempty"`
	Started    string `json:"started"`
	Microphone bool   `json:"microphone"`
	System     bool   `json:"system"`
	// Folder is the library's folder it goes into.
	Folder string `json:"folder,omitempty"`
	// A user title belongs to the recording, never to its file path.
	Title string `json:"title,omitempty"`
	// Recording is the recording of the library made from the folder: once
	// set, the folder is only left to remove.
	Recording string `json:"recording,omitempty"`
}

// ErrSilent is a recording with no sound in it.
var ErrSilent = i18n.Error("未录到声音")

// LiveRoot is the folder of recordings being made.
func LiveRoot() string { return filepath.Join(Home, "live") }

// NewLive makes the folder of a recording that starts now.
func NewLive(meta LiveMeta) (string, error) {
	lock, err := transferLock()
	if err != nil {
		return "", err
	}
	defer lock.Close()
	now := time.Now()
	if meta.Started == "" {
		meta.Started = localISO(now)
	}
	dir := filepath.Join(LiveRoot(), now.Format("20060102-150405"))
	for i := 2; isDir(dir); i++ {
		dir = filepath.Join(LiveRoot(), fmt.Sprintf("%s-%d", now.Format("20060102-150405"), i))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	raw, _ := json.MarshalIndent(meta, "", "  ")
	return dir, os.WriteFile(filepath.Join(dir, "live.json"), raw, 0o644)
}

// PendingLive lists the folders of recordings left unfinished, as when the
// app quit or crashed while it recorded, oldest first; except is the one
// recording now.
func PendingLive(except string) []string {
	entries, _ := os.ReadDir(LiveRoot())
	out := []string{}
	for _, e := range entries {
		dir := filepath.Join(LiveRoot(), e.Name())
		if e.IsDir() && dir != except {
			out = append(out, dir)
		}
	}
	sort.Strings(out)
	return out
}

// LiveTitle is a recording's name until its notes give it one:
// 录音 12月25日 14:05.
func LiveTitle(started time.Time) string {
	return tr("录音 %d月%d日 %02d:%02d", started.Month(), started.Day(), started.Hour(), started.Minute())
}

// A crash between naming and stopping must not lose the name or the tracks.
func NameLive(dir, title string) error {
	path := filepath.Join(dir, "live.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var meta LiveMeta
	if err = json.Unmarshal(raw, &meta); err != nil {
		return err
	}
	meta.Title = title
	raw, err = json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", raw, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// FinishLive makes a recording of the library from a live folder: its
// tracks mixed into one file, which the queue then transcribes. heard says
// which tracks have more than silence, when the recorder knows ("mic",
// "system"); nil measures them. It returns the new recording's ID and
// removes the folder; a folder with no sound is removed with ErrSilent.
func FinishLive(ctx context.Context, dir string, heard map[string]bool) (string, error) {
	var meta LiveMeta
	metaPath := filepath.Join(dir, "live.json")
	if raw, err := os.ReadFile(metaPath); err == nil {
		_ = json.Unmarshal(raw, &meta)
	}
	if meta.Recording != "" && GetRec(meta.Recording) != nil {
		_ = os.RemoveAll(dir)
		return meta.Recording, nil
	}
	started, ok := ParseTime(meta.Started)
	if !ok {
		started = time.Now()
		if st, err := os.Stat(dir); err == nil {
			started = st.ModTime()
		}
	}
	if meta.PCM16 {
		return finishPCM(ctx, dir, meta, started)
	}
	tracks := []string{}
	for _, name := range []string{"system", "mic"} {
		p := filepath.Join(dir, name+".aac")
		if st, err := os.Stat(p); err != nil || st.Size() < 1024 || ProbeDuration(p) < 0.5 {
			continue
		}
		sound, known := heard[name]
		if !known {
			sound = hasSound(ctx, p)
		}
		if sound {
			tracks = append(tracks, p)
		}
	}
	if len(tracks) == 0 {
		logf("live %s: no sound, removed", filepath.Base(dir))
		_ = os.RemoveAll(dir)
		return "", ErrSilent
	}
	// Localized dates such as 12/25 belong in the title, never in a path.
	title := LiveTitle(started)
	out := filepath.Join(dir, SafeFilename(title)+".m4a")
	if err := mixTracks(ctx, tracks, out); err != nil {
		return "", err
	}
	id, err := AddMedia(out, "auto", meta.Title, true, 0)
	if err != nil {
		return "", err
	}
	meta.Recording = id
	if raw, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = os.WriteFile(metaPath, raw, 0o644)
	}
	if meta.Title != "" {
		title = meta.Title
	}
	if err := UpdateRec(id, F{"recorded_at": localISO(started), "title": title}); err != nil {
		return id, err
	}
	FileNew([]string{id}, meta.Folder)
	logf("live %s: recording %s from %d track(s), %.0f s", filepath.Base(dir), id, len(tracks), ProbeDuration(filepath.Join(RecDir(id), "source.m4a")))
	_ = os.RemoveAll(dir)
	Queue.Kick()
	changed(id)
	return id, nil
}

// mixTracks puts the tracks into one mono file: a track alone is only
// rewrapped; two are added, the microphone and the Mac's sound being
// different voices, and kept from clipping.
func mixTracks(ctx context.Context, tracks []string, out string) error {
	args := []string{}
	for _, t := range tracks {
		args = append(args, "-i", t)
	}
	if len(tracks) == 1 {
		args = append(args, "-vn", "-c:a", "copy")
	} else {
		args = append(args, "-filter_complex",
			"amix=inputs=2:duration=longest:dropout_transition=0:normalize=0,alimiter=limit=0.97:level=false",
			"-ac", "1", "-ar", "48000", "-c:a", "aac", "-b:a", "96k")
	}
	args = append(args, "-movflags", "+faststart")
	if err := convert(ctx, out, func() error { return Media.M4A(ctx, tracks, out, 96) }, args...); err != nil {
		return i18n.Error("录音合成失败：%v", err)
	}
	return nil
}

// hasSound says whether a file has more than silence: its loudest sample
// above -60 dB. One nothing here reads is taken to have.
func hasSound(ctx context.Context, path string) bool {
	tmp, err := os.CreateTemp("", "actaviva-*.wav")
	if err != nil {
		return true
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := toWAV(ctx, path, tmp.Name(), 16000, 0, 0); err != nil {
		return true
	}
	w, err := openWAV(tmp.Name())
	if err != nil {
		return true
	}
	defer w.f.Close()
	return float64(loudest(io.NewSectionReader(w.f, w.offset, 2*w.frames))) > 32.768
}

package core

// Reading and making sound files. On a Mac the system does it
// (modules/media, AVFoundation); what it can't read, and everything on other
// systems, goes to ffmpeg when this computer has one. What is PCM already is
// cut, joined and measured here.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MediaEngine is the system's own way with sound files (modules/media).
type MediaEngine interface {
	// Probe says what a file holds; it fails when the system can't read it.
	Probe(ctx context.Context, path string) (MediaInfo, error)
	// WAV writes a file's sound as mono 16-bit PCM at a rate: from from
	// seconds, for seconds, or to the end when seconds is 0.
	WAV(ctx context.Context, src, dst string, rate int, from, seconds float64) error
	// M4A writes one file's sound, or several added up from their starts,
	// as mono AAC.
	M4A(ctx context.Context, srcs []string, dst string, kbps int) error
}

// MediaInfo is what a media file holds.
type MediaInfo struct {
	Audio   bool
	Seconds float64
	Created time.Time
}

// Media is the engine, set by package main once it starts; nil off macOS.
var Media MediaEngine

// findTool looks up ffmpeg or ffprobe; "" when this computer has none.
// ACTAVIVA_NO_FFMPEG=1 has it look as if there were none.
var findTool = func(name string) string {
	if os.Getenv("ACTAVIVA_NO_FFMPEG") != "" {
		return ""
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// HasFFmpeg says whether files the system can't read can be imported.
func HasFFmpeg() bool { return findTool("ffmpeg") != "" }

// ErrNeedsFFmpeg is a file only ffmpeg reads, on a computer without it.
var ErrNeedsFFmpeg = i18n.Error("需要安装 FFmpeg")

var errNoSound = i18n.Error("此文件不含音频")

// CheckMedia says whether a file can be imported here: that the system, or
// ffmpeg, reads its sound.
func CheckMedia(ctx context.Context, path string) error {
	if Media != nil {
		if info, err := Media.Probe(ctx, path); err == nil {
			if info.Audio {
				return nil
			}
			// The system may not know the format of its sound.
			if !HasFFmpeg() {
				return errNoSound
			}
		}
	}
	if !HasFFmpeg() {
		return i18n.Error("%s 格式%v", strings.ToLower(filepath.Ext(path)), ErrNeedsFFmpeg)
	}
	return nil
}

// convert runs the system's way, then ffmpeg's where that fails and ffmpeg
// is there. Neither leaves a half-made file.
func convert(ctx context.Context, dst string, native func() error, args ...string) error {
	var err error
	if Media != nil {
		if err = native(); err == nil || ctx.Err() != nil {
			return err
		}
	}
	tool := findTool("ffmpeg")
	if tool == "" {
		if err != nil {
			return err
		}
		return ErrNeedsFFmpeg
	}
	if _, err := run(ctx, tool, append([]string{"-y", "-v", "error"}, append(args, dst)...), nil, ""); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

// toWAV writes a file's sound as a mono 16-bit PCM WAV at a rate: from from
// seconds, for seconds, or to the end when seconds is 0.
func toWAV(ctx context.Context, src, dst string, rate int, from, seconds float64) error {
	args := []string{}
	if from > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", from))
	}
	args = append(args, "-i", src, "-vn")
	if seconds > 0 {
		args = append(args, "-t", fmt.Sprintf("%.3f", seconds))
	}
	args = append(args, "-ac", "1", "-ar", strconv.Itoa(rate), "-c:a", "pcm_s16le", "-f", "wav")
	return convert(ctx, dst, func() error { return Media.WAV(ctx, src, dst, rate, from, seconds) }, args...)
}

// toM4A writes a file's sound as a mono AAC file, its index first.
func toM4A(ctx context.Context, src, dst string, kbps int) error {
	return convert(ctx, dst, func() error { return Media.M4A(ctx, []string{src}, dst, kbps) },
		"-i", src, "-vn", "-ac", "1", "-c:a", "aac", "-b:a", fmt.Sprintf("%dk", kbps), "-movflags", "+faststart")
}

// mediaInfo is a file's length and when it was made, zero when nothing here
// can tell.
func mediaInfo(path string) MediaInfo {
	if Media != nil {
		if info, err := Media.Probe(context.Background(), path); err == nil && info.Audio {
			return info
		}
	}
	tool := findTool("ffprobe")
	if tool == "" {
		return MediaInfo{}
	}
	out, err := exec.Command(tool, "-v", "error", "-show_entries",
		"format=duration:format_tags=creation_time,com.apple.quicktime.creationdate", "-of", "json", path).Output()
	if err != nil {
		return MediaInfo{}
	}
	var v struct {
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if json.Unmarshal(out, &v) != nil {
		return MediaInfo{}
	}
	info := MediaInfo{Audio: true}
	info.Seconds, _ = strconv.ParseFloat(v.Format.Duration, 64)
	raw := v.Format.Tags["com.apple.quicktime.creationdate"]
	if raw == "" {
		raw = v.Format.Tags["creation_time"]
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05-0700", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			info.Created = t
			break
		}
	}
	return info
}

// MARK: - PCM

// Keep the 1024-sample packet boundaries used to make existing voiceprints,
// independent of the local FFmpeg version.
const packet = 1024

// cutPackets is what `ffmpeg -i wav -ss from -to to -c copy` keeps of a
// WAV: whole packets, from the first that starts at from or later until one
// starts at to or later, from and to being to the hundredth of a second.
func (w *wavFile) cutPackets(from, to float64) ([]byte, error) {
	hundredths := func(t float64) int64 { return int64(math.Round(t * 100)) }
	first := func(h int64) int64 {
		n := h * int64(w.rate) // in hundredths of a sample
		p := (n + packet*100 - 1) / (packet * 100)
		return min(p*packet, w.frames)
	}
	a, b := first(hundredths(from)), first(hundredths(to))
	return w.read(a, max(b, a))
}

// read is the samples from a to b.
func (w *wavFile) read(a, b int64) ([]byte, error) {
	a, b = max(0, min(a, w.frames)), max(0, min(b, w.frames))
	buf := make([]byte, 2*max(b-a, 0))
	if n, err := w.f.ReadAt(buf, w.offset+2*a); err != nil && (err != io.EOF || n < len(buf)) {
		return nil, err
	}
	return buf, nil
}

// saveWAV writes 16 kHz mono samples as a WAV.
func saveWAV(path string, frames []byte) error {
	return os.WriteFile(path, wavBytes(frames, 16000, 0, 0), 0o644)
}

// wavSamples are up to seconds of a WAV's samples at 16 kHz, all when
// seconds is 0; a file in another format is converted first.
func wavSamples(ctx context.Context, path string, seconds float64) ([]byte, error) {
	w, err := openWAV(path)
	if err != nil {
		tmp, err := os.CreateTemp("", "actaviva-*.wav")
		if err != nil {
			return nil, err
		}
		tmp.Close()
		defer os.Remove(tmp.Name())
		if err := toWAV(ctx, path, tmp.Name(), 16000, 0, seconds); err != nil {
			return nil, err
		}
		if w, err = openWAV(tmp.Name()); err != nil {
			return nil, err
		}
	}
	defer w.f.Close()
	n := w.frames
	if seconds > 0 {
		n = min(n, int64(math.Round(seconds*float64(w.rate))))
	}
	return w.read(0, n)
}

// loudest is the greatest sample of 16-bit PCM, 0 to 32768.
func loudest(r io.Reader) int {
	buf, top := make([]byte, 64<<10), 0
	for {
		n, err := io.ReadFull(r, buf)
		for i := 0; i+1 < n; i += 2 {
			v := int(int16(binary.LittleEndian.Uint16(buf[i:])))
			top = max(top, v, -v)
		}
		if err != nil {
			return top
		}
	}
}

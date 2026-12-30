// Package verify runs a minimal offline TinyASR check on synthetic Mandarin
// and Japanese WAV clips through both modules/tinyasr and internal/core to
// verify native library loading and cross-platform transcription parity.
package verify

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"actaviva/internal/core"
	"actaviva/modules/tinyasr"
)

const packRevision = "0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239"

type ClipResult struct {
	Name      string  `json:"name"`
	Seconds   float64 `json:"seconds"`
	ElapsedMs int64   `json:"elapsed_ms"`
	Segments  int     `json:"segments"`
	Text      string  `json:"text"`
}

type Report struct {
	Available    bool         `json:"available"`
	InitMs       int64        `json:"init_ms"`
	Clips        []ClipResult `json:"clips"`
	PeakRSSBytes uint64       `json:"peak_rss_bytes"`
}

// Run verifies library availability and transcribes Mandarin and Japanese
// 16 kHz mono PCM16 WAV clips via core.NewTiny and core.OpenTinyPreview.
func Run(ctx context.Context, packsDir, zhWAV, jaWAV string) (Report, error) {
	var rep Report
	rep.Available = tinyasr.Available()
	if !rep.Available {
		return rep, errors.New("tinyasr library not available")
	}

	home, err := os.MkdirTemp("", "actaviva-tinyasr-verify-")
	if err != nil {
		return rep, err
	}
	defer os.RemoveAll(home)

	dest := filepath.Join(home, "models", core.TinyModel, packRevision)
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return rep, err
	}
	for _, name := range []string{"silero_vad.onnx.gz", "tinylid.bin.gz", "zh.tzf.gz", "ja.tzf.gz"} {
		if err := copyFile(filepath.Join(packsDir, name), filepath.Join(dest, name)); err != nil {
			return rep, fmt.Errorf("stage %s: %w", name, err)
		}
	}

	prevHome, prevTiny := core.Home, core.NewTiny
	core.Home = home
	core.NewTiny = func(vad, lid []byte) (core.TinyRuntime, error) { return tinyasr.New(vad, lid) }
	defer func() { core.Home, core.NewTiny = prevHome, prevTiny }()

	t0 := time.Now()
	preview, err := core.OpenTinyPreview("auto")
	if err != nil {
		return rep, fmt.Errorf("OpenTinyPreview: %w", err)
	}
	defer preview.Close()
	rep.InitMs = time.Since(t0).Milliseconds()

	silence := make([]byte, 16000*2) // 1s trailing silence to flush final clause
	cases := []struct {
		name string
		wav  string
	}{
		{"zh_normal", zhWAV},
		{"ja_normal", jaWAV},
	}
	for _, tc := range cases {
		pcm, secs, err := readWAVPCM16(tc.wav)
		if err != nil {
			return rep, fmt.Errorf("%s: %w", tc.name, err)
		}
		buf := make([]byte, 0, len(pcm)+len(silence))
		buf = append(buf, pcm...)
		buf = append(buf, silence...)
		var segs []string
		start := time.Now()
		err = preview.Feed(ctx, buf, func(text string, _, _ int) {
			segs = append(segs, text)
		}, func(warn string) {
			segs = append(segs, "[WARN:"+warn+"]")
		})
		if err != nil {
			return rep, fmt.Errorf("%s feed: %w", tc.name, err)
		}
		rep.Clips = append(rep.Clips, ClipResult{
			Name:      tc.name,
			Seconds:   secs,
			ElapsedMs: time.Since(start).Milliseconds(),
			Segments:  len(segs),
			Text:      strings.Join(segs, ""),
		})
	}
	rep.PeakRSSBytes = peakRSSBytes()
	return rep, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func readWAVPCM16(path string) ([]byte, float64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(raw) < 44 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, 0, errors.New("not a RIFF WAVE file")
	}
	pos := 12
	var channels, bits uint16
	var rate uint32
	var data []byte
	for pos+8 <= len(raw) {
		id := string(raw[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		pos += 8
		if pos+size > len(raw) {
			break
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				channels = binary.LittleEndian.Uint16(raw[pos+2 : pos+4])
				rate = binary.LittleEndian.Uint32(raw[pos+4 : pos+8])
				bits = binary.LittleEndian.Uint16(raw[pos+14 : pos+16])
			}
		case "data":
			data = raw[pos : pos+size]
		}
		pos += size + (size & 1)
	}
	if channels != 1 || rate != 16000 || bits != 16 || len(data) < 2 {
		return nil, 0, fmt.Errorf("expected 16kHz mono 16-bit PCM WAV, got ch=%d rate=%d bits=%d len=%d", channels, rate, bits, len(data))
	}
	return data, float64(len(data)/2) / 16000, nil
}

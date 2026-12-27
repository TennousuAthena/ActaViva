package main

// The system's own reading and writing of sound files (modules/media), for
// the library.

import (
	"actaviva/internal/i18n"
	"context"
	"errors"
	"log"
	"math"
	"runtime"
	"time"

	"actaviva/internal/core"
	"actaviva/modules/media"
)

// startMedia hands the library the system's way with sound files; off macOS
// it goes without, and uses ffmpeg. Call it before anything imports.
func startMedia() {
	if runtime.GOOS != "darwin" {
		return
	}
	m, err := media.NewMedia()
	if err != nil {
		log.Printf("media: %v", err)
		return
	}
	core.Media = systemMedia{m}
}

type systemMedia struct{ m media.Media }

func (s systemMedia) Probe(ctx context.Context, path string) (core.MediaInfo, error) {
	i, err := s.m.Probe(ctx, path)
	if err != nil {
		return core.MediaInfo{}, mediaError(err)
	}
	info := core.MediaInfo{Audio: i.Audio, Seconds: i.Seconds}
	if i.Created > 0 {
		sec, frac := math.Modf(i.Created)
		info.Created = time.Unix(int64(sec), int64(frac*1e9))
	}
	return info, nil
}

func (s systemMedia) WAV(ctx context.Context, src, dst string, rate int, from, seconds float64) error {
	return mediaError(s.m.WAV(ctx, src, dst, rate, from, seconds))
}

func (s systemMedia) M4A(ctx context.Context, srcs []string, dst string, kbps int) error {
	return mediaError(s.m.M4A(ctx, srcs, dst, kbps))
}

// mediaError says what went wrong in the app's words.
func mediaError(err error) error {
	switch {
	case errors.Is(err, media.ErrUnreadable):
		return i18n.Error("无法读取此文件")
	case errors.Is(err, media.ErrNoAudio):
		return i18n.Error("此文件不含音频")
	case errors.Is(err, media.ErrWrite):
		return i18n.Error("无法写入音频，请检查磁盘空间")
	}
	return err
}

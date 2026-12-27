// Package media reads and writes sound with what macOS has (AVFoundation),
// for ActaViva: whether the system can read a file, its audio as a WAV, and AAC
// files made from it. So the usual formats (m4a, mp3, wav, aac, flac, aiff,
// caf, and the sound of mp4 and mov) need no ffmpeg.
package media

import (
	"context"

	"github.com/egoist/mygo/native"
)

// Media converts sound files. Each call streams: an hour of sound isn't held
// in memory. Canceling its context stops it, and leaves no output file.
//
//mygo:native
type Media interface {
	// Probe opens a file and decodes its first sound. It fails with
	// ErrUnreadable for a file the system can't read.
	Probe(ctx context.Context, path string) (Info, error)
	// WAV writes the sound of a file as a mono 16-bit PCM WAV at rate
	// samples a second: from from seconds, for seconds, or to the end when
	// seconds is 0. Channels are averaged; a video's enabled sound tracks
	// are added up.
	WAV(ctx context.Context, src, dst string, rate int, from, seconds float64) error
	// M4A writes the sound of one file, or of several added up from their
	// starts, as a mono AAC file with its index first: kbps at 44.1 or
	// 48 kHz, less where the source has less. Added sounds are kept from
	// clipping by a limiter.
	M4A(ctx context.Context, srcs []string, dst string, kbps int) error
}

// Info is what a file holds.
type Info struct {
	// Audio is false for a file the system reads that has no sound.
	Audio bool
	// Seconds is how long its sound is.
	Seconds float64
	// Created is when it was made, in Unix seconds, as the file says; 0
	// when it doesn't.
	Created float64
}

var (
	// ErrUnreadable is a file the system can't read.
	ErrUnreadable = native.NewError("unreadable")
	// ErrNoAudio is a file without sound.
	ErrNoAudio = native.NewError("no_audio")
	// ErrWrite is an output file that can't be written.
	ErrWrite = native.NewError("write")
)

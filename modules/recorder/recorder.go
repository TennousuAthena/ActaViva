// Package recorder records this Mac's sound for ActaViva: what a microphone
// hears and what the Mac plays (the sound of every other app, through a Core
// Audio process tap), each into an AAC file of its own that stays readable
// if the app stops abruptly. It records the way Cicada does
// (github.com/wquguru/cicada, Apache-2.0): the tap for the Mac's sound, the
// voice-processing unit for a microphone that keeps the speakers' sound out.
package recorder

import (
	"context"
	"io"

	"github.com/egoist/mygo/native"
)

// Recorder records one session at a time.
//
//mygo:native
type Recorder interface {
	// Access says whether the app may record a microphone and the sound of
	// other apps.
	Access() Access
	// AskMicrophone asks for the microphone, with the system's dialog the
	// first time, and says whether it may be used.
	AskMicrophone(ctx context.Context) (bool, error)
	// Microphones lists the microphones, the system's default first.
	Microphones() []Microphone
	// Start records into opts.Folder, mic.aac and system.aac, the sources
	// asked for. It fails with ErrBusy while a session records, and with
	// ErrNothing when neither source starts.
	Start(opts Options) error
	// SetPaused pauses or resumes the session: nothing is written while it
	// is paused, and the files go on where they left off.
	SetPaused(paused bool)
	// State says how the session goes. A source's level is the loudest it
	// was since the last call.
	State() State
	// ReadPreview drains the new mix for live transcription (16 kHz mono
	// signed little-endian PCM16). On pause only pre-pause audio remains.
	ReadPreview() []byte
	// Stop ends the session and closes its files.
	Stop() (Result, error)
	// MeetingApps lists the meeting apps (Zoom, 腾讯会议, Teams …) that use
	// a microphone now.
	//
	//mygo:mainthread
	MeetingApps() []App
	// OnLog calls f with a line for the app's log as sources start, change
	// and fail, until closed.
	OnLog(f func(line string)) io.Closer
}

// Permission is whether the system lets the app use something.
type Permission string

const (
	Granted Permission = "granted"
	Denied  Permission = "denied"
	// Unknown is not asked yet, or not told by the system.
	Unknown Permission = "unknown"
)

// Access is what the app may record.
type Access struct {
	Microphone Permission
	// System is the sound of other apps (系统音频录制 in System Settings).
	System Permission
}

// Microphone is an input device.
type Microphone struct {
	UID     string
	Name    string
	Default bool
}

// Options say what a session records, and where.
type Options struct {
	// Folder receives mic.aac and system.aac.
	Folder string
	// Microphone records a microphone: the one of MicrophoneUID, or the
	// system's default, followed as it changes, when that is empty.
	Microphone    bool
	MicrophoneUID string
	// System records the sound of every other app.
	System bool
	// Preview also makes the live mix available in memory.
	Preview bool
	// Plain records the microphone as it is. Otherwise it keeps out what
	// the speakers play, which the system's track has already.
	Plain bool
	// OnlyPIDs records only these processes, keeping their sound off the
	// speakers: for tests.
	OnlyPIDs []int
}

// Problem is what keeps a source from recording.
type Problem string

const (
	Working Problem = "ok"
	// NotAllowed is a source the user didn't allow.
	NotAllowed Problem = "denied"
	// Silent is a source that gives nothing but silence, as a muted
	// microphone does.
	Silent Problem = "silent"
	// Quiet is a source delivering buffers normally with no audible sound
	// right now (for example system audio while nothing plays).
	Quiet Problem = "quiet"
	// Failed is a source that couldn't start, or stopped.
	Failed Problem = "failed"
)

// Source is one of a session's two sources.
type Source struct {
	// On is a source the session records.
	On bool
	// Running is a source that delivers sound now.
	Running bool
	// Level is the loudest RMS since the last State, 0 to 1.
	Level float64
	// Heard is a source that gave more than silence.
	Heard bool
	// Device is the name of the device recorded.
	Device string
	// EchoCancel is a microphone that keeps the speakers' sound out.
	EchoCancel bool
	Problem    Problem
}

// State is how a session goes.
type State struct {
	Recording bool
	Paused    bool
	// Seconds recorded, pauses left out.
	Seconds    float64
	Microphone Source
	System     Source
}

// Result is what a session wrote.
type Result struct {
	Seconds float64
	// Microphone and System are the files written, "" for none.
	Microphone string
	System     string
	// MicrophoneHeard and SystemHeard say whether a file has more than
	// silence.
	MicrophoneHeard bool
	SystemHeard     bool
}

// App is a running app.
type App struct {
	BundleID string
	Name     string
}

var (
	// ErrBusy is a session recording already.
	ErrBusy = native.NewError("busy")
	// ErrNothing is a session with no source that started.
	ErrNothing = native.NewError("nothing")
	// ErrIdle is no session recording.
	ErrIdle = native.NewError("idle")
)

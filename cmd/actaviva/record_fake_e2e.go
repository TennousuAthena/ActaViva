//go:build e2e

package main

// A recorder for tests, in automation builds only: with
// ACTAVIVA_FAKE_RECORDER=<mic file>,<system file> it plays the two files into a
// recording, as fast as they play, instead of a microphone and the Mac's
// sound. The whole path (the card, the menu bar item, the end of a meeting,
// saving and transcribing) then runs without the permissions the real one
// needs. ACTAVIVA_FAKE_MEETING=<seconds> has a meeting app use the microphone
// for that long.

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"actaviva/internal/core"
	"actaviva/modules/recorder"
)

func init() {
	spec := os.Getenv("ACTAVIVA_FAKE_RECORDER")
	files := strings.Split(spec, ",")
	if spec == "" || len(files) != 2 {
		return
	}
	meeting, _ := strconv.ParseFloat(os.Getenv("ACTAVIVA_FAKE_MEETING"), 64)
	var micProblem, sysProblem recorder.Problem
	if raw := os.Getenv("ACTAVIVA_FAKE_PROBLEMS"); raw != "" {
		parts := strings.SplitN(raw, ",", 2)
		micProblem = recorder.Problem(strings.TrimSpace(parts[0]))
		if len(parts) > 1 {
			sysProblem = recorder.Problem(strings.TrimSpace(parts[1]))
		}
	}
	live.made = true
	live.rec = &fakeRecorder{mic: files[0], system: files[1], meeting: meeting, micProblem: micProblem, sysProblem: sysProblem}
}

type fakeRecorder struct {
	mic, system string
	meeting     float64
	micProblem  recorder.Problem
	sysProblem  recorder.Problem
	mu          sync.Mutex
	opts        recorder.Options
	cmds        map[string]*exec.Cmd
	levels      map[string][]byte
	tracks      [][]byte
	cursor      int
	started     time.Time
	pausedAt    time.Time
	pausedFor   time.Duration
	log         func(string)
}

func (f *fakeRecorder) Access() recorder.Access {
	return recorder.Access{Microphone: recorder.Granted, System: recorder.Granted}
}

func (f *fakeRecorder) AskMicrophone(ctx context.Context) (bool, error) { return true, nil }

func (f *fakeRecorder) Microphones() []recorder.Microphone {
	return []recorder.Microphone{{UID: "fake-mic", Name: "测试麦克风", Default: true}}
}

func (f *fakeRecorder) Start(opts recorder.Options) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cmds != nil {
		return recorder.ErrBusy
	}
	if !opts.Microphone && !opts.System {
		return recorder.ErrNothing
	}
	f.opts, f.cmds, f.levels = opts, map[string]*exec.Cmd{}, map[string][]byte{}
	f.tracks, f.cursor = nil, 0
	f.started, f.pausedAt, f.pausedFor = time.Now(), time.Time{}, 0
	for name, src := range map[string]string{"mic": f.mic, "system": f.system} {
		if (name == "mic" && !opts.Microphone) || (name == "system" && !opts.System) {
			continue
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-re", "-stream_loop", "-1", "-i", src, "-ac", "1", "-c:a", "aac", "-b:a", "64k",
			"-f", "adts", filepath.Join(opts.Folder, name+".aac"))
		if err := cmd.Start(); err != nil {
			return err
		}
		f.cmds[name] = cmd
		f.levels[name], _ = core.Loudness(src, "")
		if opts.Preview {
			if pcm, err := core.WAVSamples(context.Background(), src, 30); err == nil && len(pcm) > 0 {
				f.tracks = append(f.tracks, pcm)
			}
		}
	}
	return nil
}

func (f *fakeRecorder) SetPaused(paused bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if paused == !f.pausedAt.IsZero() || f.cmds == nil {
		return
	}
	sig := syscall.SIGCONT
	if paused {
		sig, f.pausedAt = syscall.SIGSTOP, time.Now()
	} else {
		f.pausedFor += time.Since(f.pausedAt)
		f.pausedAt = time.Time{}
	}
	for _, c := range f.cmds {
		_ = c.Process.Signal(sig)
	}
}

func (f *fakeRecorder) seconds() float64 {
	now := time.Now()
	if !f.pausedAt.IsZero() {
		now = f.pausedAt
	}
	return now.Sub(f.started).Seconds() - f.pausedFor.Seconds()
}

// Loop the same short fixtures as the AAC writers. The recording clock
// excludes pauses, so no samples advance while the recorder is paused.
func (f *fakeRecorder) ReadPreview() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cmds == nil || len(f.tracks) == 0 {
		return nil
	}
	end := int(f.seconds() * 16000)
	if f.pausedAt.IsZero() {
		end -= 3200
	}
	if end <= f.cursor {
		return nil
	}
	f.cursor = max(f.cursor, end-64000)
	out := make([]byte, 2*(end-f.cursor))
	for i := f.cursor; i < end; i++ {
		mix := 0
		for _, track := range f.tracks {
			mix += int(int16(binary.LittleEndian.Uint16(track[(i*2)%len(track):])))
		}
		binary.LittleEndian.PutUint16(out[2*(i-f.cursor):], uint16(min(32767, max(-32768, mix))))
	}
	f.cursor = end
	return out
}

func (f *fakeRecorder) State() recorder.State {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cmds == nil {
		return recorder.State{}
	}
	t := f.seconds()
	src := func(name string, on bool) recorder.Source {
		if !on {
			return recorder.Source{Problem: recorder.Working}
		}
		level := 0.0
		// Once the meeting is over, nobody is heard: the end of a meeting can be tried.
		over := f.meeting > 0 && t > f.meeting+2
		if l := f.levels[name]; len(l) > 0 && f.pausedAt.IsZero() && !over {
			// The files loop; 255 is their loud speech, about -24 dB.
			level = float64(l[int(t*25)%len(l)]) / 255 * 0.06
		}
		device := "系统音频"
		prob := f.sysProblem
		if name == "mic" {
			device = "测试麦克风"
			prob = f.micProblem
		}
		if prob == "" || !f.pausedAt.IsZero() {
			prob = recorder.Working
		}
		return recorder.Source{On: true, Running: prob != recorder.Failed, Level: math.Min(1, level), Heard: true, Device: device, EchoCancel: name == "mic", Problem: prob}
	}
	return recorder.State{Recording: true, Paused: !f.pausedAt.IsZero(), Seconds: t,
		Microphone: src("mic", f.opts.Microphone), System: src("system", f.opts.System)}
}

func (f *fakeRecorder) Stop() (recorder.Result, error) {
	f.mu.Lock()
	cmds := f.cmds
	f.cmds = nil
	secs := f.seconds()
	opts := f.opts
	f.mu.Unlock()
	if cmds == nil {
		return recorder.Result{}, recorder.ErrIdle
	}
	res := recorder.Result{Seconds: secs}
	for name, c := range cmds {
		_ = c.Process.Signal(syscall.SIGCONT)
		_ = c.Process.Signal(os.Interrupt)
		_ = c.Wait()
		p := filepath.Join(opts.Folder, name+".aac")
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if name == "mic" {
			res.Microphone, res.MicrophoneHeard = p, true
		} else {
			res.System, res.SystemHeard = p, true
		}
	}
	if res.Microphone == "" && res.System == "" {
		return res, errors.New("fake: nothing written")
	}
	return res, nil
}

func (f *fakeRecorder) MeetingApps() []recorder.App {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cmds == nil || f.meeting <= 0 || f.seconds() > f.meeting {
		return nil
	}
	return []recorder.App{{BundleID: "com.tencent.meeting", Name: "腾讯会议"}}
}

func (f *fakeRecorder) OnLog(fn func(line string)) io.Closer {
	f.log = fn
	return io.NopCloser(nil)
}

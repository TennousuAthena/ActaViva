package core

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// Cutting a WAV here gives the bytes ffmpeg's -c copy does, so a voice is
// matched on the same audio as before.
func TestCutPacketsAsFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg to compare with")
	}
	dir := t.TempDir()
	rnd := rand.New(rand.NewSource(3))
	frames := make([]byte, 2*(16000*20+317))
	for i := range frames {
		frames[i] = byte(rnd.Intn(256))
	}
	path := filepath.Join(dir, "a.wav")
	if err := saveWAV(path, frames); err != nil {
		t.Fatal(err)
	}
	w, err := openWAV(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.f.Close()
	end := w.duration()
	cuts := [][2]float64{{0, 1}, {0, end + 1}, {1.024, 2.048}, {1.02, 2.05}, {end - 0.5, end}, {end - 0.01, end}, {3.2, 3.21}}
	for range 60 {
		a := rnd.Float64() * end
		cuts = append(cuts, [2]float64{math.Round(a*1000) / 1000, math.Round((a+rnd.Float64()*4)*1000) / 1000})
	}
	// Older ffmpeg cuts copied packets at other samples.
	if v, _ := exec.Command("ffmpeg", "-version").Output(); len(v) > 0 {
		if m := regexp.MustCompile(`ffmpeg version n?(\d+)\.`).FindSubmatch(v); m != nil {
			if major, _ := strconv.Atoi(string(m[1])); major < 5 {
				t.Skipf("ffmpeg %d cuts differently", major)
			}
		}
	}
	differ := 0
	for i, c := range cuts {
		out := filepath.Join(dir, fmt.Sprintf("%d.wav", i))
		if b, err := exec.Command("ffmpeg", "-y", "-v", "error", "-i", path, "-ss", fmt.Sprintf("%.2f", c[0]), "-to", fmt.Sprintf("%.2f", c[1]),
			"-c", "copy", out).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		want := []byte{}
		if o, err := openWAV(out); err == nil {
			want, _ = o.read(0, o.frames)
			o.f.Close()
		}
		got, err := w.cutPackets(c[0], c[1])
		if err != nil || !bytes.Equal(got, want) {
			differ++
			t.Errorf("%.3f to %.3f: %d samples, ffmpeg %d (%v)", c[0], c[1], len(got)/2, len(want)/2, err)
		}
	}
	t.Logf("%d cuts, %d differ", len(cuts), differ)
}

// Without the system's decoder and without ffmpeg, a file is refused when
// it is imported, and says what it needs.
func TestNeedsFFmpeg(t *testing.T) {
	tool, engine := findTool, Media
	t.Cleanup(func() { findTool, Media = tool, engine })
	Media = nil
	path := filepath.Join(t.TempDir(), "talk.MKV")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	findTool = func(string) string { return "" }
	err := CheckMedia(t.Context(), path)
	if !errors.Is(err, ErrNeedsFFmpeg) || err.Error() != ".mkv 格式需要安装 FFmpeg" {
		t.Errorf("without ffmpeg: %v", err)
	}
	findTool = func(string) string { return "/usr/bin/true" }
	if err := CheckMedia(t.Context(), path); err != nil {
		t.Errorf("with ffmpeg: %v", err)
	}
}

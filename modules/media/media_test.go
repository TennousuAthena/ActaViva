package media

import (
	"encoding/binary"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The formats the system reads come out as ffmpeg has them, from files
// ffmpeg makes. It runs where the module is built and ffmpeg is there.
func engine(t *testing.T) Media {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("AVFoundation is on macOS only")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg to compare with")
	}
	m, err := NewMedia()
	if err != nil {
		t.Skipf("the module isn't built: %v", err)
	}
	return m
}

func ffmpeg(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %v: %v\n%s", args, err, out)
	}
}

func samples(t *testing.T, path string) []float64 {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(string(b), "data")
	b = b[i+8:]
	out := make([]float64, len(b)/2)
	for i := range out {
		out[i] = float64(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	return out
}

// alike is the best correlation of b with a over small shifts, the shift,
// and how much louder b is, in dB.
func alike(a, b []float64, most int) (corr float64, shift int, db float64) {
	corr = -1
	for s := -most; s <= most; s++ {
		var ab, aa, bb float64
		for i := range a {
			if j := i + s; j >= 0 && j < len(b) {
				ab += a[i] * b[j]
				aa += a[i] * a[i]
				bb += b[j] * b[j]
			}
		}
		if c := ab / math.Sqrt(aa*bb+1e-12); c > corr {
			corr, shift, db = c, s, 10*math.Log10((bb+1e-12)/(aa+1e-12))
		}
	}
	return
}

func TestFormats(t *testing.T) {
	m := engine(t)
	dir := t.TempDir()
	in := func(n string) string { return filepath.Join(dir, n) }
	// Noise-like sound with pauses, stereo, its channels different.
	ffmpeg(t, "-f", "lavfi", "-i", "aevalsrc='0.3*sin(2*PI*(200+40*t)*t)*(1+sin(5*t))|0.2*sin(2*PI*(310+25*t)*t)*(1+cos(3*t))':s=44100:d=6", in("src.wav"))
	video := []string{"-f", "lavfi", "-i", "testsrc=s=160x120:r=10:d=6", "-shortest"}
	made := []struct {
		name   string
		native bool
		args   []string
	}{
		{"a.wav", true, nil}, {"a.m4a", true, []string{"-c:a", "aac", "-b:a", "128k"}}, {"a.mp3", true, nil},
		{"a.aac", true, []string{"-c:a", "aac"}}, {"a.flac", true, nil}, {"a.aiff", true, nil}, {"a.caf", true, []string{"-c:a", "pcm_s16le"}},
		{"mono8k.wav", true, []string{"-ac", "1", "-ar", "8000"}},
		{"a.mp4", true, append(video, "-c:v", "mpeg4", "-c:a", "aac")}, {"a.mov", true, append(video, "-c:v", "mpeg4", "-c:a", "aac")},
		{"a.mkv", false, append(video, "-c:v", "mpeg4", "-c:a", "aac")}, {"a.webm", false, []string{"-c:a", "libopus"}},
		{"a.ogg", false, []string{"-c:a", "libopus"}}, {"a.wma", false, nil}, {"a.avi", false, append(video, "-c:v", "mpeg4", "-c:a", "mp3")},
	}
	for _, f := range made {
		ffmpeg(t, append(append([]string{"-i", in("src.wav")}, f.args...), in(f.name))...)
		info, err := m.Probe(t.Context(), in(f.name))
		if err != nil {
			t.Logf("%-10s the system can't read it: %v", f.name, err)
			if f.native {
				t.Errorf("%s should be read by the system", f.name)
			}
			continue
		}
		if err := m.WAV(t.Context(), in(f.name), in("n.wav"), 16000, 0, 0); err != nil {
			t.Errorf("%s: %v", f.name, err)
			continue
		}
		ffmpeg(t, "-i", in(f.name), "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", in("f.wav"))
		a, b := samples(t, in("f.wav")), samples(t, in("n.wav"))
		c, shift, db := alike(a, b, 800)
		t.Logf("%-10s %.3f s, %d samples (ffmpeg %d), correlation %.5f at %+d samples, %+.2f dB", f.name, info.Seconds, len(b), len(a), c, shift, db)
		// A film's sound starts within a millisecond of where ffmpeg has it.
		// An ADTS file (.aac) says nothing of the silence its encoder put
		// first: the system takes off Apple's 2112 samples, ffmpeg nothing.
		// A sound this high shows either in the correlation.
		if !info.Audio || math.Abs(info.Seconds-6) > 0.12 || c < 0.95 || math.Abs(db) > 0.3 || max(shift, -shift) > 780 {
			t.Errorf("%s: not what ffmpeg reads", f.name)
		}
	}
	// No sound, and no media at all.
	ffmpeg(t, "-f", "lavfi", "-i", "testsrc=s=160x120:r=10:d=1", "-c:v", "mpeg4", in("mute.mp4"))
	if info, err := m.Probe(t.Context(), in("mute.mp4")); err != nil || info.Audio {
		t.Errorf("a silent film: %+v, %v", info, err)
	}
	_ = os.WriteFile(in("junk.m4a"), []byte("not a sound"), 0o600)
	if _, err := m.Probe(t.Context(), in("junk.m4a")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("junk: %v", err)
	}
	// A stretch of it.
	if err := m.WAV(t.Context(), in("a.m4a"), in("cut.wav"), 16000, 2, 1.5); err != nil {
		t.Fatal(err)
	}
	ffmpeg(t, "-ss", "2", "-t", "1.5", "-i", in("a.m4a"), "-ac", "1", "-ar", "16000", in("cutf.wav"))
	c, shift, _ := alike(samples(t, in("cutf.wav")), samples(t, in("cut.wav")), 200)
	t.Logf("cut: %d samples, correlation %.5f at %+d", len(samples(t, in("cut.wav"))), c, shift)
	if n := len(samples(t, in("cut.wav"))); c < 0.99 || n < 23980 || n > 24000 {
		t.Error("the cut isn't what ffmpeg cuts")
	}
	// When it was made.
	ffmpeg(t, "-i", in("a.m4a"), "-c", "copy", "-metadata", "creation_time=2026-03-04T05:06:07Z", in("dated.m4a"))
	info, _ := m.Probe(t.Context(), in("dated.m4a"))
	if info.Created != 1772600767 {
		t.Errorf("created %.0f", info.Created)
	}
}

func TestM4A(t *testing.T) {
	m := engine(t)
	dir := t.TempDir()
	in := func(n string) string { return filepath.Join(dir, n) }
	// Two loud tracks as the recorder writes them, one shorter, which add
	// up to more than full scale.
	ffmpeg(t, "-f", "lavfi", "-i", "aevalsrc='0.8*sin(2*PI*220*t)*(0.5+0.5*sin(2*t))':s=48000:d=9", "-c:a", "aac", "-b:a", "64k", in("mic.aac"))
	ffmpeg(t, "-f", "lavfi", "-i", "aevalsrc='0.8*sin(2*PI*330*t)*(0.5+0.5*cos(3*t))':s=48000:d=6", "-c:a", "aac", "-b:a", "64k", in("sys.aac"))
	if err := m.M4A(t.Context(), []string{in("sys.aac"), in("mic.aac")}, in("n.m4a"), 96); err != nil {
		t.Fatal(err)
	}
	ffmpeg(t, "-i", in("sys.aac"), "-i", in("mic.aac"), "-filter_complex",
		"amix=inputs=2:duration=longest:dropout_transition=0:normalize=0,alimiter=limit=0.97:level=false", "-ac", "1", "-ar", "48000", "-c:a", "aac", "-b:a", "96k", in("f.m4a"))
	for _, n := range []string{"n", "f"} {
		ffmpeg(t, "-i", in(n+".m4a"), "-ac", "1", "-ar", "16000", in(n+".wav"))
	}
	a, b := samples(t, in("f.wav")), samples(t, in("n.wav"))
	c, shift, db := alike(a, b, 200)
	peak := 0.0
	for _, x := range b {
		peak = max(peak, math.Abs(x))
	}
	t.Logf("mix: %d samples (ffmpeg %d), correlation %.5f at %+d, %+.2f dB, peak %.3f", len(b), len(a), c, shift, db, peak)
	if c < 0.99 || max(len(a)-len(b), len(b)-len(a)) > 800 || peak >= 0.999 {
		t.Error("the mix isn't what ffmpeg mixes")
	}
	head := make([]byte, 64<<10)
	f, _ := os.Open(in("n.m4a"))
	n, _ := f.Read(head)
	f.Close()
	if i, j := strings.Index(string(head[:n]), "moov"), strings.Index(string(head[:n]), "mdat"); i < 0 || (j >= 0 && j < i) {
		t.Error("the index isn't first")
	}
	for _, rate := range []int{8000, 16000, 22050, 44100, 48000} {
		ffmpeg(t, "-f", "lavfi", "-i", "sine=f=300:d=3:r="+strconv.Itoa(rate), in("one.wav"))
		if err := m.M4A(t.Context(), []string{in("one.wav")}, in("one.m4a"), 64); err != nil {
			t.Errorf("%d Hz: %v", rate, err)
		} else if info, err := m.Probe(t.Context(), in("one.m4a")); err != nil || math.Abs(info.Seconds-3) > 0.06 {
			t.Errorf("%d Hz: %+v %v", rate, info, err)
		}
	}
}

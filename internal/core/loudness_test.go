package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestScaleLoud(t *testing.T) {
	rms := make([]float64, 100)
	for i := range rms {
		rms[i] = float64(i)
	}
	got := scaleLoud(rms)
	if got[0] != 0 || got[95] != 255 || got[99] != 255 || got[50] < 130 || got[50] > 140 {
		t.Errorf("levels = %v … %v %v %v", got[0], got[50], got[95], got[99])
	}
	if len(scaleLoud(nil)) != 0 || scaleLoud([]float64{0, 0})[1] != 0 {
		t.Error("silence stays at zero")
	}
}

// A second of tone, then a second of silence: the mouth opens, then shuts.
func TestLoudnessOfToneThenSilence(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	wav, cache := filepath.Join(dir, "t.wav"), filepath.Join(dir, "t.loud")
	err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=220:duration=1", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono",
		"-filter_complex", "[1]atrim=duration=1[s];[0][s]concat=n=2:v=0:a=1", wav).Run()
	if err != nil {
		t.Fatalf("make the test sound: %v", err)
	}
	got, err := Loudness(wav, cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 2*LoudRate-1 || len(got) > 2*LoudRate+1 {
		t.Fatalf("%d levels for two seconds", len(got))
	}
	if got[LoudRate/2] < 200 || got[LoudRate+LoudRate/2] > 5 {
		t.Errorf("tone %d, silence %d", got[LoudRate/2], got[LoudRate+LoudRate/2])
	}
	if b, _ := os.ReadFile(cache); len(b) != len(got) {
		t.Error("the levels are kept")
	}
}

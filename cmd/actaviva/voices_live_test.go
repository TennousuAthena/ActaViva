package main

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"actaviva/internal/core"
)

// Exercise the native voiceprint and audio paths without ffmpeg. Generate a
// non-speech test signal in a private library, independent of the guide.
func TestVoicesLive(t *testing.T) {
	if os.Getenv("ACTAVIVA_SPEECH_LIVE") == "" {
		t.Skip("set ACTAVIVA_SPEECH_LIVE=1 to run the speech engine")
	}
	t.Setenv("ACTAVIVA_NO_FFMPEG", "1")
	core.Home = t.TempDir()
	core.VoiceprintDir = filepath.Join(core.Home, "voiceprints")
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	startMedia()
	startSpeech()
	if core.Media == nil || core.Speech == nil {
		t.Fatal("build the modules first: mygo native build -target host")
	}
	audio := testSignal(t, 64)
	id, err := core.InsertRec(core.F{"source_path": audio, "duration": 64, "status": "ready"})
	if err != nil {
		t.Fatal(err)
	}
	if err := core.ReplaceLines(id, []core.Line{{End: 64, Speaker: 1, Text: "Test"}}); err != nil {
		t.Fatal(err)
	}
	one, err := core.AddVoiceFromSpeaker("嘉慧", id, 1)
	if err != nil || one.Seconds < 20 {
		t.Fatalf("from a recording: %+v %v", one, err)
	}
	two, err := core.AddVoiceFromFile("示例", audio)
	if err != nil || two.Seconds < 60 {
		t.Fatalf("from a file: %+v %v", two, err)
	}
	t.Logf("from a file: %+v", two)
	files, _ := filepath.Glob(filepath.Join(core.VoiceprintDir, two.Voice+".*"))
	if len(files) != 2 {
		t.Errorf("a voiceprint of the library's own is a WAV and one embedding, not %d files", len(files))
	}
	check, err := core.CheckVoice(two.Voice)
	t.Logf("check: %+v %v", check, err)
	if err != nil {
		t.Error(err)
	}
	levels, err := core.Loudness(audio, "")
	if err != nil || len(levels) < 25*60 {
		t.Errorf("levels: %d %v", len(levels), err)
	}
	if _, err := core.AddVoiceFromFile("短", testSignal(t, 1)); err == nil {
		t.Error("a clip of a second is too short")
	} else {
		t.Logf("too short: %v", err)
	}
}

func testSignal(t *testing.T, seconds int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "signal.wav")
	b := make([]byte, 44+2*16000*seconds)
	copy(b, "RIFF\x24\x7d\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x00\x7d\x00\x00\x02\x00\x10\x00data\x00\x7d\x00\x00")
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	binary.LittleEndian.PutUint32(b[40:], uint32(len(b)-44))
	for i := 0; i < 16000*seconds; i++ {
		phase := float64(i) * 2 * math.Pi / 16000
		v := math.Sin(200*phase + 30*math.Sin(3*phase))
		binary.LittleEndian.PutUint16(b[44+i*2:], uint16(int16(v*10000)))
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

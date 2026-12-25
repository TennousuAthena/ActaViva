package main

import (
	"os"
	"path/filepath"
	"testing"

	"actaviva/internal/core"
)

// Voiceprints made, checked and matched with the engine in the app and the
// system's sound, without ffmpeg: on a library of the test's own, with the
// sample recording's system voices.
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
	id, err := core.AddSample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	audio := filepath.Join(core.RecDir(id), "audio.m4a")
	one, err := core.AddVoiceFromSpeaker("嘉慧", id, 1)
	t.Logf("from a recording: %+v %v", one, err)
	if err != nil {
		// The sample's lines are short; a voice needs 20 s of clean speech.
		t.Log("too little of one voice in the sample, as expected of a short recording")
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
	if _, err := core.AddVoiceFromFile("短", writeShort(t)); err == nil {
		t.Error("a clip of a second is too short")
	} else {
		t.Logf("too short: %v", err)
	}
}

func writeShort(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "short.wav")
	b := make([]byte, 44+2*16000)
	copy(b, "RIFF\x24\x7d\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x00\x7d\x00\x00\x02\x00\x10\x00data\x00\x7d\x00\x00")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

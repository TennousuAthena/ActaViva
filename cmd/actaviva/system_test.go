package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"actaviva/internal/core"
)

// ACTAVIVA_SYSTEM_WAV must be a synthetic 16 kHz English PCM WAV with a
// 44-byte RIFF header and the word "library". Never use a personal recording.
func TestSystemSpeechLive(t *testing.T) {
	path := os.Getenv("ACTAVIVA_SYSTEM_WAV")
	if path == "" {
		t.Skip("requires an installed en-US recognizer and synthetic speech")
	}
	isolatedHome(t)
	sys := platformSpeech()
	if sys == nil {
		t.Fatal("no platform adapter")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	state, err := sys.Status(ctx, "en-US", false)
	if err != nil || state != "ready" {
		t.Fatalf("offline language unavailable: %s %v", state, err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	buf, err := os.ReadFile(path)
	if err != nil || len(buf) <= 44 || string(buf[36:40]) != "data" {
		t.Fatal("need a canonical WAV")
	}
	audio := core.SystemAudio{Path: path, Seconds: float64(len(buf)-44) / 32000, PCM: bytes.NewReader(buf[44:])}
	got, err := sys.Recognize(ctx, audio, "en-US", nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	last := -1.0
	for _, part := range got {
		if strings.Contains(strings.ToLower(part.Text), "library") {
			found = true
		}
		if part.Start < last {
			t.Fatal("recognizer returned out-of-order segments")
		}
		last = part.Start
		if part.Start < 0 || part.End <= part.Start || part.End > audio.Seconds+0.1 {
			t.Fatalf("invalid timing %.3f–%.3f", part.Start, part.End)
		}
	}
	if os.Getenv("ACTAVIVA_SYSTEM_MULTIPLE") == "1" && (len(got) < 2 || last < audio.Seconds/3) {
		t.Fatalf("incomplete file: %d phrases, last starts at %.3f of %.3f", len(got), last, audio.Seconds)
	}
	if !found {
		t.Fatalf("keyword missing from %d phrases", len(got))
	}
	t.Logf("offline recognition: %d timed phrases", len(got))
}

func TestSystemPreferencePreserved(t *testing.T) {
	isolatedHome(t)
	s := core.LoadSettings()
	if s.ASR.DisableSystem {
		t.Fatal("expected local fallback enabled")
	}
	s.ASR.DisableSystem = true
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: "http://127.0.0.1:13338/v1", Model: "demo"})
	if err := core.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if !core.LoadSettings().ASR.DisableSystem {
		t.Fatal("saving another service enabled system speech")
	}
}

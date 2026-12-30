package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"actaviva/internal/i18n"
)

type offlineRecognizer struct {
	state, locale string
	checks, runs  int
	prepared      bool
	pcm           []byte
	parts         []Segment
	err           error
}

func (r *offlineRecognizer) Status(_ context.Context, locale string, prepare bool) (string, error) {
	r.checks++
	r.prepared = r.prepared || prepare
	r.locale = locale
	return r.state, nil
}

func (r *offlineRecognizer) Recognize(_ context.Context, audio SystemAudio, locale string, progress func(float64)) ([]Segment, error) {
	r.runs++
	if locale != r.locale || audio.Path == "" || audio.Seconds <= 0 {
		return nil, errors.New("invalid speech request")
	}
	var err error
	r.pcm, err = io.ReadAll(audio.PCM)
	if err != nil {
		return nil, err
	}
	if progress != nil {
		progress(1)
	}
	return r.parts, r.err
}

func testOffline(t *testing.T) *offlineRecognizer {
	t.Helper()
	old, speech := SystemASR, Speech
	t.Cleanup(func() { SystemASR, Speech = old, speech })
	r := &offlineRecognizer{state: "ready", parts: []Segment{{Start: .7, End: 1.9, Text: "  Offline. "}}}
	SystemASR, Speech = r, nil
	return r
}

func TestSystemASRRouting(t *testing.T) {
	asrTestSetup(t, "")
	pcm := pcmOf(threeSpans...)
	wav := writeWAV(t, pcm)
	for _, tc := range []struct {
		name                                string
		failAt                              int
		empty, disabled, useSystem, wantErr bool
	}{
		{"primary succeeded", -1, false, false, false, false},
		{"primary returned whitespace", -1, true, false, true, false},
		{"one chunk failed", 1, false, false, true, false},
		{"service failed", 0, false, false, true, false},
		{"disabled", 0, false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testOffline(t)
			server := &fakeASR{answer: func(n int, _ asrRequest) (int, string) {
				if tc.failAt >= 0 && n >= tc.failAt {
					return 401, "rejected"
				}
				if tc.empty {
					return 200, "{\"text\":\"   \"}"
				}
				return 200, "{\"text\":\"From service.\"}"
			}}
			a := ASRSettings{Provider: "custom", BaseURL: server.start(t) + "/v1", Model: "test", DisableSystem: tc.disabled}
			got, err := recordingTranscript(t.Context(), a, wav, "English", nil)
			if (err != nil) != tc.wantErr || (got.Engine == "system") != tc.useSystem {
				t.Fatalf("engine %q, err %v", got.Engine, err)
			}
			if !tc.useSystem {
				if r.checks != 0 || r.runs != 0 {
					t.Fatal("unexpected offline request")
				}
				return
			}
			if r.checks != 1 || r.runs != 1 || r.prepared || r.locale != "en-US" || !bytes.Equal(r.pcm, pcm) {
				t.Fatal("backup must read the entire recording once without requesting setup")
			}
			if got.Duration != 13 || len(got.Segments) != 1 || got.Segments[0].Text != "Offline." {
				t.Fatal("mixed primary and backup results", got)
			}
		})
	}
}

func TestSystemASRValidation(t *testing.T) {
	r := testOffline(t)
	wav := writeWAV(t, pcmOf(threeSpans...))
	r.parts = []Segment{{-1, 1, "First"}, {2, 2, "zero"}, {2, 3, " "}, {math.NaN(), 5, "invalid"}, {10, 17, "Last"}}
	got, err := recordingTranscript(t.Context(), ASRSettings{}, wav, "auto", nil)
	if err != nil || r.locale != "" || len(got.Segments) != 2 || got.Segments[0].Start != 0 || got.Segments[1].End != 13 {
		t.Fatalf("%+v %v", got, err)
	}
	r.parts = nil
	if _, err := recordingTranscript(t.Context(), ASRSettings{}, wav, "English", nil); err == nil {
		t.Fatal("accepted empty system transcript")
	}
	r.err = errors.New("private speech diagnostic")
	if _, err := recordingTranscript(t.Context(), ASRSettings{}, wav, "English", nil); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	r.state = "download"
	old := i18n.Lang()
	defer i18n.Set(old)
	i18n.Set(i18n.En)
	_, err = recordingTranscript(t.Context(), ASRSettings{Provider: "builtin"}, wav, "Cantonese", nil)
	if err == nil || r.prepared || r.runs != 3 || r.locale != "zh-HK" {
		t.Fatal("missing language must not download or run", err)
	}
	if msg := failureText("transcribe", err); !strings.Contains(msg, "language pack") {
		t.Fatal(msg)
	}
}

type cancelledSpeech struct{ SpeechEngine }

func (cancelledSpeech) Transcribe(context.Context, string, string, string, string, func(float64)) (SpeechTranscript, error) {
	return SpeechTranscript{}, context.Canceled
}

type offlineProbe struct {
	cancelledSpeech
	locale string
}

func (p *offlineProbe) Available(_ context.Context, feature, locale string) bool {
	p.locale = locale
	return feature == "transcribe" || feature == "recognition"
}

func TestOfflineLanguageSelection(t *testing.T) {
	library(t)
	useProbe(t)
	system := testOffline(t)
	old := Programs
	t.Cleanup(func() { Programs = old })
	Programs = false
	probe := &offlineProbe{}
	Speech = probe
	a := ASRSettings{Provider: "builtin"}
	if _, err := UpdateSettings(func(s *Settings) { s.ASR, s.Language = a, "Japanese" }); err != nil {
		t.Fatal(err)
	}
	// A recording from an older library may not have a stored language.
	if audioOnly(t.Context(), &Recording{}) || probe.locale != "ja-JP" {
		t.Fatalf("language from settings: %q", probe.locale)
	}
	if audioOnly(t.Context(), &Recording{Language: "auto"}) || probe.locale != "" {
		t.Fatalf("stored automatic language overridden: %q", probe.locale)
	}
	wav := writeWAV(t, pcmOf(threeSpans...))
	if _, err := recordingTranscript(t.Context(), a, wav, "auto", nil); !errors.Is(err, context.Canceled) || system.checks != 0 {
		t.Fatalf("cancelled detection fell back to system language: %v, %d checks", err, system.checks)
	}
}

func TestSystemASRDoesNotMaskCancellationOrServiceTest(t *testing.T) {
	library(t)
	r := testOffline(t)
	wav := writeWAV(t, pcmOf(threeSpans...))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := recordingTranscript(ctx, ASRSettings{}, wav, "English", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	Speech = cancelledSpeech{}
	if _, err := recordingTranscript(t.Context(), ASRSettings{Provider: "builtin"}, wav, "English", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	server := &fakeASR{answer: func(int, asrRequest) (int, string) { return 200, "{\"text\":\"\"}" }}
	a := ASRSettings{Provider: "custom", BaseURL: server.start(t) + "/v1", Model: "test"}
	if _, _, err := TestASR(t.Context(), a); err == nil || len(server.requests) == 0 {
		t.Fatal("a broken service passed its test")
	}
	if r.checks != 0 || r.runs != 0 {
		t.Fatal("unexpected fallback")
	}
}

func TestSavedASRSource(t *testing.T) {
	library(t)
	const id = "recording"
	const model = "aufklarer/Qwen3-ASR-1.7B-MLX-4bit"
	check := func(engine, want string, fallback bool) {
		t.Helper()
		if err := WriteTranscript(filepath.Join(RecDir(id), "asr"), "audio16k", Transcript{Engine: engine, Model: model}); err != nil {
			t.Fatal(err)
		}
		if got, system := SavedASR(id); got != want || system != fallback {
			t.Fatalf("source %q: model=%q system=%v", engine, got, system)
		}
	}
	for _, prefix := range i18n.All("内置 / ") {
		check(prefix+model, model, false)
	}
	// The same model ID can also be served by a separate application.
	check("oMLX / "+model, "", false)
	check("ElevenLabs / scribe_v3", "", false)
	check("system", "", true)
}

func TestStageSystemASR(t *testing.T) {
	library(t)
	r := testOffline(t)
	rec := &Recording{ID: "example", Language: "English", Stages: map[string]string{"transcribe": "imported"}}
	if stage, err := stageTranscribe(t.Context(), rec, nil); err != nil || stage != "imported" || r.checks != 0 {
		t.Fatal(stage, err)
	}
	delete(rec.Stages, "transcribe")
	if err := os.WriteFile(filepath.Join(workDir(rec.ID), "audio16k.wav"), testSpeech, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateSettings(func(s *Settings) { s.ASR = ASRSettings{Provider: "builtin"} }); err != nil {
		t.Fatal(err)
	}
	stage, err := stageTranscribe(t.Context(), rec, nil)
	if model, system := SavedASR(rec.ID); err != nil || stage != "done" || !system || model != "" {
		t.Fatal(stage, err)
	}
	base := filepath.Join(RecDir(rec.ID), "asr", "audio16k")
	for _, ext := range []string{".txt", ".md", ".srt", ".json"} {
		if data, err := os.ReadFile(base + ext); err != nil || !bytes.Contains(data, []byte("Offline.")) {
			t.Fatal(ext, err)
		}
	}
	file, all := readTranscript(t, base+".json")
	if file.Engine != "system" || all["model"] != "system" || file.Segments[0].Start != .7 {
		t.Fatal(file)
	}
	r.parts = nil
	if _, err := stageTranscribe(t.Context(), rec, nil); err == nil {
		t.Fatal("empty result replaced previous transcript")
	}
	file, _ = readTranscript(t, base+".json")
	if len(file.Segments) != 1 || file.Segments[0].Text != "Offline." {
		t.Fatal("lost previous transcript")
	}
}

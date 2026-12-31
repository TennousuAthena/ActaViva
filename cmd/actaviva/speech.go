package main

// The speech engine (modules/speech) for the library: who speaks when,
// voice embeddings and the built-in transcription, in this process.

import (
	"actaviva/internal/i18n"
	"context"
	"errors"
	"log"
	"slices"
	"sync/atomic"

	"actaviva/internal/core"
	"actaviva/modules/speech"
	"actaviva/modules/tinyasr"
)

// engine is the speech engine, nil where there is none. 设置 › 模型 lists
// its transcription models and downloads them (service_models.go).
var engine speech.Engine

// newEngine makes the engine; an automation build can go without one
// (speech_e2e.go).
var newEngine = speech.NewEngine

// startSpeech starts the engine and gives it to the library. Where there is
// none (off macOS 15 on Apple silicon) the library goes without: it skips
// diarizing, and voiceprints and the built-in transcription say so. Call it
// once the app is ready, not from init, where making the engine hangs.
func startSpeech() {
	core.SystemASR = platformSpeech()
	if tinyasr.Available() {
		core.NewTiny = func(vad, lid []byte) (core.TinyRuntime, error) { return tinyasr.New(vad, lid) }
	}
	e, err := newEngine()
	if err != nil {
		log.Printf("speech: no engine: %v", err)
		return
	}
	e.OnLog(func(line string) { log.Print("speech: " + line) })
	// The settings show every download of a model, a recording's too.
	e.OnDownload(downloaded)
	e.SetHub(hubOf(core.LoadSettings().ModelHub))
	engine = e
	core.Speech = speechEngine{e}
	go warmSpeech(e)
}

// warmSpeech loads the Core ML models this Mac has, in the background. Their
// first load compiles them for the Neural Engine (CAM++ about a minute),
// which a recording would otherwise wait for; macOS keeps what it compiled.
// An embedder this library has no use for is left alone.
func warmSpeech(e speech.Engine) {
	for _, m := range e.Models() {
		if m.Present && (m.Use == speech.Diarization || m.Use == speech.Embedding && slices.Contains(core.VoiceEngines(), m.Name)) {
			if err := e.Load(context.Background(), m.ID); err != nil {
				log.Printf("speech: loading %s: %v", m.Name, err)
			}
		}
	}
}

var voicesHere atomic.Bool

// voicesReady says whether the model that tells voices apart is on this Mac.
func voicesReady() bool {
	if engine == nil || voicesHere.Load() {
		return engine != nil
	}
	for _, m := range engine.Models() {
		if m.Use == speech.Embedding && m.Name == "coreml" && m.Present {
			voicesHere.Store(true)
			return true
		}
	}
	return false
}

// hubOf is the engine's name for where the settings download models from.
func hubOf(s string) speech.Hub {
	switch s {
	case "huggingface":
		return speech.HubHuggingFace
	case "mirror":
		return speech.HubMirror
	}
	return speech.HubAuto
}

// speechEngine is the engine as the library asks for it.
type speechEngine struct{ e speech.Engine }

func (s speechEngine) Diarize(ctx context.Context, wav string, speakers int, progress func(float64)) ([]byte, error) {
	raw, err := s.e.Diarize(ctx, wav, speakers, running(progress))
	return raw, speechError(err)
}

func (s speechEngine) DiarizeStaged(ctx context.Context, wav string, speakers int, progress func(core.DiarizeStage, float64)) ([]byte, error) {
	raw, err := s.e.Diarize(ctx, wav, speakers, stagedDiarizeProgress(progress))
	return raw, speechError(err)
}

func (s speechEngine) Embed(ctx context.Context, wav, engine string) ([]float64, error) {
	v, err := s.e.Embed(ctx, wav, speech.Embedder(engine))
	if err != nil {
		return nil, speechError(err)
	}
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	return out, nil
}

func (s speechEngine) Transcribe(ctx context.Context, wav, lang, model, hint string, progress func(float64)) (core.SpeechTranscript, error) {
	t, err := s.e.Transcribe(ctx, wav, speech.Options{Language: core.NormalizeLanguage(lang), Model: model, Context: hint}, func(p speech.Progress) error {
		// The model's download, if it has to come first, then the run.
		if progress != nil && p.Stage != speech.Loading {
			progress(p.Fraction)
		}
		return nil
	})
	if err != nil {
		return core.SpeechTranscript{}, speechError(err)
	}
	segs := make([]core.Segment, len(t.Segments))
	for i, x := range t.Segments {
		segs[i] = core.Segment{Start: x.Start, End: x.End, Text: x.Text}
	}
	return core.SpeechTranscript{Segments: segs, Model: t.Model, Seconds: t.Seconds}, nil
}

// running reports how far a call has run, not its models' downloads.
func running(progress func(float64)) func(speech.Progress) error {
	return func(p speech.Progress) error {
		if progress != nil && p.Stage == speech.Running {
			progress(p.Fraction)
		}
		return nil
	}
}

// stagedDiarizeProgress maps speech engine stages to core.DiarizeStage so
// stageDiarize applies its stall timeout only while downloading models.
func stagedDiarizeProgress(progress func(core.DiarizeStage, float64)) func(speech.Progress) error {
	return func(p speech.Progress) error {
		if progress == nil {
			return nil
		}
		switch p.Stage {
		case speech.Fetching:
			progress(core.DiarizeFetching, p.Fraction)
		case speech.Loading:
			progress(core.DiarizeLoading, p.Fraction)
		case speech.Running:
			progress(core.DiarizeRunning, p.Fraction)
		}
		return nil
	}
}

// speechError says what went wrong in the app's words.
func speechError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, speech.ErrUnreadable):
		return i18n.Error("无法读取此音频")
	case errors.Is(err, speech.ErrTooShort):
		return i18n.Error("音频过短")
	case errors.Is(err, speech.ErrUnknownModel):
		return i18n.Error("模型不存在")
	case errors.Is(err, speech.ErrDownload):
		return i18n.Error("模型下载失败")
	case errors.Is(err, speech.ErrModel):
		return i18n.Error("模型运行出错")
	}
	return err
}

package core

import (
	"actaviva/internal/i18n"
	"context"
	"strings"
)

// SpeechEngine is the app's speech engine (modules/speech), in its own
// process: who speaks when, voice embeddings, and the built-in
// transcription.
type SpeechEngine interface {
	// Diarize returns the diarization of a 16 kHz WAV as JSON, which
	// segmentsOf reads; speakers is how many there are, or 0 to count them.
	Diarize(ctx context.Context, wav string, speakers int, progress func(float64)) ([]byte, error)
	// Embed is the voice embedding of an audio file in the space of one of
	// VoiceEngines.
	Embed(ctx context.Context, wav, engine string) ([]float64, error)
	// Transcribe is the built-in transcription; hint helps it hear names
	// and terms right.
	Transcribe(ctx context.Context, wav, lang, model, hint string, progress func(float64)) (SpeechTranscript, error)
}

// SpeechTranscript is what the built-in transcription heard.
type SpeechTranscript struct {
	Segments []Segment
	Gaps     []ASRGap
	Model    string
	Seconds  float64
}

// Speech is the engine, set by package main once it starts. It stays nil
// where there is none (off macOS 15 on Apple silicon): diarizing is then
// skipped. Saved-file recognition may still be available through NewTiny.
var Speech SpeechEngine

// OfflineSpeech describes a host where each model can be installed or
// removed independently. A check must not request permission or download.
type OfflineSpeech interface {
	Available(ctx context.Context, feature, locale string) bool
}

// DiarizeStage distinguishes model download from local loading and inference so
// stageDiarize applies its stall timeout only while downloading models.
type DiarizeStage int

const (
	DiarizeFetching DiarizeStage = iota
	DiarizeLoading
	DiarizeRunning
)

// StagedDiarizer is optionally implemented by engines that may download models
// during Diarize and can report which stage is running.
type StagedDiarizer interface {
	DiarizeStaged(ctx context.Context, wav string, speakers int, progress func(stage DiarizeStage, fraction float64)) ([]byte, error)
}

func CanEmbed(ctx context.Context) bool {
	if host, ok := Speech.(OfflineSpeech); ok {
		return host.Available(ctx, "voice", "")
	}
	return Speech != nil
}

func HasOfflineASR(ctx context.Context, lang string) bool {
	host, ok := Speech.(OfflineSpeech)
	return ok && host.Available(ctx, "transcribe", SystemLocale(lang))
}

var errNoSpeech = i18n.Error("此电脑不支持语音引擎")

// EmbedSpeaker is a voice's embedding in one engine's space.
func EmbedSpeaker(ctx context.Context, wav, engine string) ([]float64, error) {
	if Speech == nil {
		return nil, errNoSpeech
	}
	v, err := Speech.Embed(ctx, wav, engine)
	if err != nil {
		return nil, i18n.Error("声纹计算失败（%s）：%v", engine, err)
	}
	return v, nil
}

// VocabHint is the word list as a hint for the built-in transcription: the
// right spellings of its first 60 words.
func VocabHint() string {
	words := []string{}
	for _, v := range Vocab() {
		if w := strings.TrimSpace(v.Word); w != "" {
			words = append(words, w)
		}
		if len(words) == 60 {
			break
		}
	}
	return strings.Join(words, "、")
}

// localTranscript is shared by the app's model and the platform recognizer.
func localTranscript(wav, lang, engine string, t SpeechTranscript) Transcript {
	speech := 0.0
	for _, s := range t.Segments {
		speech += s.End - s.Start
	}
	return Transcript{SourceFile: wav, Engine: engine, Model: t.Model, Language: lang,
		Duration: t.Seconds, Speech: speech, Chunks: len(t.Segments), Segments: t.Segments, Gaps: t.Gaps}
}

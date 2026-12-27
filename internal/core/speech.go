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
	Model    string
	Seconds  float64
}

// Speech is the engine, set by package main once it starts. It stays nil
// where there is none (off macOS 15 on Apple silicon): diarizing is then
// skipped, and voiceprints and the built-in transcription say so.
var Speech SpeechEngine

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

// vocabHint is the word list as a hint for the built-in transcription: the
// right spellings of its first 60 words.
func vocabHint() string {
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

// transcribeBuiltin transcribes with the built-in engine and writes the
// transcript's files as TranscribeFile does.
func transcribeBuiltin(ctx context.Context, a ASRSettings, wav, lang, outDir string, progress func(float64)) error {
	if Speech == nil {
		return i18n.Error("此电脑不支持内置转写，请在「设置 › 模型」中更换")
	}
	t, err := Speech.Transcribe(ctx, wav, lang, a.Model, vocabHint(), progress)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return i18n.Error("转写失败：%s", err)
	}
	speech := 0.0
	for _, s := range t.Segments {
		speech += s.End - s.Start
	}
	return WriteTranscript(outDir, asrStem(wav, outDir), Transcript{
		SourceFile: wav, Engine: tr("内置 / ") + t.Model, Model: t.Model, Language: lang,
		Duration: t.Seconds, Speech: speech, Chunks: len(t.Segments), Segments: t.Segments,
	})
}

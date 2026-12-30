package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"actaviva/internal/i18n"
)

// SystemAudio exposes a verified 16 kHz mono WAV and a bounded reader for
// engines that expect raw samples instead of a file with a RIFF header.
type SystemAudio struct {
	Path    string
	Seconds float64
	PCM     io.Reader
}

// The system recognizer never receives a provider, service URL, key or
// vocabulary. Only an explicit request in Settings may prepare a language.
type SystemRecognizer interface {
	Status(ctx context.Context, locale string, prepare bool) (string, error)
	Recognize(ctx context.Context, audio SystemAudio, locale string, progress func(float64)) ([]Segment, error)
}

var SystemASR SystemRecognizer

func primaryTranscript(ctx context.Context, a ASRSettings, wav, lang string, progress func(float64)) (Transcript, error) {
	var result Transcript
	switch a.Provider {
	case "":
		return Transcript{}, i18n.Error("请在设置的模型页面选择转写服务")
	case "builtin":
		if a.Model == TinyModel {
			t, err := tinyTranscribe(ctx, wav, lang, progress)
			if err != nil {
				return Transcript{}, err
			}
			result = localTranscript(wav, NormalizeLanguage(lang), tr("内置 / ")+TinyModel, t)
			break
		}
		if Speech == nil {
			return Transcript{}, i18n.Error("此电脑不支持内置转写，请在「设置 › 模型」中更换")
		}
		norm := NormalizeLanguage(lang)
		t, err := Speech.Transcribe(ctx, wav, norm, a.Model, VocabHint(), progress)
		if errors.Is(err, context.Canceled) {
			return Transcript{}, err
		}
		if err != nil {
			return Transcript{}, i18n.Error("转写失败：%s", err)
		}
		result = localTranscript(wav, norm, tr("内置 / ")+t.Model, t)
	default:
		if !ASRLocal(a) {
			logf("transcribing with %s (uploads the audio)", ASRName(a))
		}
		t, err := RecognizeService(ctx, a, wav, lang, false, func(done, total int) {
			if progress != nil && total > 0 {
				progress(float64(done) / float64(total))
			}
		})
		if err != nil {
			return Transcript{}, err
		}
		result = t
	}
	for _, s := range result.Segments {
		if strings.TrimSpace(s.Text) != "" {
			return result, nil
		}
	}
	return Transcript{}, i18n.Error("未识别到文字")
}

func recordingTranscript(ctx context.Context, a ASRSettings, wav, lang string, progress func(float64)) (Transcript, error) {
	if err := ctx.Err(); err != nil {
		return Transcript{}, err
	}
	// System speech with no locale listens in the system language. It cannot
	// detect the spoken language. Prefer a downloaded model in that case,
	// including when that model reports an error or returns no text.
	if host, ok := Speech.(OfflineSpeech); ok && a.Provider == "builtin" && a.Model != TinyModel && SystemASR != nil {
		if normalizeLanguage(lang) == "" && host.Available(ctx, "recognition", "") {
			return primaryTranscript(ctx, a, wav, "", progress)
		}
		if ctx.Err() != nil {
			return Transcript{}, ctx.Err()
		}
		result, err := systemTranscript(ctx, wav, lang, progress)
		if ctx.Err() != nil {
			return Transcript{}, ctx.Err()
		}
		if err == nil || !host.Available(ctx, "recognition", "") {
			return result, err
		}
		return primaryTranscript(ctx, a, wav, lang, progress)
	}
	var primary error
	if a.Provider == "omlx" && ProviderOf("omlx").AtDefault(a.BaseURL) {
		primary = ensureOMLX(ctx)
	}
	if primary == nil {
		var result Transcript
		result, primary = primaryTranscript(ctx, a, wav, lang, progress)
		if primary == nil {
			return result, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return Transcript{}, err
	}
	var missing *tinyMissing
	if errors.As(primary, &missing) && missing.code != "" {
		return Transcript{}, primary
	}
	if a.DisableSystem || SystemASR == nil || errors.Is(primary, context.Canceled) {
		return Transcript{}, primary
	}
	result, err := systemTranscript(ctx, wav, lang, progress)
	if ctx.Err() != nil {
		return Transcript{}, ctx.Err()
	}
	if err == nil {
		logf("transcribed with offline system speech")
		return result, nil
	}
	// Preserve oMLX's retry contract and the original service error.
	var wait *waiting
	if errors.As(primary, &wait) {
		return Transcript{}, primary
	}
	if a.Provider == "" {
		return Transcript{}, err
	}
	return Transcript{}, &backupFailure{primary, err}
}

type backupFailure struct{ primary, backup error }

func (e *backupFailure) Unwrap() error { return e.primary }
func (e *backupFailure) Error() string { return tr("%s。%s", e.primary, e.backup) }

func systemTranscript(ctx context.Context, wav, lang string, progress func(float64)) (Transcript, error) {
	w, err := openWAV(wav)
	if err != nil {
		return Transcript{}, err
	}
	duration := w.duration()
	defer w.f.Close()
	locale := SystemLocale(lang)
	check, cancel := context.WithTimeout(ctx, 12*time.Second)
	state, err := SystemASR.Status(check, locale, false)
	cancel()
	if ctx.Err() != nil {
		return Transcript{}, ctx.Err()
	}
	if err != nil || state != "ready" {
		return Transcript{}, i18n.Error("系统转写不可用，请检查语言包和权限")
	}
	// Cap a hung native recognizer without imposing a short-file limit on a meeting.
	run, stop := context.WithTimeout(ctx, time.Minute+time.Duration(duration*2)*time.Second)
	defer stop()
	audio := SystemAudio{Path: wav, Seconds: duration, PCM: io.NewSectionReader(w.f, w.offset, w.frames*2)}
	phrases, err := SystemASR.Recognize(run, audio, locale, progress)
	if err != nil || run.Err() != nil {
		return Transcript{}, i18n.Error("系统转写失败")
	}
	t := SpeechTranscript{Model: "system", Seconds: duration}
	for _, s := range phrases {
		s.Text = strings.TrimSpace(s.Text)
		s.Start = max(0, s.Start)
		s.End = min(duration, s.End)
		if math.IsNaN(s.Start) || math.IsNaN(s.End) || s.End <= s.Start || s.Text == "" {
			continue
		}
		t.Segments = append(t.Segments, s)
	}
	if len(t.Segments) == 0 {
		return Transcript{}, i18n.Error("录音中未识别到语音")
	}
	return localTranscript(wav, NormalizeLanguage(lang), "system", t), nil
}

// SavedASR reads the actual built-in model or system fallback from the
// transcript header. Never infer a recording's model from today's settings.
func SavedASR(id string) (builtinModel string, system bool) {
	f, err := os.Open(filepath.Join(RecDir(id), "asr", "audio16k.json"))
	if err != nil {
		return "", false
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 16384))
	if _, err := dec.Token(); err != nil {
		return "", false
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil || key == "text" || key == "segments" {
			break
		}
		var value string
		if dec.Decode(&value) != nil {
			break
		}
		if key == "engine" {
			for _, prefix := range i18n.All("内置 / ") {
				if model, ok := strings.CutPrefix(value, prefix); ok {
					return model, false
				}
			}
			return "", value == "system"
		}
	}
	return "", false
}

package main

import (
	"context"

	"actaviva/internal/core"
	"actaviva/modules/media"
)

// Keep system dictation usable even on Macs that cannot load MLX.
func platformSpeech() core.SystemRecognizer {
	d, err := media.NewDictation()
	if err != nil {
		return nil
	}
	return appleSpeech{d}
}

type appleSpeech struct{ media.Dictation }

func (a appleSpeech) Recognize(ctx context.Context, audio core.SystemAudio, locale string, progress func(float64)) ([]core.Segment, error) {
	phrases, err := a.Dictation.Recognize(ctx, audio.Path, locale, func(fraction float64) error {
		if progress != nil {
			progress(fraction)
		}
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	out := make([]core.Segment, 0, len(phrases))
	for _, p := range phrases {
		if p.Final {
			out = append(out, core.Segment{Start: p.Start, End: p.End, Text: p.Text})
		}
	}
	return out, nil
}

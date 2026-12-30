package core

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
)

func tinyPreviewAvailable() bool {
	if NewTiny == nil || !tinyPresent(tinyVAD) {
		return false
	}
	for file := range tinyAssets {
		if IsTinyPack(file) && tinyPresent(file) {
			return true
		}
	}
	return false
}

// TinyPreview runs on the existing preview worker. Upstream streaming binds
// one language to a session. Decode at pauses to keep per-clause detection
// and avoid loading a second copy of the same model for each short reply.
type TinyPreview struct {
	recognizer *tinyRecognizer
	pcm        []float32
	base       int64
	quiet      int
	voiced     bool
	warned     bool
}

func OpenTinyPreview(language string) (*TinyPreview, error) {
	r, err := openTiny(language)
	if err != nil {
		return nil, err
	}
	return &TinyPreview{recognizer: r}, nil
}

func (p *TinyPreview) Close() { p.recognizer.Close() }

// Feed consumes 16 kHz mono PCM16. Times include pause padding, exactly
// like the other on-device preview. The recorder supplies the master clock.
func (p *TinyPreview) Feed(ctx context.Context, pcm []byte, caption func(string, int, int), warn func(string)) error {
	const frame = 160 // 10 ms
	const lead = 20 * frame
	const limit = 10 * tinyRate
	for len(pcm) >= 2 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(frame-len(p.pcm)%frame, len(pcm)/2)
		for range n {
			p.pcm = append(p.pcm, float32(int16(binary.LittleEndian.Uint16(pcm)))/32768)
			pcm = pcm[2:]
		}
		if len(p.pcm)%frame != 0 {
			continue
		}
		var power float32
		for _, v := range p.pcm[len(p.pcm)-frame:] {
			power += v * v
		}
		if power > frame*.004*.004 {
			p.voiced = true
			p.quiet = 0
		} else {
			p.quiet += frame
		}
		if !p.voiced {
			if len(p.pcm) > lead {
				p.discard(frame)
			}
			continue
		}
		cut := len(p.pcm)
		if p.quiet < 45*frame {
			if cut < limit {
				continue
			}
			// Constant background sound or a long utterance: make progress without
			// retaining the entire meeting or repeatedly decoding a growing prefix.
			cut = tinyQuiet(p.pcm, limit-tinyRate, limit)
		}
		var t SpeechTranscript
		if err := p.recognizer.recognize(ctx, p.pcm[:cut], p.base, &t, nil); err != nil {
			return err
		}
		if len(t.Gaps) > 0 && !p.warned {
			p.warned = true
			warn((&tinyMissing{t.Gaps[0].Language}).Error())
		}
		for _, s := range t.Segments {
			caption(s.Text, int(math.Round(s.Start*tinyRate)), int(math.Round(s.End*tinyRate)))
		}
		if cut == len(p.pcm) {
			cut -= lead
			p.voiced = false
		}
		p.discard(cut)
		p.quiet = 0
	}
	return nil
}

// Flush decodes any remaining voiced audio buffered when recording stops or
// pauses, without changing clause boundaries during ongoing speech.
func (p *TinyPreview) Flush(ctx context.Context, caption func(string, int, int), warn func(string)) error {
	if !p.voiced || len(p.pcm) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var t SpeechTranscript
	if err := p.recognizer.recognize(ctx, p.pcm, p.base, &t, nil); err != nil {
		return err
	}
	if len(t.Gaps) > 0 && !p.warned {
		p.warned = true
		if warn != nil {
			warn((&tinyMissing{t.Gaps[0].Language}).Error())
		}
	}
	for _, s := range t.Segments {
		if caption != nil {
			caption(s.Text, int(math.Round(s.Start*tinyRate)), int(math.Round(s.End*tinyRate)))
		}
	}
	p.discard(len(p.pcm))
	p.voiced = false
	p.quiet = 0
	return nil
}

func (p *TinyPreview) discard(n int) {
	p.base += int64(n)
	p.pcm = p.pcm[:copy(p.pcm, p.pcm[n:])]
}

func TinyMissingPack(err error) bool {
	var missing *tinyMissing
	return errors.As(err, &missing)
}

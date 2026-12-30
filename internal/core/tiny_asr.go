package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"actaviva/internal/i18n"
)

// TinyRuntime decodes complete clips during preview and after saving. A desktop can provide this
// independently of the Apple speaker, embedding and streaming engine.
type TinyRuntime interface {
	VAD([]float32) ([]float32, error)
	Detect([]float32, string) (string, float32, error)
	Decode(context.Context, []float32, string, string, func() ([]byte, error), func(string) error) error
	Close()
}

var NewTiny func(vad, lid []byte) (TinyRuntime, error)

const tinyRate = 16000

// Missing packs are actionable. Running an unrelated system recognizer on a
// confidently identified language could replace the warning with gibberish.
type tinyMissing struct{ code string }

func (e *tinyMissing) Error() string {
	if e.code == "" {
		return tr("请在「设置 › 模型」中下载语言包")
	}
	if tinyCodes[e.code] == "" {
		if _, known := langByID[NormalizeLanguage(e.code)]; !known {
			return tr("不支持此语言")
		}
		return tr("轻量模型不支持%s", LanguageName(e.code))
	}
	return tr("请在「设置 › 模型」中下载%s语言包", LanguageName(e.code))
}

type tinyRecognizer struct {
	TinyRuntime
	fixed, candidates string
}

func openTiny(lang string) (*tinyRecognizer, error) {
	if NewTiny == nil {
		return nil, i18n.Error("此电脑不支持内置转写")
	}
	fixed := tinyCode(lang)
	if NormalizeLanguage(lang) != "" && fixed == "" {
		return nil, &tinyMissing{lang}
	}
	if fixed != "" && !tinyPresent(tinyCodes[fixed]) {
		return nil, &tinyMissing{fixed}
	}
	var candidates []string
	for _, l := range recognitionCatalog {
		code := tinyCode(l.id)
		if tinyPresent(tinyCodes[code]) {
			candidates = append(candidates, tinyDialect(code))
		}
	}
	if len(candidates) == 0 || !tinyPresent(tinyVAD) || fixed == "" && !tinyPresent(tinyLID) {
		return nil, &tinyMissing{}
	}
	vad, err := tinyRead(tinyVAD)
	var lid []byte
	if fixed == "" && err == nil {
		lid, err = tinyRead(tinyLID)
	}
	if err != nil {
		return nil, i18n.Error("语言包校验失败，请重新下载")
	}
	engine, err := NewTiny(vad, lid)
	if err != nil {
		return nil, i18n.Error("无法载入语言包")
	}
	return &tinyRecognizer{engine, fixed, strings.Join(candidates, ",")}, nil
}

func tinyTranscribe(ctx context.Context, path, lang string, progress func(float64)) (SpeechTranscript, error) {
	var t SpeechTranscript
	engine, err := openTiny(lang)
	if err != nil {
		return t, err
	}
	defer engine.Close()
	w, err := openWAV(path)
	if err != nil {
		return t, err
	}
	defer w.f.Close()
	t.Model = TinyModel
	t.Seconds = w.duration()

	// Bound working memory for multi-hour recordings. End each window at a
	// quiet point so the next starts at exactly the first unconsumed sample.
	for base := int64(0); base < w.frames; {
		if ctx.Err() != nil {
			return t, ctx.Err()
		}
		n := int(min(w.frames-base, 120*tinyRate))
		b := make([]byte, 2*n)
		if _, err = w.f.ReadAt(b, w.offset+base*2); err != nil {
			return t, err
		}
		pcm := make([]float32, n)
		for i := range pcm {
			pcm[i] = float32(int16(binary.LittleEndian.Uint16(b[i*2:]))) / 32768
		}
		if base+int64(n) < w.frames {
			pcm = pcm[:tinyQuiet(pcm, 110*tinyRate, 120*tinyRate)]
		}
		if err = engine.recognize(ctx, pcm, base, &t, progress); err != nil {
			return t, err
		}
		base += int64(len(pcm))
	}
	if len(t.Segments) == 0 && len(t.Gaps) > 0 {
		return t, &tinyMissing{t.Gaps[0].Language}
	}
	if progress != nil {
		progress(1)
	}
	return t, nil
}

func (engine *tinyRecognizer) recognize(ctx context.Context, pcm []float32, base int64, t *SpeechTranscript, progress func(float64)) error {
	parts, err := tinyRoute(ctx, engine, pcm, engine.fixed, engine.candidates)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		file := tinyCodes[p.code]
		if !tinyPresent(file) {
			t.Gaps = append(t.Gaps, ASRGap{p.code, float64(base+int64(p.start)) / tinyRate, float64(base+int64(p.end)) / tinyRate})
			continue
		}
		audio, offset := p.clip(pcm)
		var words []tinyWord
		err = engine.Decode(ctx, audio, tinyDialect(p.code), file, func() ([]byte, error) { return tinyRead(file) }, func(s string) error {
			var next []tinyWord
			if e := json.Unmarshal([]byte(s), &next); e != nil {
				return e
			}
			words = append(words, next...)
			return nil
		})
		if errors.Is(err, errTinyData) {
			return i18n.Error("语言包校验失败，请重新下载")
		}
		if err != nil {
			return err
		}
		t.Segments = tinySentences(t.Segments, words, float64(base+int64(offset))/tinyRate, float64(base+int64(p.start))/tinyRate, float64(base+int64(p.end))/tinyRate)
		if progress != nil {
			progress(float64(base+int64(p.end)) / tinyRate / t.Seconds)
		}
	}
	return nil
}

type tinyPart struct {
	start, end, pad, zeros int
	code                   string
	score                  float32
}

func (p tinyPart) clip(x []float32) ([]float32, int) {
	a, b := max(0, p.start-p.pad), min(len(x), p.end+p.pad)
	if p.zeros == 0 {
		return x[a:b], a
	}
	out := make([]float32, b-a+2*p.zeros)
	copy(out[p.zeros:], x[a:b])
	return out, a - p.zeros
}

func tinyQuiet(x []float32, lo, hi int) int {
	cut := hi
	best := math.MaxFloat64
	for i := lo; i+320 <= hi; i += 160 {
		var power float64
		for _, v := range x[i : i+320] {
			power += float64(v * v)
		}
		if power <= best {
			best = power
			cut = i + 160
		}
	}
	return cut
}

// Quiet runs of 450 ms separate language decisions. Silero gates noise,
// while the adaptive 10 ms energy trace preserves brief acknowledgements.
func tinyPauses(engine TinyRuntime, x []float32, gap int) ([]tinyPart, bool, error) {
	probs, err := engine.VAD(x)
	if err != nil || len(probs) == 0 || len(x) < 160 {
		return nil, false, err
	}
	energy := make([]float64, len(x)/160)
	for i := range energy {
		for _, v := range x[i*160 : i*160+160] {
			energy[i] += float64(v * v)
		}
		energy[i] = math.Sqrt(energy[i] / 160)
	}
	sorted := slices.Clone(energy)
	slices.Sort(sorted)
	floor := sorted[len(sorted)*8/100]
	quiet := min(.025, max(.001, 1.8*floor))
	var parts []tinyPart
	first, last, count := 0, 0, 0
	finish := func() {
		if count >= 7 {
			a, b := first*160, (last+1)*160
			for _, p := range probs[a/512 : min(len(probs), (b+511)/512)] {
				if p >= .15 {
					parts = append(parts, tinyPart{start: a, end: b, pad: 1920})
					break
				}
			}
		}
		count = 0
	}
	for i, e := range energy {
		if e <= quiet {
			continue
		}
		if i-last > gap {
			finish()
		}
		if count == 0 {
			first = i
		}
		last = i
		count++
	}
	finish()
	return parts, floor > .005, nil
}

// A restricted pass can give the only installed pack near certainty even
// for another language. Only unrestricted scores can anchor a weak reply.
func tinyUnrestricted(engine TinyRuntime, audio []float32) (string, float32, error) {
	code, score, err := engine.Detect(audio, "")
	if key := tinyCode(code); key != "" {
		code = key
	}
	return code, score, err
}

func tinyRoute(ctx context.Context, e TinyRuntime, x []float32, fixed, candidates string) ([]tinyPart, error) {
	parts, noisy, err := tinyPauses(e, x, 45)
	if err != nil || len(parts) == 0 {
		return nil, err
	}
	var prior string
	if fixed == "" {
		code, score, err := tinyUnrestricted(e, x)
		if err != nil {
			return nil, err
		}
		if score >= .75 {
			prior = code
		}
	}
	strong := func(p tinyPart) bool { return p.code != "" && p.end-p.start >= tinyRate && p.score >= .55 }
	for i := range parts {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		p := &parts[i]
		if fixed != "" {
			p.code = fixed
			p.score = 1
			continue
		}
		if len(parts) == 1 && prior != "" {
			p.code = prior
			p.score = 1
			continue
		}
		audio, _ := p.clip(x)
		code, score, err := tinyUnrestricted(e, audio)
		if err != nil {
			return nil, err
		}
		// Longer phrases provide enough evidence even at a lower score.
		if code != "" && !tinyPresent(tinyCodes[code]) && (score >= .75 || score >= .65 && p.end-p.start >= 3*tinyRate) {
			p.code, p.score = code, score
			continue
		}
		installed, confidence, err := e.Detect(audio, candidates)
		if err != nil {
			return nil, err
		}
		p.code, p.score = tinyCode(installed), min(confidence, score)
		if !tinyPresent(tinyCodes[code]) {
			p.score = 0
		}
	}
	var groups []tinyPart
	last := ""
	for i, p := range parts {
		if !strong(p) {
			if last != "" {
				p.code = last
			} else {
				if prior != "" {
					p.code = prior
				}
				for _, q := range parts[i+1:] {
					if strong(q) {
						p.code = q.code
						break
					}
				}
			}
		}
		if p.code == "" {
			continue
		}
		last = p.code
		if n := len(groups); n > 0 && p.code != "ja" && groups[n-1].code == p.code && p.end-groups[n-1].start <= 35*tinyRate {
			groups[n-1].end = p.end
		} else {
			groups = append(groups, p)
		}
	}
	var out []tinyPart
	for _, p := range groups {
		if !tinyPresent(tinyCodes[p.code]) {
			out = append(out, p)
			continue
		}
		if p.code != "ja" {
			if len(groups) == 1 && len(x) <= 35*tinyRate {
				p.start = 0
				p.end = len(x)
			}
			out = append(out, p)
			continue
		}
		// Japanese needs shorter clauses and a silent tail. In noisy recordings
		// retain the natural room tone rather than inserting artificial silence.
		var fine []tinyPart
		if !noisy {
			fine, _, err = tinyPauses(e, x[p.start:p.end], 23)
			if err != nil {
				return nil, err
			}
		}
		if len(fine) == 0 {
			fine = []tinyPart{{end: p.end - p.start}}
		}
		for _, q := range fine {
			q.start += p.start
			q.end += p.start
			q.code = p.code
			q.pad = 1920
			q.zeros = 3200
			if noisy {
				q.pad = 3200
				q.zeros = 0
			}
			for q.end-q.start > 18*tinyRate {
				chunk := q
				chunk.end = tinyQuiet(x, q.start+14*tinyRate, q.start+18*tinyRate)
				out = append(out, chunk)
				q.start = chunk.end
			}
			out = append(out, q)
		}
	}
	return out, nil
}

type tinyWord struct {
	Text       string
	Start, End float64
	Join       bool
}

func tinySentences(out []Segment, words []tinyWord, offset, lo, hi float64) []Segment {
	var s Segment
	flush := func() {
		if s.Text != "" && s.End > s.Start {
			out = append(out, s)
		}
		s = Segment{}
	}
	for _, w := range words {
		text := strings.TrimSpace(w.Text)
		if text == "" {
			continue
		}
		start := max(lo, offset+w.Start)
		end := min(hi, offset+w.End)
		if s.Text != "" && (start-s.End >= .65 || start-s.Start >= 12) {
			flush()
		}
		if s.Text == "" {
			if len(out) > 0 {
				prev := &out[len(out)-1]
				// A decoder can emit punctuation during the artificial tail.
				// Keep it with the last sentence when there is no time left.
				if prev.End > hi-.001 {
					if !w.Join {
						prev.Text += " "
					}
					prev.Text += text
					continue
				}
				start = max(start, prev.End)
			}
			s.Start = min(start, hi-.001)
		} else if !w.Join {
			s.Text += " "
		}
		s.Text += text
		s.End = max(s.End, min(hi, max(end, s.Start+.001)))
		r, _ := utf8.DecodeLastRuneInString(text)
		if strings.ContainsRune("。！？.!?", r) || (strings.ContainsRune("，、；", r) && s.End-s.Start >= 3) {
			flush()
		}
	}
	flush()
	return out
}

package core

// 认说话人 and 整理原文 in Go: identify_speakers.py, and the speaker
// attribution of merge_diarize.py, from the mlx-audio-transcription skill,
// ported rule for rule so a recording gets the voices and the lines the
// scripts gave it. How an embedding is worked out is the caller's: the
// speech CLI now, an engine in this process later.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The script's defaults (--engine, --max-seconds, --min-score, --min-margin)
// and the lengths it goes by.
const (
	identifyEngine     = "coreml" // the only engine: its score alone decides
	identifyMaxSeconds = 60.0     // of a voice's turns to embed; the last may go over
	identifyMinScore   = 0.55     // the closest voiceprint's score, at least
	identifyMinMargin  = 0.02     // its lead over the next one, at least
	identifyMinTurn    = 1.5      // a clean turn's length, at least
	identifyMinSpeech  = 8.0      // of a voice's turns, or it isn't matched
)

// SpeakerMatch is what matching one voice of a recording found, in the
// script's fields: the voiceprint it is (Name, nil unless Accepted), the
// closest voiceprint's score, its lead over the next (Margin) and every
// voiceprint's score, all to four places; or, for a voice that couldn't be
// matched, a Score of 0 and the Reason.
type SpeakerMatch struct {
	Name     *string            `json:"name"`
	Score    float64            `json:"score"`
	Margin   *float64           `json:"margin,omitempty"`
	Scores   map[string]float64 `json:"scores,omitempty"`
	Accepted *bool              `json:"accepted,omitempty"`
	Reason   string             `json:"reason,omitempty"`
}

// SpeakerMatches are a recording's voices by number ("0", "1", …), what it
// keeps as its voices.
type SpeakerMatches map[string]SpeakerMatch

// An embedder works out the speaker embedding of a wav in an engine's space.
type embedder = func(ctx context.Context, wav, engine string) ([]float64, error)

type voiceprint struct {
	id  string
	emb []float64
}

// IdentifySpeakers matches each voice of a diarization of wav (16 kHz mono;
// segs as segmentsOf reads them) against the voiceprints in voiceprintDir, as
// identify_speakers.py does. A voice's longest clean turns, up to a minute,
// make one clip; embed works out its embedding, and the voiceprint closest to
// it names the voice when it scores at least 0.55 and leads the next by at
// least 0.02. A voiceprint without <id>.coreml.npy gets one worked out from
// <id>.wav and saved there, as the script saves it. embed failing leaves out
// that voiceprint, or leaves that voice unmatched; what stopped the script
// (audio ffmpeg can't cut, an embedding file that can't be read or is of
// another size) is an error.
func IdentifySpeakers(ctx context.Context, wav string, segs []segment, voiceprintDir string,
	embed func(ctx context.Context, wav, engine string) ([]float64, error)) (SpeakerMatches, error) {
	segs = byStart(segs)
	prints, err := loadVoiceprints(ctx, voiceprintDir, embed)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "actaviva-speakers")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out := SpeakerMatches{}
	for _, sp := range speakerIDs(segs) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := strconv.Itoa(sp)
		turns := speakerTurns(segs, sp)
		if turns == nil {
			out[key] = SpeakerMatch{Reason: "insufficient speech"}
			continue
		}
		clip, err := speakerAudio(ctx, wav, turns, sp, tmp)
		if err != nil {
			return nil, err
		}
		emb, err := embedding(ctx, embed, clip)
		if err != nil {
			return nil, err
		}
		if emb == nil || len(prints) == 0 {
			out[key] = SpeakerMatch{Reason: "no embedding/voiceprints"}
			continue
		}
		m, err := matchVoice(emb, prints)
		if err != nil {
			return nil, err
		}
		out[key] = m
	}
	return out, nil
}

// loadVoiceprints are the voiceprints of dir in the order the script globs
// them (by file name: every <id>.wav, whatever its id), each with its
// embedding, from <id>.coreml.npy or else worked out and saved there.
func loadVoiceprints(ctx context.Context, dir string, embed embedder) ([]voiceprint, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		entries = nil // a folder that can't be read has none, as for the script
	}
	out := []voiceprint{}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".wav")
		if !ok {
			continue
		}
		npy := filepath.Join(dir, id+"."+identifyEngine+".npy")
		var v []float64
		if _, err := os.Stat(npy); err == nil {
			if v, err = readNpy(npy); err != nil {
				return nil, fmt.Errorf("读不了声纹 %s：%v", filepath.Base(npy), err)
			}
		} else {
			if v, err = embedding(ctx, embed, filepath.Join(dir, e.Name())); err != nil {
				return nil, err
			}
			if v == nil {
				continue
			}
			if err := writeNpy(npy, v); err != nil {
				return nil, err
			}
		}
		out = append(out, voiceprint{id, v})
	}
	return out, nil
}

// embedding is embed's answer for wav in identifyEngine's space, nil where
// the script had none (embed failed, or gave nothing); only a cancelled ctx
// is an error.
func embedding(ctx context.Context, embed embedder, wav string) ([]float64, error) {
	v, err := embed(ctx, wav, identifyEngine)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil && len(v) == 0 {
		err = errors.New("没有算出声纹")
	}
	if err != nil {
		logf("speakers: no embedding for %s: %v", filepath.Base(wav), err)
		return nil, nil
	}
	return v, nil
}

// matchVoice scores a voice against every voiceprint: the best names it when
// it is close enough and clearly closer than the next. On a tie at the top
// the lead is 0, so a tie never names a voice.
func matchVoice(emb []float64, prints []voiceprint) (SpeakerMatch, error) {
	type scored struct {
		id    string
		score float64
	}
	ranked := make([]scored, len(prints))
	scores := make(map[string]float64, len(prints))
	for i, p := range prints {
		if len(p.emb) != len(emb) {
			return SpeakerMatch{}, fmt.Errorf("声纹 %s 是 %d 维的，这段声音是 %d 维", p.id, len(p.emb), len(emb))
		}
		s := scoreOf(emb, p.emb)
		if math.IsNaN(s) || math.IsInf(s, 0) {
			return SpeakerMatch{}, fmt.Errorf("声纹 %s 比不出分数", p.id)
		}
		ranked[i] = scored{p.id, s}
		scores[p.id] = pyRound(s, 4)
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	best, runner := ranked[0], 0.0
	if len(ranked) > 1 {
		runner = ranked[1].score
	}
	margin := best.score - runner
	accepted := best.score >= identifyMinScore && margin >= identifyMinMargin
	m := SpeakerMatch{Score: pyRound(best.score, 4), Scores: scores, Accepted: &accepted}
	rounded := pyRound(margin, 4)
	m.Margin = &rounded
	if accepted {
		m.Name = &best.id
	}
	return m, nil
}

// scoreOf is the script's cosine, a·b / (|a||b| + 1e-9). cosine leaves out
// the 1e-9, which can move a score across a threshold or a rounding.
func scoreOf(a, b []float64) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	return dot / (math.Sqrt(na)*math.Sqrt(nb) + 1e-9)
}

// byStart is a copy of segs in time order, as the scripts read a
// diarization: by start, keeping the file's order on a tie.
func byStart(segs []segment) []segment {
	out := slices.Clone(segs)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func speakerIDs(segs []segment) []int {
	out := []int{}
	for _, s := range segs {
		if !slices.Contains(out, s.Speaker) {
			out = append(out, s.Speaker)
		}
	}
	sort.Ints(out)
	return out
}

// speakerTurns are the turns of a voice that the script embeds: its longest
// clean turns (at least 1.5 s, no other voice over any of it; touching isn't
// over) until they come to a minute, in time order; its longest turns of any
// kind when the clean ones come to less than 8 s; nil when those do too.
// Lengths are the diarization's durations.
func speakerTurns(segs []segment, speaker int) []segment {
	var mine, others []segment
	for _, s := range segs {
		if s.Speaker == speaker {
			mine = append(mine, s)
		} else {
			others = append(others, s)
		}
	}
	clean := []segment{}
	for _, s := range mine {
		if s.Duration >= identifyMinTurn && !slices.ContainsFunc(others, func(o segment) bool {
			return min(o.End, s.End) > max(o.Start, s.Start)
		}) {
			clean = append(clean, s)
		}
	}
	picked, total := longestTurns(clean)
	if total < identifyMinSpeech {
		picked, total = longestTurns(mine)
	}
	if total < identifyMinSpeech {
		return nil
	}
	return picked
}

// longestTurns takes turns longest first (the earlier of two as long) until
// they come to identifyMaxSeconds, the last one going over, and puts them
// back in time order.
func longestTurns(turns []segment) ([]segment, float64) {
	byLength := slices.Clone(turns)
	sort.SliceStable(byLength, func(i, j int) bool { return byLength[i].Duration > byLength[j].Duration })
	picked, total := []segment{}, 0.0
	for _, s := range byLength {
		if total >= identifyMaxSeconds {
			break
		}
		picked = append(picked, s)
		total += s.Duration
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].Start < picked[j].Start })
	return picked, total
}

// speakerAudio cuts a voice's turns out of wav and joins them into one clip,
// with the script's ffmpeg commands: cut from and to the hundredth of a
// second, copying, so each piece starts and ends on ffmpeg's packets of the
// wav (up to 1024 samples late). Slicing the wav here instead would have to
// do the same to embed the same audio.
func speakerAudio(ctx context.Context, wav string, turns []segment, speaker int, dir string) (string, error) {
	var list strings.Builder
	for i, t := range turns {
		part := filepath.Join(dir, fmt.Sprintf("sp%d_%d.wav", speaker, i))
		if _, err := run(ctx, "ffmpeg", []string{"-y", "-v", "error", "-i", wav,
			"-ss", fmt.Sprintf("%.2f", t.Start), "-to", fmt.Sprintf("%.2f", t.End), "-c", "copy", part}, nil, ""); err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("切出声音失败：%w", err)
		}
		fmt.Fprintf(&list, "file '%s'\n", strings.ReplaceAll(part, "'", `'\''`))
	}
	listPath := filepath.Join(dir, fmt.Sprintf("sp%d.txt", speaker))
	if err := os.WriteFile(listPath, []byte(list.String()), 0o600); err != nil {
		return "", err
	}
	clip := filepath.Join(dir, fmt.Sprintf("sp%d_combo.wav", speaker))
	if _, err := run(ctx, "ffmpeg", []string{"-y", "-v", "error", "-f", "concat", "-safe", "0", "-i", listPath,
		"-c", "copy", clip}, nil, ""); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("拼接声音失败：%w", err)
	}
	return clip, nil
}

// MergeSpeakers gives each transcript segment its voice as merge_diarize.py
// does: the voice of the diarization segment over most of it (the earliest
// on a tie), when that covers at least a fifth of it, Conf being the share it
// covers, to three places; else the voice of the last segment that got one
// that way, or -1 before any, with Conf 0. Segments aren't split, and a gap
// between voices takes the voice before it. As a segment's voice can come
// from the one before, lines are all the transcript's segments in order,
// empty ones too; only Speaker and Conf change. With no diarization every
// segment is -1, as the transcript alone gives it.
func MergeSpeakers(lines []Line, segs []segment) []Line {
	diar := byStart(segs)
	out := slices.Clone(lines)
	prev, havePrev := -1, false
	for i := range out {
		s, e := out[i].Start, out[i].End
		dur := max(e-s, 1e-6)
		best, bestOv := -1, 0.0
		for j, d := range diar {
			// The script looks no further than half a second around the
			// segment; nothing further off is over it anyway.
			if d.End < s-0.5 {
				continue
			}
			if d.Start > e+0.5 {
				break
			}
			if ov := max(0, min(e, d.End)-max(s, d.Start)); ov > bestOv {
				best, bestOv = j, ov
			}
		}
		speaker, conf := -1, 0.0
		switch {
		case best >= 0 && bestOv/dur >= 0.2:
			speaker, conf = diar[best].Speaker, bestOv/dur
		case havePrev:
			speaker = prev
		}
		if conf > 0 {
			prev, havePrev = speaker, true
		}
		out[i].Speaker, out[i].Conf = speaker, pyRound(conf, 3)
	}
	return out
}

// pyRound is Python's round(x, places): the nearest decimal, a tie going to
// the even digit, as math.Round(x*1e4)/1e4 doesn't always (0.03125 rounds
// to 0.0312).
func pyRound(x float64, places int) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', places, 64), 64)
	return r
}

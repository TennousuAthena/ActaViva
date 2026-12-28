package core

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
)

// A speaker number exists only for the current recording. On Apple silicon
// use the installed speaker encoder. The portable path clusters voiced audio
// by pitch and cepstral envelope. It does not depend on which input is louder.
type LiveVoice struct {
	Vector []float64 `json:"vector"`
	Count  int       `json:"count"`
	Name   string    `json:"name"`
}

type LiveVoices []LiveVoice

func (bank *LiveVoices) Identify(ctx context.Context, pcm []byte, neural bool, known []LiveVoice) (int, string) {
	if len(pcm) < 16000 || ctx.Err() != nil {
		return -1, ""
	}
	if len(pcm) > 32000*10 {
		pcm = pcm[len(pcm)-32000*10:]
	}
	var v []float64
	name := ""
	short := neural && len(pcm) < 48000
	if short && (len(pcm) < 24000 || len(*bank) == 0) {
		return -1, ""
	}
	if neural && Speech != nil {
		if dir, err := os.MkdirTemp("", "actaviva-voice-"); err == nil {
			defer os.RemoveAll(dir)
			wav := filepath.Join(dir, "turn.wav")
			if saveWAV(wav, pcm) == nil {
				v, _ = Speech.Embed(ctx, wav, identifyEngine)
			}
		}
		if len(v) > 0 && !short {
			var prints []voiceprint
			for _, id := range VoiceIDs() {
				if e, err := readNpy(voiceNpy(id, identifyEngine)); err == nil && len(e) == len(v) {
					prints = append(prints, voiceprint{id, e})
				}
			}
			if len(prints) > 0 {
				if m, err := matchVoice(v, prints); err == nil && m.Name != nil && m.Score >= 0.63 && m.Margin != nil && *m.Margin >= 0.06 {
					name = VoiceName(*m.Name)
				}
			}
		}
	}
	if neural && Speech != nil && len(v) == 0 {
		return -1, ""
	}
	if len(v) == 0 {
		v = LiveSignature(pcm)
	}
	if len(v) == 0 || ctx.Err() != nil {
		return -1, ""
	}
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return -1, ""
		}
	}
	if !neural {
		if i, dist, gap := closestVoice(known, v); i >= 0 && dist < 0.5 && gap > 0.23 {
			name = known[i].Name
		}
	}
	i, d, gap := closestVoice(*bank, v)
	// A brief reply may match an established voice, but it must not name
	// someone, start a new cluster or change a voice's reference vector.
	if short {
		if i >= 0 && d < 0.65 && gap >= 0.12 {
			return i, (*bank)[i].Name
		}
		return -1, ""
	}
	if name != "" {
		for j, c := range *bank {
			if c.Name == name {
				return j, name
			}
		}
	}
	if i >= 0 && d < 1 && gap < 0.09 && name == "" {
		return -1, ""
	}
	if i < 0 || d >= 1 || (name != "" && (*bank)[i].Name != "" && (*bank)[i].Name != name) {
		if len(*bank) >= 32 {
			return -1, ""
		}
		*bank = append(*bank, LiveVoice{Vector: v, Count: 1, Name: name})
		return len(*bank) - 1, name
	}
	c := &(*bank)[i]
	if name != "" {
		c.Name = name
	}
	if d < 0.82 {
		c.Count = min(10, c.Count+1)
		for j, x := range v {
			c.Vector[j] += (x - c.Vector[j]) / float64(c.Count)
		}
	}
	return i, c.Name
}

func closestVoice(bank []LiveVoice, v []float64) (int, float64, float64) {
	best, second := math.Inf(1), math.Inf(1)
	index := -1
	for i, p := range bank {
		if len(p.Vector) != len(v) {
			continue
		}
		d := (1 - scoreOf(v, p.Vector)) / 0.55
		if len(v) == signatureSize {
			sum := 0.0
			for j := 1; j < len(v); j++ {
				z := v[j] - p.Vector[j]
				sum += z * z
			}
			d = math.Hypot(math.Abs(v[0]-p.Vector[0])/0.40, math.Sqrt(sum)/1.22)
		}
		if d < best {
			index, second, best = i, best, d
		} else if d < second {
			second = d
		}
	}
	return index, best, second - best
}

const signatureSize = 13

// Analyze 40 ms frames at 8 kHz. Keep pitched frames only, so long pauses,
// background hiss and very short interjections don't create new speakers.
func LiveSignature(pcm []byte) []float64 {
	const n = 320
	var coeff [24]float64
	for j := range coeff {
		hz := 90 * math.Pow(40, float64(j)/23)
		coeff[j] = 2 * math.Cos(2*math.Pi*hz/8000)
	}
	var pitches []float64
	vec := make([]float64, signatureSize)
	for off := 0; off+n*4 <= len(pcm); off += 4 * 160 {
		var frame [n]float64
		sum := 0.0
		for i := range frame {
			p := pcm[off+i*4:]
			x := (float64(int16(binary.LittleEndian.Uint16(p))) + float64(int16(binary.LittleEndian.Uint16(p[2:])))) / 65536
			frame[i] = x
			sum += x
		}
		power := 0.0
		for i := range frame {
			frame[i] -= sum / n
			power += frame[i] * frame[i]
		}
		if power/n < 0.000018 {
			continue
		}
		best, lag := 0.48, 0
		for k := 21; k <= 110; k++ {
			var dot, a, b float64
			for i := k; i < n; i += 2 {
				x, y := frame[i], frame[i-k]
				dot += x * y
				a += x * x
				b += y * y
			}
			if c := dot/(math.Sqrt(a*b)+1e-9) - float64(k)*0.00085; c > best {
				best = c
				lag = k
			}
		}
		if lag == 0 {
			continue
		}
		pitches = append(pitches, math.Log(8000/float64(lag)))
		for i := range frame {
			frame[i] *= 0.54 - 0.46*math.Cos(2*math.Pi*float64(i)/(n-1))
		}
		for j, w := range coeff {
			var a, b float64
			for _, x := range frame {
				a, b = x+w*a-b, a
			}
			value := math.Log(1e-6 + math.Max(0, a*a+b*b-w*a*b)/power)
			for k := 1; k < len(vec); k++ {
				vec[k] += value * math.Cos(math.Pi*float64(k)*(float64(j)+0.5)/24)
			}
		}
	}
	if len(pitches) < 12 {
		return nil
	}
	slices.Sort(pitches)
	vec[0] = pitches[len(pitches)/2]
	for j := 1; j < len(vec); j++ {
		vec[j] /= float64(len(pitches) * 24)
	}
	return vec
}

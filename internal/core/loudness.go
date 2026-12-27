package core

// How loud a sound is, LoudRate times a second, one byte each with the loud
// end of speech at 255. While a recording plays, the page opens the
// speaker's mouth by it.

import (
	"actaviva/internal/i18n"
	"bufio"
	"context"
	"io"
	"math"
	"os"
	"sort"
)

// LoudRate is how many levels a second of sound gets.
const LoudRate = 25

// Loudness reads how loud a sound file is. With a cache path, the levels are
// kept there and read back until the sound file is newer.
func Loudness(src, cache string) ([]byte, error) {
	st, err := os.Stat(src)
	if err != nil || st.IsDir() {
		return nil, i18n.Error("无音频")
	}
	if cache != "" {
		if c, err := os.Stat(cache); err == nil && !c.ModTime().Before(st.ModTime()) {
			if b, err := os.ReadFile(cache); err == nil && len(b) > 0 {
				return b, nil
			}
		}
	}
	const rate = 8000
	tmp, err := os.CreateTemp("", "actaviva-*.wav")
	if err != nil {
		return nil, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if err := toWAV(context.Background(), src, tmp.Name(), rate, 0, 0); err != nil {
		return nil, i18n.Error("无法读取音频：%v", err)
	}
	w, err := openPCM(tmp.Name())
	if err != nil {
		return nil, i18n.Error("无法读取音频：%v", err)
	}
	defer w.f.Close()
	r := bufio.NewReaderSize(io.NewSectionReader(w.f, w.offset, 2*w.frames), 1<<16)
	win := make([]byte, 2*rate/LoudRate)
	rms := []float64{}
	for {
		n, err := io.ReadFull(r, win)
		if n >= 2 {
			var sum float64
			for i := 0; i+1 < n; i += 2 {
				v := float64(int16(uint16(win[i]) | uint16(win[i+1])<<8))
				sum += v * v
			}
			rms = append(rms, math.Sqrt(sum/float64(n/2)))
		}
		if err != nil {
			break
		}
	}
	levels := scaleLoud(rms)
	if cache != "" {
		_ = os.WriteFile(cache, levels, 0o644)
	}
	return levels, nil
}

// scaleLoud puts the loud end of speech, the 95th percentile, at 255.
func scaleLoud(rms []float64) []byte {
	sorted := append([]float64(nil), rms...)
	sort.Float64s(sorted)
	top := 1.0
	if len(sorted) > 0 {
		top = math.Max(top, sorted[len(sorted)*95/100])
	}
	out := make([]byte, len(rms))
	for i, v := range rms {
		out[i] = byte(math.Min(255, math.Round(v/top*255)))
	}
	return out
}

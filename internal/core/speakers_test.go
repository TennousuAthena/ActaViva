package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A made-up voice: a stretch of a recording held at one level.
type levelSpan struct {
	a, b  float64
	level int16
}

// writeLevels writes secs seconds of 16 kHz mono 16-bit audio, silent but
// for spans; a later span wins where two meet.
func writeLevels(t *testing.T, path string, secs float64, spans ...levelSpan) {
	t.Helper()
	n := int(secs * 16000)
	pcm := make([]byte, 2*n)
	for _, s := range spans {
		for i := int(s.a * 16000); i < int(s.b*16000) && i < n; i++ {
			binary.LittleEndian.PutUint16(pcm[2*i:], uint16(s.level))
		}
	}
	h := []byte("RIFF")
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(pcm)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint32(h, 16000)
	h = binary.LittleEndian.AppendUint32(h, 32000)
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(pcm)))
	if err := os.WriteFile(path, append(h, pcm...), 0o600); err != nil {
		t.Fatal(err)
	}
}

// heard is what a fake embedder heard in a clip: the levels in it (silence
// left out), the one held longest, and how long the clip plays.
type heard struct {
	file   string
	engine string
	levels map[int16]int
	main   int16
	secs   float64
}

func listen(path string) (heard, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return heard{}, err
	}
	for off := 12; off+8 <= len(raw); {
		id, size := string(raw[off:off+4]), int(binary.LittleEndian.Uint32(raw[off+4:]))
		off += 8
		if id != "data" {
			off += size + size%2
			continue
		}
		data := raw[off:min(off+size, len(raw))]
		h := heard{file: filepath.Base(path), levels: map[int16]int{}, secs: float64(len(data)/2) / 16000}
		for i := 0; i+1 < len(data); i += 2 {
			if v := int16(binary.LittleEndian.Uint16(data[i:])); v != 0 {
				h.levels[v]++
			}
		}
		for v, c := range h.levels {
			if c > h.levels[h.main] {
				h.main = v
			}
		}
		return h, nil
	}
	return heard{}, errors.New("no audio")
}

// fakeEmbedder gives each level its made-up embedding, and keeps what it heard.
type fakeEmbedder struct {
	vecs  map[int16][]float64
	heard []heard
}

func (f *fakeEmbedder) embed(_ context.Context, wav, engine string) ([]float64, error) {
	h, err := listen(wav)
	if err != nil {
		return nil, err
	}
	h.engine = engine
	f.heard = append(f.heard, h)
	if v, ok := f.vecs[h.main]; ok {
		return v, nil
	}
	return nil, errors.New("not a voice")
}

func (f *fakeEmbedder) clip(name string) *heard {
	for i := range f.heard {
		if f.heard[i].file == name {
			return &f.heard[i]
		}
	}
	return nil
}

func seg(sp int, a, b float64) segment {
	return segment{Start: a, End: b, Speaker: sp, Duration: b - a}
}

func sameJSON(t *testing.T, got any, want string) {
	t.Helper()
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var g, w any
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
}

func TestSpeakerTurnsPicksLongestCleanTurns(t *testing.T) {
	segs := byStart([]segment{
		// Voice 0: three 30 s turns: the two earliest make a minute.
		seg(0, 200, 230), seg(0, 0, 30), seg(0, 100, 130),
		// Voice 1: a turn that only touches voice 0's, one too short and
		// one under voice 2's: 6 s of clean speech isn't enough.
		seg(1, 230, 236), seg(1, 40, 41), seg(1, 310, 315),
		// Voice 2: a turn under voice 1's, then 25 + 40 s clean, taken
		// longest first: 40 then 25, past the minute.
		seg(2, 300, 325), seg(2, 600, 625), seg(2, 700, 740),
		// Voice 3: 7.5 s in all.
		seg(3, 500, 505), seg(3, 506, 508.5),
	})
	starts := func(turns []segment) []float64 {
		out := []float64{}
		for _, s := range turns {
			out = append(out, s.Start)
		}
		return out
	}
	if got := starts(speakerTurns(segs, 0)); !reflect.DeepEqual(got, []float64{0, 100}) {
		t.Errorf("voice 0: %v", got)
	}
	if got := starts(speakerTurns(segs, 1)); !reflect.DeepEqual(got, []float64{40, 230, 310}) {
		t.Errorf("voice 1 takes all its turns: %v", got)
	}
	if got := starts(speakerTurns(segs, 2)); !reflect.DeepEqual(got, []float64{600, 700}) {
		t.Errorf("voice 2: %v", got)
	}
	if got := speakerTurns(segs, 3); got != nil {
		t.Errorf("voice 3 has too little speech: %v", got)
	}
	// Clean turns of at least 8 s are all that's taken, even when a longer
	// turn overlaps another voice.
	segs = byStart([]segment{seg(0, 0, 5), seg(0, 6, 9), seg(0, 10, 40), seg(1, 39, 45)})
	if got := starts(speakerTurns(segs, 0)); !reflect.DeepEqual(got, []float64{0, 6}) {
		t.Errorf("clean only: %v", got)
	}
}

func TestIdentifySpeakers(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	vp := filepath.Join(dir, "voiceprints")
	if err := os.MkdirAll(vp, 0o755); err != nil {
		t.Fatal(err)
	}
	// 嘉慧 and 浩然 have their embeddings; 欣怡's is worked out from the audio.
	writeLevels(t, filepath.Join(vp, "jiahui.wav"), 1, levelSpan{0, 1, 7000})
	writeLevels(t, filepath.Join(vp, "haoran.wav"), 1, levelSpan{0, 1, 7000})
	writeLevels(t, filepath.Join(vp, "xinyi.wav"), 2, levelSpan{0, 2, 3000})
	for id, v := range map[string][]float64{"jiahui": {0.9, 0.1, 0, 0}, "haoran": {0, 1, 0, 0}} {
		if err := writeNpy(filepath.Join(vp, id+".coreml.npy"), v); err != nil {
			t.Fatal(err)
		}
	}
	// Only the coreml embeddings count.
	if err := writeNpy(filepath.Join(vp, "haoran.camplusplus.npy"), []float64{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vp, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Voice 0 (level 1000) is 嘉慧; voice 1 is as close to 浩然 as to 欣怡;
	// voice 2 speaks 3.5 s; voice 3 is closest to 嘉慧, but not close enough.
	// Voice 0's last turn is under voice 3's: it is left out of voice 0's
	// clip, while voice 3, short of clean speech, takes all its turns.
	wav := filepath.Join(dir, "audio16k.wav")
	writeLevels(t, wav, 40,
		levelSpan{0.5, 4.5, 1000}, levelSpan{5.5, 9, 1000}, levelSpan{10, 12, 1000},
		levelSpan{13, 17, 2000}, levelSpan{18, 22.5, 2000},
		levelSpan{23, 25, 4000}, levelSpan{25.5, 27, 4000},
		levelSpan{28, 33, 5000}, levelSpan{34, 38, 5000},
		levelSpan{37.5, 39, 1000})
	segs := []segment{
		seg(0, 0.5, 4.5), seg(0, 5.5, 9), seg(0, 10, 12),
		seg(1, 13, 17), seg(1, 18, 22.5),
		seg(2, 23, 25), seg(2, 25.5, 27),
		seg(3, 28, 33), seg(3, 34, 38),
		seg(0, 37.5, 39),
	}
	f := &fakeEmbedder{vecs: map[int16][]float64{
		1000: {1, 0, 0, 0},
		2000: {0, 1, 1, 0},
		3000: {0, 0, 1, 0},
		5000: {0.5, 0, 0, 0.8660254037844386},
	}}
	got, err := IdentifySpeakers(context.Background(), wav, segs, vp, f.embed)
	if err != nil {
		t.Fatal(err)
	}
	// What identify_speakers.py prints for the same voices.
	sameJSON(t, got, `{
		"0": {"name": "jiahui", "score": 0.9939, "margin": 0.9939, "scores": {"haoran": 0.0, "jiahui": 0.9939, "xinyi": 0.0}, "accepted": true},
		"1": {"name": null, "score": 0.7071, "margin": 0.0, "scores": {"haoran": 0.7071, "jiahui": 0.0781, "xinyi": 0.7071}, "accepted": false},
		"2": {"name": null, "score": 0.0, "reason": "insufficient speech"},
		"3": {"name": null, "score": 0.4969, "margin": 0.4969, "scores": {"haoran": 0.0, "jiahui": 0.4969, "xinyi": 0.0}, "accepted": false}}`)

	if v, err := readNpy(filepath.Join(vp, "xinyi.coreml.npy")); err != nil || !reflect.DeepEqual(v, []float64{0, 0, 1, 0}) {
		t.Errorf("欣怡's embedding is saved: %v %v", v, err)
	}
	if len(f.heard) != 4 || f.heard[0].file != "xinyi.wav" {
		t.Fatalf("embedded %+v", f.heard)
	}
	for _, h := range f.heard {
		if h.engine != "coreml" {
			t.Errorf("%s embedded with %s", h.file, h.engine)
		}
	}
	// Each clip is its voice's turns alone, about as long as they are:
	// cuts land on ffmpeg's packets, up to 64 ms late at each end.
	for _, c := range []struct {
		clip   string
		levels []int16
		secs   float64
	}{{"sp0_combo.wav", []int16{1000}, 9.5}, {"sp1_combo.wav", []int16{2000}, 8.5}, {"sp3_combo.wav", []int16{1000, 5000}, 9}} {
		h := f.clip(c.clip)
		if h == nil {
			t.Errorf("%s wasn't embedded", c.clip)
			continue
		}
		levels := []int16{}
		for _, v := range []int16{1000, 2000, 4000, 5000} {
			if h.levels[v] > 0 {
				levels = append(levels, v)
			}
		}
		if !reflect.DeepEqual(levels, c.levels) || h.secs < c.secs-0.2 || h.secs > c.secs+0.2 {
			t.Errorf("%s: levels %v, %.3f s; want %v, %.1f s", c.clip, levels, h.secs, c.levels, c.secs)
		}
	}

	// With no voiceprints the voices are cut and embedded, and none is matched.
	f.heard = nil
	got, err = IdentifySpeakers(context.Background(), wav, segs, filepath.Join(dir, "none"), f.embed)
	if err != nil {
		t.Fatal(err)
	}
	none := `{"name": null, "score": 0.0, "reason": "no embedding/voiceprints"}`
	sameJSON(t, got, `{"0": `+none+`, "1": `+none+`, "2": {"name": null, "score": 0.0, "reason": "insufficient speech"}, "3": `+none+`}`)
	if len(f.heard) != 3 {
		t.Errorf("embedded %d clips", len(f.heard))
	}

	// A voice the embedder can't make out stays unmatched; the others don't mind.
	delete(f.vecs, 2000)
	got, err = IdentifySpeakers(context.Background(), wav, segs, vp, f.embed)
	if err != nil {
		t.Fatal(err)
	}
	if got["1"].Reason != "no embedding/voiceprints" || got["0"].Name == nil || *got["0"].Name != "jiahui" {
		t.Errorf("%+v", got)
	}
}

func TestIdentifySpeakersStops(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	vp := filepath.Join(dir, "voiceprints")
	if err := os.MkdirAll(vp, 0o755); err != nil {
		t.Fatal(err)
	}
	wav := filepath.Join(dir, "audio16k.wav")
	writeLevels(t, wav, 10, levelSpan{0, 9, 1000})
	segs := []segment{seg(0, 0, 9)}
	f := &fakeEmbedder{vecs: map[int16][]float64{1000: {1, 0, 0, 0}}}

	// An embedding of another size stops it, as numpy stopped the script.
	writeLevels(t, filepath.Join(vp, "haoran.wav"), 1, levelSpan{0, 1, 7000})
	if err := writeNpy(filepath.Join(vp, "haoran.coreml.npy"), []float64{1, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := IdentifySpeakers(context.Background(), wav, segs, vp, f.embed); err == nil || !strings.Contains(err.Error(), "维") {
		t.Errorf("another size: %v", err)
	}
	// So does an embedding file that isn't one.
	if err := os.WriteFile(filepath.Join(vp, "haoran.coreml.npy"), []byte("not numpy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := IdentifySpeakers(context.Background(), wav, segs, vp, f.embed); err == nil {
		t.Error("a broken embedding file")
	}
	// And audio that can't be cut.
	if _, err := IdentifySpeakers(context.Background(), filepath.Join(dir, "missing.wav"), segs, t.TempDir(), f.embed); err == nil {
		t.Error("missing audio")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := IdentifySpeakers(ctx, wav, segs, t.TempDir(), f.embed); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestIdentifySpeakersWithoutVoices(t *testing.T) {
	// No voices: nothing to cut, yet the voiceprints are read and a missing
	// embedding is saved, as the script does first.
	dir := t.TempDir()
	writeLevels(t, filepath.Join(dir, "xinyi.wav"), 1, levelSpan{0, 1, 3000})
	f := &fakeEmbedder{vecs: map[int16][]float64{3000: {0, 0, 1, 0}}}
	got, err := IdentifySpeakers(context.Background(), filepath.Join(dir, "missing.wav"), nil, dir, f.embed)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(got); string(raw) != "{}" {
		t.Errorf("%s", raw)
	}
	if _, err := readNpy(filepath.Join(dir, "xinyi.coreml.npy")); err != nil {
		t.Error(err)
	}
}

func TestMergeSpeakers(t *testing.T) {
	// Out of order, as a file may have them; 2 and 1 start together.
	segs := []segment{
		seg(1, 9, 20), seg(0, 0, 10), seg(0, 20, 22),
		seg(2, 30, 40), seg(1, 30, 35),
		seg(3, 100, 113),
	}
	spans := [][2]float64{
		{-2, -1},     // before any voice: -1
		{1, 5},       // all voice 0
		{8, 12},      // 2 s of 0, 3 s of 1
		{19, 21},     // 1 s of 1 and 1 s of 0: the earlier one, 1
		{24, 26},     // a gap takes the voice before it, sure of nothing
		{29, 31},     // 1 s each of 2 and 1, which start together: 2, as listed first
		{36, 46},     // 4 s of 2 in 10: 0.4
		{39.5, 49.5}, // 0.5 s of 2 in 10, under a fifth: the voice before
		{50, 50},     // no length
		{100, 116},   // 13 s of 3 in 16: 0.8125, which rounds to 0.812
		{112, 112.5}, // inside voice 3: all of it
		{120, 126},   // after the last voice: the voice before
	}
	lines := make([]Line, len(spans))
	for i, s := range spans {
		lines[i] = Line{Idx: i, Start: s[0], End: s[1], Speaker: 7, Conf: 0.9, Text: "x"}
	}
	got := MergeSpeakers(lines, segs)
	type sc struct {
		sp   int
		conf float64
	}
	want := []sc{{-1, 0}, {0, 1}, {1, 0.75}, {1, 0.5}, {1, 0}, {2, 0.5}, {2, 0.4}, {2, 0}, {2, 0}, {3, 0.812}, {3, 1}, {3, 0}}
	for i, w := range want {
		g := got[i]
		if g.Speaker != w.sp || g.Conf != w.conf || g.Start != spans[i][0] || g.End != spans[i][1] || g.Idx != i || g.Text != "x" {
			t.Errorf("segment %d: %+v, want voice %d %v", i, g, w.sp, w.conf)
		}
	}
	if lines[1].Speaker != 7 || segs[0].Speaker != 1 {
		t.Error("the inputs change")
	}
	for _, l := range MergeSpeakers(lines[:3], nil) {
		if l.Speaker != -1 || l.Conf != 0 {
			t.Errorf("no diarization: %+v", l)
		}
	}
}

// assignSpeakers, which 认人 uses on older recordings, goes by other rules:
// any overlap at all, else a voice within a second, else none.
func TestMergeSpeakersDiffersFromAssignSpeakers(t *testing.T) {
	segs := []segment{seg(0, 0, 10), seg(1, 12, 20), seg(0, 30, 31), seg(1, 40, 50), seg(0, 51, 60)}
	lines := []Line{
		{Idx: 0, Start: 1, End: 9},       // both: 0
		{Idx: 1, Start: 19.5, End: 29},   // 0.5 s of 1 in 9.5, under a fifth: 0 before it, or 1
		{Idx: 2, Start: 24, End: 25},     // no voice within a second: 0 before it, or none
		{Idx: 3, Start: 41, End: 49},     // both: 1
		{Idx: 4, Start: 50.6, End: 50.9}, // 0.1 s before a turn of 0: 1 before it, or 0
	}
	for i := range lines {
		lines[i].Speaker = -1
	}
	merged := []int{}
	for _, l := range MergeSpeakers(lines, segs) {
		merged = append(merged, l.Speaker)
	}
	assigned := []int{-1, -1, -1, -1, -1}
	for idx, sp := range assignSpeakers(lines, segs) {
		assigned[idx] = sp
	}
	if !reflect.DeepEqual(merged, []int{0, 0, 0, 1, 1}) || !reflect.DeepEqual(assigned, []int{0, 1, -1, 1, 0}) {
		t.Errorf("merge %v, assign %v", merged, assigned)
	}
}

func TestPyRound(t *testing.T) {
	// Python's round() of each.
	for _, c := range []struct {
		x      float64
		places int
		want   float64
	}{
		{0.03125, 4, 0.0312}, {0.0625, 3, 0.062}, {0.8125, 3, 0.812}, {0.4375, 3, 0.438},
		{0.5555, 3, 0.555}, {0.1235, 3, 0.123}, {2.675, 2, 2.67}, {0.12345, 4, 0.1235},
		{0.99995, 4, 1}, {1.00005, 4, 1.0001}, {0.00015, 4, 0.0001}, {0.75, 3, 0.75},
	} {
		if got := pyRound(c.x, c.places); got != c.want {
			t.Errorf("round(%v, %d) = %v, want %v", c.x, c.places, got, c.want)
		}
	}
	if got := pyRound(-0.00004, 4); got != 0 {
		t.Errorf("%v", got)
	}
}

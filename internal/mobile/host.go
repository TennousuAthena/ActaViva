//go:build harmony || mobile

package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// question is an Ask the app hasn't answered.
type question struct {
	answer   chan []byte
	progress func(float64)
}

// hook gives the library what the app offers to do.
func (s *Session) hook(o Options) {
	if slices.Contains(o.Offers, "waveCodec") && slices.Contains(o.Offers, "waveQueue") {
		core.WaveCodec = hostMedia{s}
	}
	if slices.Contains(o.Offers, "media") {
		core.Media = hostMedia{s}
	}
	if slices.Contains(o.Offers, "speech") {
		core.Speech = hostSpeech{s}
	}
	if slices.Contains(o.Offers, "offline") {
		core.Speech = offlineHost{hostSpeech{s}}
		core.SystemASR = hostSystem{s}
	}
	if slices.Contains(o.Offers, "system") {
		core.SystemASR = hostSystem{s}
	}
	if slices.Contains(o.Offers, "secrets") {
		core.Secrets = &hostSecrets{s: s, kept: maps.Clone(o.Secrets)}
	}
}

// ask has the app do something and waits for it. The app gets a moment to
// stop when it is no longer wanted, so that it doesn't write to a file the
// library is about to remove.
func (s *Session) ask(ctx context.Context, name string, args core.F, out any, progress func(float64)) error {
	id := s.lastID.Add(1)
	q := &question{answer: make(chan []byte, 1), progress: progress}
	s.mu.Lock()
	s.asked[id] = q
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.asked, id)
		s.mu.Unlock()
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.send(Ask, id, core.F{"name": name, "args": args})
	var raw []byte
	select {
	case raw = <-q.answer:
	case <-ctx.Done():
		s.send(Drop, id, nil)
		select {
		case <-q.answer:
		case <-time.After(5 * time.Second):
		}
		return ctx.Err()
	}
	var reply struct {
		Data  json.RawMessage
		Error string
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return err
	}
	if reply.Error != "" {
		return hostError(reply.Error)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(reply.Data, out)
}

// Answer gives the library what it asked for: {"data": …} or {"error": code}.
func (s *Session) Answer(id int64, data []byte) {
	s.mu.Lock()
	q := s.asked[id]
	s.mu.Unlock()
	if q == nil {
		return
	}
	select {
	case q.answer <- slices.Clone(data):
	default:
	}
}

// Advance says how far the app is with an Ask.
func (s *Session) Advance(id int64, done float64) {
	s.mu.Lock()
	q := s.asked[id]
	s.mu.Unlock()
	if q != nil && q.progress != nil && !math.IsNaN(done) {
		q.progress(min(1, max(0, done)))
	}
}

// hostError says in the app's words what the client reports with a code.
func hostError(code string) error {
	switch code {
	case "cancelled":
		return context.Canceled
	case "unreadable":
		return i18n.Error("无法读取此文件")
	case "no_audio":
		return i18n.Error("此文件不含音频")
	case "write":
		return i18n.Error("无法写入音频，请检查磁盘空间")
	case "too_short":
		return i18n.Error("音频过短")
	case "unknown_model":
		return i18n.Error("模型不存在")
	case "download":
		return i18n.Error("模型下载失败")
	case "model":
		return i18n.Error("模型运行出错")
	}
	return errors.New(code)
}

type hostMedia struct{ s *Session }

func (h hostMedia) Probe(ctx context.Context, path string) (core.MediaInfo, error) {
	var v struct {
		Audio            bool
		Tracks           int
		Seconds, Created float64
	}
	if err := h.s.ask(ctx, "media.probe", core.F{"path": path}, &v, nil); err != nil {
		return core.MediaInfo{}, err
	}
	info := core.MediaInfo{Audio: v.Audio, Tracks: v.Tracks, Seconds: v.Seconds}
	if v.Created > 0 {
		info.Created = time.UnixMilli(int64(v.Created * 1000))
	}
	return info, nil
}

func (h hostMedia) WAV(ctx context.Context, src, dst string, rate int, from, seconds float64) error {
	return h.s.ask(ctx, "media.wav", core.F{"source": src, "target": dst, "rate": rate, "from": from, "seconds": seconds}, nil, nil)
}

func (h hostMedia) M4A(ctx context.Context, srcs []string, dst string, kbps int) error {
	return h.s.ask(ctx, "media.m4a", core.F{"sources": srcs, "target": dst, "kbps": kbps}, nil, nil)
}

type hostSegment struct {
	Start, End float64
	Text       string
}

func segments(in []hostSegment) []core.Segment {
	out := make([]core.Segment, len(in))
	for i, v := range in {
		out[i] = core.Segment(v)
	}
	return out
}

type hostSpeech struct{ s *Session }

type offlineHost struct{ hostSpeech }

func (h offlineHost) Available(ctx context.Context, feature, locale string) bool {
	check, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var ready bool
	return h.s.ask(check, "speech.ready", core.F{"feature": feature, "locale": locale}, &ready, nil) == nil && ready
}

func (h hostSpeech) Diarize(ctx context.Context, wav string, speakers int, progress func(float64)) ([]byte, error) {
	var raw json.RawMessage
	err := h.s.ask(ctx, "speech.diarize", core.F{"path": wav, "speakers": speakers}, &raw, progress)
	return raw, err
}

func (h hostSpeech) Embed(ctx context.Context, wav, engine string) ([]float64, error) {
	var v []float64
	err := h.s.ask(ctx, "speech.embed", core.F{"path": wav, "engine": engine}, &v, nil)
	return v, err
}

func (h hostSpeech) Transcribe(ctx context.Context, wav, lang, model, hint string, progress func(float64)) (core.SpeechTranscript, error) {
	var v struct {
		Segments []hostSegment
		Model    string
		Seconds  float64
	}
	err := h.s.ask(ctx, "speech.transcribe", core.F{"path": wav, "language": lang, "model": model, "hint": hint}, &v, progress)
	return core.SpeechTranscript{Segments: segments(v.Segments), Model: v.Model, Seconds: v.Seconds}, err
}

type hostSystem struct{ s *Session }

func (h hostSystem) Status(ctx context.Context, locale string, prepare bool) (string, error) {
	var state string
	err := h.s.ask(ctx, "system.status", core.F{"locale": locale, "prepare": prepare}, &state, nil)
	return state, err
}

func (h hostSystem) Recognize(ctx context.Context, audio core.SystemAudio, locale string, progress func(float64)) ([]core.Segment, error) {
	var v []hostSegment
	err := h.s.ask(ctx, "system.recognize", core.F{"path": audio.Path, "seconds": audio.Seconds, "locale": locale}, &v, progress)
	return segments(v), err
}

type hostSecrets struct {
	s    *Session
	mu   sync.Mutex
	kept map[string]string
}

func (h *hostSecrets) Load() map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return maps.Clone(h.kept)
}

// Save returns once the app has them in a safe place, or fails the change.
func (h *hostSecrets) Save(v map[string]string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if maps.Equal(v, h.kept) {
		return nil
	}
	ctx, cancel := context.WithTimeout(h.s.ctx, 15*time.Second)
	defer cancel()
	if err := h.s.ask(ctx, "secrets.save", core.F{"secrets": v}, nil, nil); err != nil {
		return i18n.Error("无法保存密钥")
	}
	h.kept = maps.Clone(v)
	return nil
}

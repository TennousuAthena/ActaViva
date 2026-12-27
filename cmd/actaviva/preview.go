package main

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"actaviva/internal/core"
	"actaviva/modules/speech"
)

// LivePreview is only the latest part of a recording. The saved audio always
// goes through the full pipeline, including speaker identification and timing.
type LivePreview struct {
	State string `json:"state"` // connecting, listening, missing, failed or changed
	Text  string `json:"text"`
	Draft string `json:"draft"`
}

// The preview belongs to a single recording and a single ASR destination.
// live.Mutex protects the view and the producer. The worker never touches the
// recorder, even when the next recording starts before it has disconnected.
type previewSession struct {
	asr      core.ASRSettings
	language string
	view     LivePreview
	frames   chan []byte
	cancel   context.CancelFunc
}

func canPreview(a core.ASRSettings) bool {
	return core.LocalPreview(a) && (a.Provider != "builtin" || engine != nil)
}

func startPreview(s core.Settings) *previewSession {
	ctx, cancel := context.WithCancel(context.Background())
	p := &previewSession{asr: s.ASR, language: s.Language, view: LivePreview{State: "connecting"},
		frames: make(chan []byte, 80), cancel: cancel} // eight seconds at the meter cadence
	go p.run(ctx)
	return p
}

func (p *previewSession) snapshot() *LivePreview {
	if p == nil {
		return nil
	}
	v := p.view
	return &v
}

func (p *previewSession) active() bool {
	return p != nil && (p.view.State == "connecting" || p.view.State == "listening")
}

// The recorder must never wait for model loading, inference or the network.
// If a worker falls far behind, stop previewing rather than splice unrelated
// words together. The recording itself continues without a gap.
func (p *previewSession) offer(pcm []byte) {
	if !p.active() || len(pcm) == 0 {
		return
	}
	select {
	case p.frames <- pcm:
	default:
		p.view.State = "failed"
		p.cancel()
	}
}

func (p *previewSession) finish() {
	if p == nil {
		return
	}
	if p.asr.Provider == "omlx" && p.view.State == "listening" {
		// Send the protocol's stop and drain the acknowledgement off the UI path.
		close(p.frames)
		time.AfterFunc(2*time.Second, p.cancel)
	} else {
		p.cancel()
	}
}

// Bound the text copied to each level-meter update, on a UTF-8 boundary.
func previewTail(text string) string {
	const limit = 2048
	if len(text) <= limit {
		return text
	}
	i := len(text) - limit
	for !utf8.RuneStart(text[i]) {
		i++
	}
	return strings.Clone(text[i:])
}

func (v *LivePreview) add(text string, final bool) {
	if !final {
		v.Draft = previewTail(text)
		return
	}
	v.Text = previewTail(v.Text + text)
	v.Draft = ""
}

func (p *previewSession) update(fn func(*LivePreview)) {
	live.Lock()
	defer live.Unlock()
	if live.preview == p && p.active() {
		fn(&p.view)
	}
}

func (p *previewSession) run(ctx context.Context) {
	defer p.cancel()
	ready := func() { p.update(func(v *LivePreview) { v.State = "listening" }) }
	var err error
	if p.asr.Provider == "omlx" {
		err = core.StreamOMLX(ctx, p.asr, p.language, p.frames, ready, func(delta string) {
			p.update(func(v *LivePreview) { v.add(delta, true) })
		})
	} else {
		err = p.builtin(ctx, ready)
	}
	if err != nil && ctx.Err() == nil {
		p.update(func(v *LivePreview) {
			v.State = "failed"
			if errors.Is(err, speech.ErrDownload) {
				v.State = "missing"
			}
		})
	}
}

func (p *previewSession) builtin(ctx context.Context, ready func()) error {
	stream, err := engine.OpenPreview(ctx, speech.Options{Language: p.language, Model: p.asr.Model, Context: core.VocabHint()})
	if err != nil {
		return err
	}
	defer stream.Close()
	ready()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case pcm, ok := <-p.frames:
			if !ok {
				return nil
			}
			captions, err := stream.Feed(ctx, pcm)
			if err != nil {
				return err
			}
			for _, c := range captions {
				p.update(func(v *LivePreview) {
					text := c.Text
					if c.Final && text != "" {
						text += "\n"
					}
					v.add(text, c.Final)
				})
			}
		}
	}
}

// RetryLivePreview restarts only the preview. A new service must wait for a
// new recording. Audio recorded during a failed connection is not replayed.
func (Library) RetryLivePreview() {
	s := core.LoadSettings()
	live.Lock()
	defer live.Unlock()
	p := live.preview
	if live.dir == "" || live.paused || p == nil || (p.view.State != "failed" && p.view.State != "missing") || p.asr != s.ASR || !canPreview(s.ASR) {
		return
	}
	p.cancel()
	_ = live.rec.ReadPreview()
	live.preview = startPreview(s)
	if text := strings.TrimSpace(p.view.Text); text != "" {
		live.preview.view.Text = previewTail(text + "\n")
	}
}

func previewSettingsChanged(a core.ASRSettings) {
	live.Lock()
	defer live.Unlock()
	if p := live.preview; p != nil && p.asr != a {
		p.cancel()
		p.view.State = "changed"
	}
}

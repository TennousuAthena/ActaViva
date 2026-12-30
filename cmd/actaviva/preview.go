package main

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"actaviva/internal/core"
	"actaviva/modules/media"
	"actaviva/modules/speech"
)

// LivePreview is only the latest part of a recording. The saved audio always
// goes through the full pipeline, including speaker identification and timing.
type LivePreview struct {
	PackNotice   string `json:"pack_notice"`
	BuiltinModel string `json:"builtin_model"`
	Session      int    `json:"session"`
	Revision     int    `json:"revision"`
	Pending      string `json:"pending"`
	System       bool   `json:"system"`
	State        string `json:"state"` // connecting, listening, missing, system_unavailable, failed or changed
	Text         string `json:"text"`
	Draft        string `json:"draft"`
}

// The preview belongs to a single recording and a single ASR destination.
// live.Mutex protects the view and the producer. The worker never touches the
// recorder, even when the next recording starts before it has disconnected.
type previewSession struct {
	book     *meeting
	asr      core.ASRSettings
	language string
	view     LivePreview
	frames   chan []byte
	cancel   context.CancelFunc
	// The recognizer starts at zero again on retry and sees an extra second
	// of silence on every pause. Neither should move the recording clock.
	origin float64
	pauses []int
}

func (p *previewSession) flushPause() {
	if p.asr.Provider == "builtin" && p.book != nil {
		at := int(math.Round((p.book.end-p.origin)*16000)) + len(p.pauses)*16000
		p.pauses = append(p.pauses, at)
	}
	p.offer(make([]byte, 32000))
}

func (p *previewSession) seconds(sample int) float64 {
	position := sample
	for _, at := range p.pauses {
		if sample <= at {
			break
		}
		position -= min(sample-at, 16000)
	}
	return p.origin + float64(position)/16000
}

type systemListener interface {
	Listen(ctx context.Context, locale string) (media.DictationStream, error)
}

func canPreview(a core.ASRSettings) bool {
	_, system := core.SystemASR.(systemListener)
	return (core.LocalPreview(a) && (a.Provider != "builtin" || a.Model == core.TinyModel || engine != nil)) || (system && !a.DisableSystem)
}

func startPreview(s core.Settings) *previewSession {
	ctx, cancel := context.WithCancel(context.Background())
	p := &previewSession{asr: s.ASR, language: core.CanonicalLanguage(s.Language), view: LivePreview{State: "connecting"},
		frames: make(chan []byte, 80), cancel: cancel} // eight seconds at the meter cadence
	go p.run(ctx)
	return p
}

func (p *previewSession) snapshot() *LivePreview {
	if p == nil {
		return nil
	}
	v := p.view
	if m := p.book; m != nil {
		v.Session = m.Session
		v.Revision = m.Revision
		v.Pending = m.pending
	}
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
	if (p.asr.Provider == "omlx" || (p.asr.Provider == "builtin" && p.asr.Model == core.TinyModel)) && !p.view.System && p.view.State == "listening" {
		// Send the protocol's stop or flush any buffered clause off the UI path.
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
	sys, available := core.SystemASR.(systemListener)
	backup := available && !p.asr.DisableSystem
	ready := func() { p.update(func(v *LivePreview) { v.State = "listening" }) }
	err := errors.ErrUnsupported
	if p.asr.Provider == "omlx" && core.LocalPreview(p.asr) {
		// Leave room in the eight-second audio buffer for the local
		// recognizer if the server never acknowledges the handshake.
		primary, cancel := context.WithCancel(ctx)
		defer cancel()
		var timeout *time.Timer
		if backup {
			timeout = time.AfterFunc(5*time.Second, cancel)
			defer timeout.Stop()
		}
		err = core.StreamOMLX(primary, p.asr, p.language, p.frames, func() {
			if timeout != nil {
				timeout.Stop()
			}
			ready()
		}, func(delta string) {
			p.update(func(v *LivePreview) { v.add(delta, true); p.book.delta(delta) })
		})
	} else if p.asr.Provider == "builtin" && core.LocalPreview(p.asr) {
		if p.asr.Model == core.TinyModel {
			err = p.tiny(ctx, ready)
			if core.TinyMissingPack(err) {
				p.update(func(v *LivePreview) { v.State = "missing"; v.PackNotice = err.Error() })
				return
			}
		} else if engine != nil {
			err = p.builtin(ctx, ready)
		}
	}
	// A remote service is never opened for preview. If the selected local
	// stream breaks, continue with new frames and retain its final words.
	if backup && err != nil && ctx.Err() == nil {
		p.update(func(v *LivePreview) {
			if p.book != nil {
				p.book.commit(p.book.pending)
			}
			v.State = "connecting"
			v.Draft = ""
		})
		stream, openErr := sys.Listen(ctx, core.SystemLocale(p.language))
		if openErr != nil && !errors.Is(err, speech.ErrDownload) {
			if ctx.Err() == nil {
				p.update(func(v *LivePreview) { v.State = "system_unavailable" })
			}
			return
		}
		if openErr == nil {
			defer stream.Close()
			p.update(func(v *LivePreview) {
				v.System = true
				v.BuiltinModel = ""
				v.State = "listening"
				if v.Text != "" && !strings.HasSuffix(v.Text, "\n") {
					v.add("\n", true)
				}
			})
			err = p.feed(ctx, func(pcm []byte) error {
				captions, err := stream.Feed(ctx, pcm)
				if err != nil {
					return err
				}
				for _, c := range captions {
					p.caption(c.Text, c.Final, 0, 0)
				}
				return nil
			})
		}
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

func (p *previewSession) tiny(ctx context.Context, ready func()) error {
	stream, err := core.OpenTinyPreview(p.language)
	if err != nil {
		return err
	}
	defer stream.Close()
	p.update(func(v *LivePreview) { v.BuiltinModel = core.TinyModel })
	ready()
	onCaption := func(text string, first, end int) { p.caption(text, true, first, end) }
	onWarn := func(message string) { p.update(func(v *LivePreview) { v.PackNotice = message }) }
	if err := p.feed(ctx, func(pcm []byte) error {
		return stream.Feed(ctx, pcm, onCaption, onWarn)
	}); err != nil {
		return err
	}
	return stream.Flush(ctx, onCaption, onWarn)
}

func (p *previewSession) builtin(ctx context.Context, ready func()) error {
	stream, err := engine.OpenPreview(ctx, speech.Options{Language: core.NormalizeLanguage(p.language), Model: p.asr.Model, Context: core.VocabHint()})
	if err != nil {
		return err
	}
	defer stream.Close()
	if m, ok := speechModel(p.asr.Model); ok {
		p.update(func(v *LivePreview) { v.BuiltinModel = m.ID })
	}
	ready()
	return p.feed(ctx, func(pcm []byte) error {
		captions, err := stream.Feed(ctx, pcm)
		if err != nil {
			return err
		}
		for _, c := range captions {
			p.caption(c.Text, c.Final, c.StartSample, c.EndSample)
		}
		return nil
	})
}

func (p *previewSession) caption(text string, final bool, first, end int) {
	if final && text != "" {
		text += "\n"
	}
	p.update(func(v *LivePreview) {
		v.add(text, final)
		if final && p.book != nil {
			if end > first {
				p.book.commitRange(text, p.seconds(first), p.seconds(end))
			} else {
				p.book.commit(text)
			}
		}
	})
}

func (p *previewSession) feed(ctx context.Context, feed func([]byte) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case pcm, ok := <-p.frames:
			if !ok {
				return nil
			}
			if err := feed(pcm); err != nil {
				return err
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
	if live.dir == "" || live.paused || p == nil || p.active() || p.view.State == "changed" || p.asr != s.ASR || !canPreview(s.ASR) {
		return
	}
	p.cancel()
	_ = live.rec.ReadPreview()
	live.preview = startPreview(s)
	live.preview.book = p.book
	live.preview.origin = live.last.Seconds
	if m := p.book; m != nil {
		m.commit(m.pending)
		m.samples = nil
		m.start = live.last.Seconds
		m.end = m.start
	}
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

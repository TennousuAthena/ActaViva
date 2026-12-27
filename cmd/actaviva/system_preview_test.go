package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"actaviva/internal/core"
	"actaviva/modules/media"
)

// Only the stream is available while recording. Calling file recognition or
// asking to install a language from the recorder would panic this test.
type testListener struct {
	core.SystemRecognizer
	locale              string
	pcm                 []byte
	closed, unavailable bool
}

func (l *testListener) Listen(_ context.Context, locale string) (media.DictationStream, error) {
	l.locale = locale
	if l.unavailable {
		return nil, errors.ErrUnsupported
	}
	return l, nil
}
func (l *testListener) Feed(_ context.Context, pcm []byte) ([]media.Phrase, error) {
	l.pcm = append(l.pcm, pcm...)
	return []media.Phrase{{Text: "Two.", Final: true}, {Text: "Next"}}, nil
}
func (l *testListener) Close() error { l.closed = true; return nil }

func TestSystemPreview(t *testing.T) {
	local := httptest.NewServer(http.NotFoundHandler())
	defer local.Close()
	old, previous := core.SystemASR, live.preview
	defer func() { core.SystemASR, live.preview = old, previous }()
	for _, tc := range []struct {
		name, provider           string
		off, cancel, unavailable bool
	}{
		{"omlx unavailable", "omlx", false, false, false},
		{"remote service has no live access", "custom", false, false, false},
		{"disabled", "custom", true, false, false},
		{"cancelled", "custom", false, true, false},
		{"missing language", "custom", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := &testListener{unavailable: tc.unavailable}
			core.SystemASR = l
			a := core.ASRSettings{Provider: tc.provider, BaseURL: "https://example.invalid/v1", DisableSystem: tc.off}
			if a.Provider == "omlx" {
				a.BaseURL = local.URL + "/v1"
			}
			if canPreview(a) == tc.off {
				t.Fatal("wrong live preview availability")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := &previewSession{asr: a, language: "English", cancel: cancel, frames: make(chan []byte, 1), view: LivePreview{State: "connecting", Text: "One.", Draft: "abandoned"}}
			live.preview = p
			p.offer([]byte{1, 2})
			close(p.frames)
			if tc.cancel {
				cancel()
			}
			p.run(ctx)
			if tc.off || tc.cancel {
				if l.locale != "" || p.view.System {
					t.Error("offline stream opened")
				}
			} else if tc.unavailable {
				if p.view.State != "system_unavailable" || p.view.System {
					t.Fatal(p.view)
				}
			} else if !p.view.System || l.locale != "en-US" || !l.closed || !bytes.Equal(l.pcm, []byte{1, 2}) || p.view.Text != "One.\nTwo.\n" || p.view.Draft != "Next" {
				t.Fatalf("unexpected offline preview: %+v", p.view)
			}
		})
	}
}

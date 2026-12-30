package core

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/websocket"
)

// Live transcription never authorizes another destination. In particular,
// an oMLX preset can point at a different computer or a forwarding gateway.
func LocalPreview(a ASRSettings) bool {
	if a.Provider == "builtin" {
		return a.Model != TinyModel || tinyPreviewAvailable()
	}
	_, ok := realtimeURL(a)
	return ok
}

func realtimeURL(a ASRSettings) (string, bool) {
	if a.Provider != "omlx" || !ASRLocal(a) {
		return "", false
	}
	endpoint := ASREndpoint(a)
	u, err := url.Parse(endpoint)
	if err != nil || !IsLocalURL(endpoint) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/audio/transcriptions") {
		return "", false
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return "", false
	}
	return u.String() + "/realtime", true
}

var errStream = errors.New("oMLX realtime transcription unavailable")

// StreamOMLX sends only live PCM, never a file or a previous recording.
// The server authenticates the start message, then accepts binary frames.
// Closing frames finishes a session. Cancelling ctx abandons it immediately.
func StreamOMLX(ctx context.Context, a ASRSettings, language string, frames <-chan []byte, ready func(), delta func(string)) error {
	endpoint, ok := realtimeURL(a)
	if !ok {
		return errStream
	}
	job, err := newASRJob(ctx, a)
	if err != nil {
		return errStream
	}
	// DialContext performs a single handshake without following redirects.
	config, err := websocket.NewConfig(endpoint, "http://localhost")
	if err != nil {
		return errStream
	}
	connect, cancel := context.WithTimeout(ctx, 5*time.Second)
	ws, err := config.DialContext(connect)
	cancel()
	if err != nil {
		return errStream
	}
	ws.MaxPayloadBytes = 2 << 20
	defer ws.Close()
	interrupt := context.AfterFunc(ctx, func() { _ = ws.SetDeadline(time.Now()) })
	defer interrupt()
	_ = ws.SetDeadline(time.Now().Add(30 * time.Second))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	start := map[string]string{"type": "start", "model": job.model, "api_key": job.key}
	if lang := normalizeLanguage(language); lang != "" {
		start["language"] = lang
	}
	if websocket.JSON.Send(ws, start) != nil {
		return errStream
	}
	type message struct {
		Type  string `json:"type"`
		Delta string `json:"delta"`
	}
	var ack message
	if websocket.JSON.Receive(ws, &ack) != nil || ack.Type != "ready" {
		return errStream
	}
	_ = ws.SetDeadline(time.Time{})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	ready()
	events := make(chan message, 16)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(events)
		for {
			var m message
			if websocket.JSON.Receive(ws, &m) != nil {
				return
			}
			select {
			case events <- m:
			case <-done:
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case frame, open := <-frames:
			_ = ws.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if !open {
				frames = nil
				_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
				if websocket.JSON.Send(ws, map[string]string{"type": "stop"}) != nil {
					return errStream
				}
			} else if len(frame) > 0 && websocket.Message.Send(ws, frame) != nil {
				return errStream
			}
			// The reader writes pongs too. A stale audio deadline breaks
			// the connection at the first server ping during a pause.
			_ = ws.SetWriteDeadline(time.Time{})
		case m, open := <-events:
			if !open {
				return errStream
			}
			switch m.Type {
			case "transcript.delta":
				delta(m.Delta)
			case "transcript.done":
				// The final text repeats the deltas already displayed.
				if frames == nil {
					return nil
				}
				return errStream
			case "error":
				return errStream // never show or log an untrusted response
			}
		}
	}
}

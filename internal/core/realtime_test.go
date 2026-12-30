package core

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestPreviewIsLocal(t *testing.T) {
	for _, a := range []ASRSettings{
		{}, {Provider: "custom", BaseURL: defaultASRBase}, {Provider: "openai"},
		{Provider: "omlx", BaseURL: "http://192.168.1.2:8000/v1"},
		{Provider: "omlx", BaseURL: "https://localhost.example.org/v1"},
		{Provider: "omlx", BaseURL: "http://127.0.0.1:3425/v1"},
		{Provider: "omlx", BaseURL: "http://user@localhost:8000/v1"},
		{Provider: "omlx", BaseURL: "https://localhost:8000/v1?token=x"},
	} {
		if LocalPreview(a) {
			t.Errorf("unexpected preview for %s %s", a.Provider, a.BaseURL)
		}
	}
	if !LocalPreview(ASRSettings{Provider: "builtin"}) {
		t.Fatal("no built-in preview")
	}
	for base, want := range map[string]string{"": "ws://127.0.0.1:8000/v1/audio/transcriptions/realtime", "https://[::1]:4567/v1/": "wss://[::1]:4567/v1/audio/transcriptions/realtime"} {
		if got, ok := realtimeURL(ASRSettings{Provider: "omlx", BaseURL: base}); !ok || got != want {
			t.Errorf("got %q", got)
		}
	}
}

func previewEndpoint(t *testing.T, handler http.Handler) ASRSettings {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"status":"healthy"}`) })
	mux.Handle("/v1/audio/transcriptions/realtime", handler)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return ASRSettings{Provider: "omlx", BaseURL: s.URL + "/v1", Model: "test"}
}

func TestStreamOMLX(t *testing.T) {
	t.Setenv("OMLX_API_KEY", "default-only")
	pcm := []byte{0, 1, 2, 3, 4, 5}
	a := previewEndpoint(t, websocket.Handler(func(ws *websocket.Conn) {
		_ = ws.SetDeadline(time.Now().Add(3 * time.Second))
		var s map[string]string
		if websocket.JSON.Receive(ws, &s) != nil || s["type"] != "start" || s["model"] != "test" || s["language"] != "Chinese" || s["api_key"] != "" {
			t.Error("bad handshake or key crossed endpoints")
			return
		}
		_ = websocket.Message.Send(ws, `{"type":"ready"}`)
		var frame []byte
		if websocket.Message.Receive(ws, &frame) != nil || !bytes.Equal(pcm, frame) {
			t.Error("bad audio")
			return
		}
		_ = websocket.Message.Send(ws, `{"type":"transcript.delta","delta":"Hello"}`)
		if websocket.JSON.Receive(ws, &s) != nil || s["type"] != "stop" {
			t.Error("no stop")
			return
		}
		_ = websocket.Message.Send(ws, `{"type":"transcript.delta","delta":" world"}`)
		_ = websocket.Message.Send(ws, `{"type":"transcript.done","text":"Hello world"}`)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	frames := make(chan []byte, 1)
	var text string
	err := StreamOMLX(ctx, a, "zh", frames, func() { frames <- pcm }, func(delta string) {
		text += delta
		if text == "Hello" {
			close(frames)
		}
	})
	if err != nil || text != "Hello world" {
		t.Fatalf("%q %v", text, err)
	}
}

func TestPreviewRejectsRedirectAndError(t *testing.T) {
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer trap.Close()
	for _, server := range []http.Handler{http.RedirectHandler(trap.URL, 307), websocket.Handler(func(ws *websocket.Conn) {
		var msg map[string]string
		if websocket.JSON.Receive(ws, &msg) != nil || msg["api_key"] != "specific" {
			t.Error("missing saved key")
		}
		_ = websocket.Message.Send(ws, `{"type":"error","detail":"specific"}`)
	})} {
		a := previewEndpoint(t, server)
		a.APIKey = "specific"
		if err := StreamOMLX(t.Context(), a, "", nil, func() { t.Error("unexpected ready") }, func(string) { t.Error("no text expected") }); err != errStream {
			t.Error("expected sanitized failure")
		}
	}
}

func TestPreviewCancelHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	a := previewEndpoint(t, websocket.Handler(func(ws *websocket.Conn) {
		var m map[string]string
		_ = websocket.JSON.Receive(ws, &m)
		cancel()
		_ = websocket.JSON.Receive(ws, &m)
	}))
	start := time.Now()
	if err := StreamOMLX(ctx, a, "", nil, func() {}, func(string) {}); err == nil || time.Since(start) > 2*time.Second {
		t.Error("did not cancel stalled handshake")
	}
}

// Opt in to using the installed local service. Send only the synthetic clip.
func TestOMLXLivePreview(t *testing.T) {
	if os.Getenv("ACTAVIVA_PREVIEW_LIVE") == "" {
		t.Skip("requires local oMLX")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	frames := make(chan []byte, 1)
	started := time.Now()
	var text string
	var beforeStop bool
	var stopped atomic.Bool
	data := bytes.Index(testSpeech, []byte("data"))
	if data < 0 {
		t.Fatal("no PCM")
	}
	err := StreamOMLX(ctx, ASRSettings{Provider: "omlx"}, "English", frames, func() {
		t.Logf("ready after %v", time.Since(started))
		go func() {
			samples := append(bytes.Clone(testSpeech[data+8:]), make([]byte, 32000*8)...)
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			defer close(frames)
			defer stopped.Store(true)
			for len(samples) > 0 {
				n := min(len(samples), 3200)
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
				select {
				case <-ctx.Done():
					return
				case frames <- samples[:n]:
				}
				samples = samples[n:]
			}
		}()
	}, func(delta string) {
		text += delta
		t.Logf("delta after %v: %q", time.Since(started), delta)
		if !stopped.Load() && strings.Contains(strings.ToLower(text), "test") {
			beforeStop = true
		}
	})
	if err != nil || !beforeStop {
		t.Fatalf("live result %q, %v", text, err)
	}
}

// A ping arrives after the last audio write's two-second timeout. The
// reader must still be able to write its pong during a recording pause.
func TestStreamOMLXIdlePing(t *testing.T) {
	frames := make(chan []byte, 1)
	a := previewEndpoint(t, websocket.Handler(func(ws *websocket.Conn) {
		_ = ws.SetDeadline(time.Now().Add(6 * time.Second))
		var start map[string]string
		if websocket.JSON.Receive(ws, &start) != nil {
			return
		}
		_ = websocket.JSON.Send(ws, map[string]string{"type": "ready"})
		var frame []byte
		if websocket.Message.Receive(ws, &frame) != nil {
			return
		}
		time.Sleep(2100 * time.Millisecond)
		ping := websocket.Codec{Marshal: func(any) ([]byte, byte, error) { return []byte("alive"), websocket.PingFrame, nil }}
		if ping.Send(ws, nil) != nil {
			return
		}
		_ = websocket.JSON.Send(ws, map[string]string{"type": "transcript.delta", "delta": "resumed"})
		if websocket.JSON.Receive(ws, &start) != nil || start["type"] != "stop" {
			return
		}
		_ = websocket.JSON.Send(ws, map[string]string{"type": "transcript.done"})
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	err := StreamOMLX(ctx, a, "", frames, func() { frames <- []byte{0, 0} }, func(string) { close(frames) })
	if err != nil {
		t.Fatal(err)
	}
}

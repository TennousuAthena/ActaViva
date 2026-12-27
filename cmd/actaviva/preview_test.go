package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"actaviva/internal/core"
	"actaviva/modules/recorder"
	"golang.org/x/net/websocket"
)

func TestPreviewText(t *testing.T) {
	var v LivePreview
	v.add("One", false)
	v.add("One, two", false)
	if v.Text != "" || v.Draft != "One, two" {
		t.Fatal(v)
	}
	v.add("One, two.", true)
	v.add(" Three", true)
	if v.Text != "One, two. Three" || v.Draft != "" {
		t.Fatal(v)
	}
	v.add(strings.Repeat("结束。", 800), true)
	if !utf8.ValidString(v.Text) || len(v.Text) > 2048 || !strings.HasSuffix(v.Text, "结束。") {
		t.Fatal("truncated mid-character")
	}
}

func TestPreviewChoice(t *testing.T) {
	isolatedHome(t)
	l := Library{}
	if l.RecordChoice().DisablePreview {
		t.Error("preview unexpectedly off")
	}
	choice := RecordOptions{Sources: "mic", Microphone: "test", DisablePreview: true}
	l.SaveRecordChoice(choice)
	if got := l.RecordChoice(); got != choice {
		t.Fatalf("choice not saved: %+v", got)
	}
}

func TestPreviewBackpressure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &previewSession{frames: make(chan []byte, 1), cancel: cancel, view: LivePreview{State: "connecting"}}
	p.offer([]byte{1, 2})
	p.offer([]byte{3, 4})
	if p.active() || p.view.State != "failed" || ctx.Err() == nil {
		t.Fatal("slow preview did not stop")
	}
	if !bytes.Equal(<-p.frames, []byte{1, 2}) {
		t.Fatal("dropped oldest audio")
	}
	p.offer([]byte{5, 6})
	if len(p.frames) > 0 {
		t.Fatal("accepted audio after failure")
	}
}

// Only ReadPreview may be used during a retry. The live recorder and its
// files must not be stopped or reopened, even when the socket is lost.
type retryRecorder struct {
	recorder.Recorder
	drained int
}

func (r *retryRecorder) ReadPreview() []byte {
	r.drained++
	return []byte{9, 9}
}

func TestPreviewDisconnectAndRetry(t *testing.T) {
	isolatedHome(t)
	var count atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"healthy"}`)) })
	mux.Handle("/v1/audio/transcriptions/realtime", websocket.Handler(func(ws *websocket.Conn) {
		_ = ws.SetDeadline(time.Now().Add(4 * time.Second))
		var start map[string]string
		if websocket.JSON.Receive(ws, &start) != nil || start["type"] != "start" {
			t.Error("no handshake")
			return
		}
		n := count.Add(1)
		_ = websocket.Message.Send(ws, `{"type":"ready"}`)
		if n == 1 {
			_ = websocket.Message.Send(ws, `{"type":"transcript.delta","delta":"One."}`)
			return // lost connection before stop
		}
		var frame []byte
		if websocket.Message.Receive(ws, &frame) != nil || !bytes.Equal(frame, []byte{1, 2}) {
			t.Error("old audio replayed")
			return
		}
		_ = websocket.Message.Send(ws, `{"type":"transcript.delta","delta":"Two."}`)
		_ = websocket.Message.Receive(ws, &frame) // closed on settings change
	}))
	server := httptest.NewServer(mux)
	defer server.Close()
	s, err := core.UpdateSettings(func(s *core.Settings) { s.ASR = core.ASRSettings{Provider: "omlx", BaseURL: server.URL + "/v1"} })
	if err != nil {
		t.Fatal(err)
	}
	rec := &retryRecorder{}
	live.Lock()
	oldRec, oldDir, oldPreview := live.rec, live.dir, live.preview
	first := startPreview(s)
	live.rec, live.dir, live.preview = rec, "test", first
	live.Unlock()
	defer func() {
		live.Lock()
		live.preview.cancel()
		live.rec, live.dir, live.preview = oldRec, oldDir, oldPreview
		live.Unlock()
	}()
	l := Library{}
	wait := func(state, word string) {
		t.Helper()
		until := time.Now().Add(3 * time.Second)
		for {
			got := l.LiveState()
			if got.Recording && got.Preview.State == state && strings.Contains(got.Preview.Text, word) {
				return
			}
			if time.Now().After(until) {
				t.Fatalf("wanted %q and %q, got %+v", state, word, got.Preview)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait("failed", "One.")
	l.RetryLivePreview()
	wait("listening", "One.")
	if rec.drained != 1 {
		t.Error("buffer from dropped connection not discarded")
	}
	live.Lock()
	live.preview.offer([]byte{1, 2})
	live.Unlock()
	wait("listening", "Two.")
	first.update(func(*LivePreview) { t.Error("stale preview updated the card") })
	previewSettingsChanged(core.ASRSettings{Provider: "custom"})
	l.RetryLivePreview()
	wait("changed", "Two.")
	if count.Load() != 2 {
		t.Fatal("unexpected reconnect")
	}
}

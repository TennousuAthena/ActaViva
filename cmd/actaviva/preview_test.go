package main

import (
	"bytes"
	"context"
	"encoding/json"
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

// The AI receives a bounded window. Older material and anything spoken
// during the request must still be reachable at its recorded time.
func TestPreviewMapWindow(t *testing.T) {
	d := LiveDocument{}
	for i := range 65 {
		start := float64(i * 60)
		d.Lines = append(d.Lines, core.LiveLine{Index: i, Start: start, End: start + 5, Text: "Review the design changes"})
	}
	d.settled = d.beforeWindow(0, 60-28)
	d.Topics = []core.LiveBranch{{Title: "Delivery", Points: []core.LivePoint{{Index: 50, Start: 3000, Text: "Ready Friday"}}}}
	d.outline(60)
	seen := map[int]int{}
	for _, branch := range d.Topics {
		for _, point := range branch.Points {
			seen[point.Index]++
			if point.Start != d.Lines[point.Index].Start {
				t.Fatal("the map lost the evidence time")
			}
		}
	}
	for i := range d.Lines {
		if expected := i < 32 || i == 50 || i >= 60; expected != (seen[i] == 1) || seen[i] > 1 {
			t.Fatalf("wrong number of references for %d: %d", i, seen[i])
		}
	}
	d.outline(0)
	count := 0
	for _, b := range d.Topics {
		count += len(b.Points)
	}
	if count != len(d.Lines) {
		t.Fatalf("lost original turns after switching off AI: %d", count)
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
	first.book = newMeeting(s.LiveSummary())
	defer first.book.close()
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
	doc := l.LiveDocument(first.book.Session)
	if len(doc.Lines) != 2 || doc.Lines[0].Text != "One." || doc.Lines[1].Text != "Two." || len(doc.Topics) == 0 {
		t.Fatalf("retry lost the live meeting: %+v", doc)
	}
	if len(l.LiveDocument(first.book.Session+1).Lines) > 0 {
		t.Error("stale session accessed the meeting")
	}
	previewSettingsChanged(core.ASRSettings{Provider: "custom"})
	l.RetryLivePreview()
	wait("changed", "Two.")
	if count.Load() != 2 {
		t.Fatal("unexpected reconnect")
	}
}

func TestLiveCaptionRecordingClock(t *testing.T) {
	book := &meeting{worker: make(chan liveClip, 2)}
	first, later := bytes.Repeat([]byte{0, 8}, 16000), bytes.Repeat([]byte{0, 16}, 16000)
	book.audio(first)
	book.audio(later)
	book.commitRange("First.", 0, 1)
	select {
	case clip := <-book.worker:
		if !bytes.Equal(clip.pcm, first) {
			t.Fatal("the following voice leaked into the first turn")
		}
	default:
		t.Fatal("missing audio")
	}
	if book.Lines[0].Start != 0 || book.Lines[0].End != 1 {
		t.Fatalf("decode latency moved citation: %+v", book.Lines)
	}
	// After retry at 7 seconds, two pauses each insert one unrecorded second.
	book.end = 9
	p := &previewSession{asr: core.ASRSettings{Provider: "builtin"}, book: book, origin: 7, frames: make(chan []byte, 2), view: LivePreview{State: "listening"}}
	p.flushPause()
	book.end = 10
	p.flushPause()
	for sample, want := range map[int]float64{0: 7, 16000: 8, 32000: 9, 40000: 9, 48000: 9, 64000: 10, 72000: 10, 80000: 10, 88000: 10.5} {
		if got := p.seconds(sample); got != want {
			t.Errorf("at %d samples: %g, want %g", sample, got, want)
		}
	}
}

func TestLiveMapKeepsOlderDecisions(t *testing.T) {
	d := LiveDocument{Topics: []core.LiveBranch{{Title: "Rollout", Points: []core.LivePoint{{Index: 1, Text: "Friday", Start: 4, Kind: "decision"}, {Index: 8, Text: "Test", Start: 15}}}}}
	d.settled = d.beforeWindow(28, 5)
	if len(d.settled) != 1 || len(d.settled[0].Points) != 1 || len(d.Topics[0].Points) != 2 {
		t.Fatal("incorrectly split an earlier summary")
	}
	d.Lines = make([]core.LiveLine, 33)
	d.Topics = []core.LiveBranch{{Title: "Rollout", Points: []core.LivePoint{{Index: 8, Text: "Run tests", Start: 15}}}}
	d.outline(33)
	if len(d.Topics) != 1 || len(d.Topics[0].Points) != 2 || d.Topics[0].Points[0].Kind != "decision" || d.Topics[0].Points[1].Text != "Run tests" {
		t.Fatalf("lost or duplicated a fact: %+v", d.Topics)
	}
}

func TestAutomaticLiveSummary(t *testing.T) {
	isolatedHome(t)
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case 3:
			close(started)
			<-release
		}
		const raw = `{"topics":[{"title":"Opening hours","points":[{"index":0,"text":"Weekends"}]}]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": raw}}}})
	}))
	defer server.Close()
	defer close(release)
	v := core.LLMService{ID: "one", Provider: "magpie", BaseURL: server.URL + "/v1", Model: "selected"}
	v.Consent = v.Notice().Scope
	s, err := core.UpdateSettings(func(s *core.Settings) { s.PutService(v) })
	if err != nil {
		t.Fatal(err)
	}
	m := newMeeting(s.LiveSummary())
	live.Lock()
	old := live.preview
	live.preview = &previewSession{book: m}
	live.Unlock()
	defer func() { live.Lock(); m.close(); live.preview = old; live.Unlock() }()
	add := func(text string) {
		live.Lock()
		defer live.Unlock()
		m.next = time.Now() // exercise each batch without the normal interval
		m.commit(text)
	}
	result := func() LiveDocument {
		t.Helper()
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
			live.Lock()
			busy := m.scheduled
			live.Unlock()
			if !busy {
				return Library{}.LiveDocument(m.Session)
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("live summary did not finish")
		return LiveDocument{}
	}
	add("The library opens on weekends.")
	if d := result(); d.Model != v.Model || d.Summarized != 1 || d.Failed || d.Topics[0].Title != "Opening hours" {
		t.Fatalf("no automatic summary: %+v", d)
	}
	add("Who will staff the room?")
	if d := result(); !d.Failed || d.Summarized != 1 || len(d.Topics) != 2 || d.Topics[0].Title != "Opening hours" {
		t.Fatalf("failure discarded prior work or new text: %+v", d)
	}
	add("We will recruit volunteers.")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no recovery on new speech")
	}
	liveSummaryChanged("another service")
	add("This sentence stays local.")
	if d := result(); d.Updating || d.Model != "" || len(d.Lines) != 4 || d.Summarized != 1 || calls.Load() != 3 {
		t.Fatalf("service change did not stop live uploads: %+v", d)
	}
}

func TestLiveSummaryDuringNotes(t *testing.T) {
	t.Run("local", func(t *testing.T) { testSummaryDuringNotes(t, "custom", false) })
	t.Run("parallel relay", func(t *testing.T) { testSummaryDuringNotes(t, "magpie", false) })
	t.Run("serial relay", func(t *testing.T) { testSummaryDuringNotes(t, "magpie", true) })
}

func testSummaryDuringNotes(t *testing.T, provider string, timeout bool) {
	isolatedHome(t)
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		case 2:
			if timeout {
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
		case 3:
			select {
			case <-release:
			default:
				t.Error("retried before the serial model finished its note")
			}
		}
		const raw = `{"topics":[{"title":"Library","points":[{"index":0,"text":"Friday"}]}]}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": raw}}}})
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	v := core.LLMService{ID: "book", Provider: provider, BaseURL: server.URL + "/v1", Model: "test"}
	v.Consent = v.Notice().Scope
	s, err := core.UpdateSettings(func(s *core.Settings) { s.PutService(v) })
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := core.Chat(ctx, core.RouteTo(s.With(v)), "notes", "test", core.ChatOptions{Notes: true})
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("no note request")
	}
	m := newMeeting(s.LiveSummary())
	live.Lock()
	old := live.preview
	live.preview = &previewSession{book: m}
	m.next = time.Now()
	m.commit("The library opens Friday.")
	live.Unlock()
	defer func() { live.Lock(); m.close(); live.preview = old; live.Unlock() }()
	wait := func(waiting bool) {
		t.Helper()
		for {
			d := Library{}.LiveDocument(m.Session)
			if d.Failed {
				t.Fatal("waiting reported as failure")
			}
			if d.Waiting == waiting && (waiting || d.Summarized == 1) {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("summary did not progress: %+v", d)
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	wait(provider == "custom" || timeout)
	if provider == "custom" && calls.Load() != 1 {
		t.Fatal("local summary raced note generation")
	}
	if provider == "magpie" && calls.Load() != 2 {
		t.Fatal("relay did not try concurrent requests")
	}
	if timeout {
		// Keep the model busy past the one-second retry delay.
		time.Sleep(1100 * time.Millisecond)
		wait(true)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// No new speech is needed to resume a queued summary.
	wait(false)
	want := int32(2)
	if timeout {
		want++
	}
	if calls.Load() != want {
		t.Fatalf("got %d requests, want %d", calls.Load(), want)
	}
}

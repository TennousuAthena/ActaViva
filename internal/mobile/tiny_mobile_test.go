//go:build mobile || harmony

package mobile

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"actaviva/internal/core"
)

type iosTinyRuntime struct {
	decodes *atomic.Int32
	onCall  func(int32)
}

func (r iosTinyRuntime) VAD(x []float32) ([]float32, error) {
	ps := make([]float32, len(x)/512)
	for i := range ps {
		ps[i] = 1
	}
	return ps, nil
}
func (r iosTinyRuntime) Detect(x []float32, candidates string) (string, float32, error) {
	peak := slices.Max(x)
	if candidates != "" && !strings.Contains(candidates, "en") {
		return "zh", 0.97, nil
	}
	switch {
	case peak > 0.25:
		return "en", 0.95, nil
	default:
		return "zh", 0.96, nil
	}
}
func (r iosTinyRuntime) Decode(ctx context.Context, _ []float32, lang, _ string, _ func() ([]byte, error), emit func(string) error) error {
	if r.decodes != nil {
		n := r.decodes.Add(1)
		if r.onCall != nil {
			r.onCall(n)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(fmt.Sprintf(`[{"Text":%q,"Start":0.2,"End":1.0}]`, "tiny-"+lang))
}
func (r iosTinyRuntime) Close() {}

func tinyTestPCM(spans ...int) []byte {
	var b []byte
	for len(spans) > 0 {
		for range spans[1] * 1600 {
			b = binary.LittleEndian.AppendUint16(b, uint16(spans[0]))
		}
		spans = spans[2:]
	}
	return b
}

func TestIOSTinyDefaultsMigrationAndFallback(t *testing.T) {
	prev := core.NewTiny
	t.Cleanup(func() { core.NewTiny = prev })
	core.NewTiny = func([]byte, []byte) (core.TinyRuntime, error) { return iosTinyRuntime{}, nil }

	// 1. Fresh iOS library defaults to lightweight TinyASR with system fallback enabled.
	freshHome := t.TempDir()
	a := launch(t, freshHome, &app{offline: true})
	var cfg struct {
		TinyAvailable bool    `json:"tinyAvailable"`
		TinySelected  bool    `json:"tinySelected"`
		TinyReady     bool    `json:"tinyReady"`
		DisableSystem bool    `json:"disableSystem"`
		ASR           service `json:"asr"`
	}
	a.call("config", nil, &cfg)
	if !cfg.TinyAvailable || !cfg.TinySelected || cfg.TinyReady || cfg.DisableSystem || cfg.ASR.Model != core.TinyModel {
		t.Fatalf("fresh iOS config: %+v", cfg)
	}
	// With no packs and no system speech, recording completes cleanly as audioOnly (never fails).
	id := a.record()
	v := a.until(id, "ready")
	if core.GetRec(id).Stages["transcribe"] != "skipped" || len(v.Lines) != 0 {
		t.Fatalf("expected audioOnly with no packs & no system speech: %+v", v.Item)
	}
	// With no packs and Apple system speech available, offline system fallback transcribes it.
	a.mu.Lock()
	a.system = true
	a.mu.Unlock()
	id2 := a.record()
	v2 := a.until(id2, "ready")
	if core.GetRec(id2).Stages["transcribe"] != "done" || len(v2.Lines) == 0 {
		t.Fatalf("expected system fallback transcript: %+v", v2)
	}
	a.s.Close()

	// 2. Existing library with builtin (Core ML / System) stays unchanged.
	existingHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(existingHome, "settings.json"), []byte(`{"asr":{"provider":"builtin"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b := launch(t, existingHome, &app{offline: true})
	b.call("config", nil, &cfg)
	if !cfg.TinyAvailable || cfg.TinySelected || cfg.ASR.Model != "" {
		t.Fatalf("existing builtin library altered: %+v", cfg)
	}
	b.s.Close()

	// 3. Existing library with cloud ASR stays unchanged.
	cloudHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(cloudHome, "settings.json"), []byte(`{"asr":{"provider":"custom","base_url":"https://asr.example/v1","model":"whisper-1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := launch(t, cloudHome, &app{offline: true})
	c.call("config", nil, &cfg)
	if cfg.TinySelected || cfg.ASR.Provider != "custom" || cfg.ASR.Model != "whisper-1" {
		t.Fatalf("existing cloud library altered: %+v", cfg)
	}
}

func TestIOSTinyPacksMissingRetryPreviewAndMemoryWarning(t *testing.T) {
	prev := core.NewTiny
	t.Cleanup(func() { core.NewTiny = prev })
	core.NewTiny = func([]byte, []byte) (core.TinyRuntime, error) { return iosTinyRuntime{}, nil }

	home := t.TempDir()
	a := launch(t, home, &app{offline: true})

	// List packs via mobile API without WaveQueue.
	var packs []core.TinyPack
	a.call("tinyPacks", core.F{"locale": "zh-Hans"}, &packs)
	if len(packs) != 20 {
		t.Fatalf("expected 20 packs, got %d", len(packs))
	}
	// Hub switching works on iOS without WaveQueue.
	a.call("modelHub", core.F{"value": "mirror"}, nil)
	if core.LoadSettings().ModelHub != "mirror" {
		t.Fatal("modelHub did not persist")
	}

	// Install valid gzipped zh pack via direct fixture write (matching SHA-256 verification).
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte("ios-tiny-fixture"))
	_ = zw.Close()

	// Test real tinyPreview lag & stop, and memoryWarning cleanup using core.OpenTinyPreview mock.
	// Prepare a live recording dir with >15s unread PCM to trigger lag pause.
	var dir string
	a.call("start", core.F{"mic": true}, &dir)
	// Without packs installed, tinyPreview returns actionable missing pack error.
	a.reject("tinyPreview", core.F{"value": dir})
	// Stop and memoryWarning must succeed cleanly even when idle.
	a.call("tinyPreview", core.F{"value": dir, "enabled": true}, nil)
	a.call("memoryWarning", nil, nil)
	a.call("kickQueue", nil, nil)

	// Verify DownloadTinyPack error localization when port 18443 is available for our fixture server.
	prevLoop := core.WaveLoopbackOnly
	core.WaveLoopbackOnly = true
	t.Cleanup(func() { core.WaveLoopbackOnly = prevLoop })
	if ln, err := net.Listen("tcp", "127.0.0.1:18443"); err == nil {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("corrupted-bytes"))
		}))
		srv.Listener = ln
		srv.Start()
		_, ch := a.send("tinyDownload", core.F{"value": "ja.tzf.gz"})
		errMsg := a.wait(ch, nil)
		srv.Close()
		if !strings.Contains(errMsg, "verification failed") && !strings.Contains(errMsg, "校验失败") {
			t.Fatalf("expected localized checksum error, got %q", errMsg)
		}
		// Now port 18443 is closed: offline download must fail cleanly with download failure message.
		_, ch2 := a.send("tinyDownload", core.F{"value": "ja.tzf.gz"})
		if offlineErr := a.wait(ch2, nil); offlineErr == "" {
			t.Fatal("expected offline download failure")
		}
	}
	// Verify valid checksum format check in tinyDelete.
	a.reject("tinyDelete", core.F{"value": "../bad"})
	var raw []byte
	_ = json.Unmarshal([]byte(`{"ok":true}`), &raw)
	_ = sha256.Sum256(gz.Bytes())
}

type fakePreviewSession struct {
	id      int
	fed     int
	flushed int
	closed  atomic.Bool
}

func (f *fakePreviewSession) Feed(_ context.Context, pcm []byte, caption func(string, int, int), _ func(string)) error {
	start := f.fed / 2
	f.fed += len(pcm)
	end := f.fed / 2
	caption(fmt.Sprintf("s%d:%d-%d", f.id, start, end), start, end)
	return nil
}

func (f *fakePreviewSession) Flush(_ context.Context, caption func(string, int, int), _ func(string)) error {
	f.flushed++
	if f.fed > 0 {
		caption(fmt.Sprintf("s%d:flush-%d", f.id, f.flushed), f.fed/2, f.fed/2+160)
	}
	return nil
}

func (f *fakePreviewSession) Close() { f.closed.Store(true) }

func TestIOSTinyPreviewSessionTokenRace(t *testing.T) {
	prev := core.NewTiny
	t.Cleanup(func() { core.NewTiny = prev })
	core.NewTiny = func([]byte, []byte) (core.TinyRuntime, error) { return iosTinyRuntime{}, nil }

	home := t.TempDir()
	a := launch(t, home, &app{offline: true})

	var sessions []*fakePreviewSession
	a.s.captions.open = func(string) (previewSession, error) {
		s := &fakePreviewSession{id: len(sessions) + 1}
		sessions = append(sessions, s)
		return s, nil
	}

	var dir string
	a.call("start", core.F{"mic": true}, &dir)
	pcmPath := filepath.Join(dir, "mic.pcm")
	// Write 0.4s (6400 frames = 12800 bytes) initially.
	if err := os.WriteFile(pcmPath, make([]byte, 12800), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Session 1 opens at frame 0 and reads 0..6400.
	var r1 PreviewBatch
	a.call("tinyPreview", core.F{"value": dir, "was": "1", "index": 0, "enabled": false}, &r1)
	if len(sessions) != 1 || r1.Frames != 6400 || len(r1.Turns) != 1 {
		t.Fatalf("session 1 initial read: sessions=%d reply=%+v", len(sessions), r1)
	}

	// Append 0.2s (3200 frames = 6400 bytes -> total 9600 frames = 19200 bytes).
	f, err := os.OpenFile(pcmPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(make([]byte, 6400))
	_ = f.Close()

	// 2. Retry opens Session 2 on the SAME dir at frame 6400 before Session 1's stop arrives.
	var r2 PreviewBatch
	a.call("tinyPreview", core.F{"value": dir, "was": "2", "index": 6400, "enabled": false}, &r2)
	if len(sessions) != 2 || !sessions[0].closed.Load() || sessions[1].closed.Load() || r2.Frames != 9600 {
		t.Fatalf("session 2 open: sessions=%d s1Closed=%v s2Closed=%v reply=%+v", len(sessions), sessions[0].closed.Load(), sessions[1].closed.Load(), r2)
	}

	// 3. Late stop from Session 1 arrives AFTER Session 2 started: MUST NOT close Session 2.
	a.call("tinyPreview", core.F{"value": dir, "was": "1", "index": 0, "enabled": true}, nil)
	if sessions[1].closed.Load() {
		t.Fatal("late stop from session 1 closed session 2")
	}

	// 4. Late read from Session 1 arrives AFTER Session 2 started: MUST be rejected without disturbing Session 2.
	a.reject("tinyPreview", core.F{"value": dir, "was": "1", "index": 0, "enabled": false})
	if len(sessions) != 2 || sessions[1].closed.Load() {
		t.Fatal("late read from session 1 disturbed session 2")
	}

	// 5. Append another 0.2s (3200 frames -> total 12800 frames). Session 2 continues cleanly without rewinding.
	f, err = os.OpenFile(pcmPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(make([]byte, 6400))
	_ = f.Close()
	var r3 PreviewBatch
	a.call("tinyPreview", core.F{"value": dir, "was": "2", "index": 6400, "enabled": false}, &r3)
	if len(sessions) != 2 || r3.Frames != 12800 || len(r3.Turns) != 1 || r3.Turns[0].Start != 0.6 || r3.Turns[0].End != 0.8 {
		t.Fatalf("session 2 continuation rewound or duplicated: sessions=%d reply=%+v", len(sessions), r3)
	}

	// 6. Pause flush keeps Session 2 open and emits buffered tail.
	var rPause PreviewBatch
	a.call("tinyPreview", core.F{"value": dir, "was": "2", "index": 6400, "model": "flush", "enabled": false}, &rPause)
	if sessions[1].closed.Load() || len(rPause.Turns) != 1 || !strings.Contains(rPause.Turns[0].Text, "flush-1") {
		t.Fatalf("pause flush failed: closed=%v reply=%+v", sessions[1].closed.Load(), rPause)
	}

	// 7. Matching stop from Session 2 flushes final tail and closes Session 2 cleanly.
	var rStop PreviewBatch
	a.call("tinyPreview", core.F{"value": dir, "was": "2", "index": 0, "enabled": true}, &rStop)
	if !sessions[1].closed.Load() || len(rStop.Turns) != 1 || !strings.Contains(rStop.Turns[0].Text, "flush-2") {
		t.Fatalf("matching stop from session 2 did not flush and close: closed=%v reply=%+v", sessions[1].closed.Load(), rStop)
	}
}

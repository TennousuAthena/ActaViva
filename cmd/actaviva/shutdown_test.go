package main

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

func TestShutdownAppStopsBackgroundDBLoopsBeforeClose(t *testing.T) {
	tmpHome := t.TempDir()
	tmpVP := t.TempDir()
	origHome := core.Home
	origVP := core.VoiceprintDir
	origDB := core.DB
	blockUI := make(chan struct{})
	badgeMu.Lock()
	origBadge := setBadgeCount
	// Simulate mygo.App.SetBadgeCount blocking on the main UI thread during OnQuit.
	setBadgeCount = func(int) { <-blockUI }
	badgeMu.Unlock()
	t.Cleanup(func() {
		close(blockUI)
		_ = shutdownAppWithTimeout(2 * time.Second)
		core.Close()
		badgeMu.Lock()
		setBadgeCount = origBadge
		badgeMu.Unlock()
		core.Home = origHome
		core.VoiceprintDir = origVP
		core.DB = origDB
	})

	core.Home = tmpHome
	core.VoiceprintDir = tmpVP
	core.DB = nil

	for cycle := range 5 {
		if err := core.Open(); err != nil {
			t.Fatalf("cycle %d: core.Open: %v", cycle, err)
		}
		serveMedia()
		startDesktopLoopsWithIntervals(true, time.Millisecond, time.Millisecond)

		// Actively feed touched events, coalesced change IDs, and media requests
		// so watchTouched, flushChanges, and the media server hit core.DB concurrently.
		for i := range 10 {
			core.Touch("rec-test")
			noteChange("rec-test", i%2 == 0)
			if base := currentMediaBase(); base != "" {
				resp, err := http.Get(base + "samples/nonexistent.wav")
				if err == nil {
					_ = resp.Body.Close()
				}
			}
			time.Sleep(time.Millisecond)
		}

		// Must cancel and wait for all DB-touching goroutines before core.Close sets DB=nil.
		if !shutdownAppWithTimeout(2 * time.Second) {
			t.Fatalf("cycle %d: expected clean shutdown closing DB", cycle)
		}
		if core.DB != nil {
			t.Fatalf("cycle %d: expected core.DB to be nil after shutdownApp", cycle)
		}
		// Give any leaked goroutine a window to panic or trip -race if it survived shutdown.
		time.Sleep(15 * time.Millisecond)
	}
}

type testRecoverMedia struct {
	finishing chan struct{}
	proceed   chan struct{}
}

func (m *testRecoverMedia) Probe(ctx context.Context, path string) (core.MediaInfo, error) {
	return core.MediaInfo{Tracks: 1, Audio: true, Seconds: 2.0, Created: time.Now()}, nil
}

func (m *testRecoverMedia) WAV(ctx context.Context, src, dst string, rate int, from, seconds float64) error {
	return writeStubWAV(dst, rate, rate/2)
}

func (m *testRecoverMedia) M4A(ctx context.Context, srcs []string, dst string, kbps int) error {
	close(m.finishing)
	<-m.proceed
	return writeStubWAV(dst, 16000, 8000)
}

func writeStubWAV(path string, rate, samples int) error {
	dataSize := samples * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(rate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i := range samples {
		v := int16(4000)
		if i%2 == 1 {
			v = -4000
		}
		binary.LittleEndian.PutUint16(buf[44+i*2:46+i*2], uint16(v))
	}
	return os.WriteFile(path, buf, 0o644)
}

func TestShutdownWhileRecoverLiveFinishesWithBlockedMainThread(t *testing.T) {
	tmpHome := t.TempDir()
	tmpVP := t.TempDir()
	origHome, origVP, origDB, origMedia := core.Home, core.VoiceprintDir, core.DB, core.Media
	blockMain := make(chan struct{})
	badgeMu.Lock()
	origBadge := setBadgeCount
	setBadgeCount = func(int) { <-blockMain }
	badgeMu.Unlock()
	notifyMu.Lock()
	origNotify := notificationsSupported
	// Simulate mygo.NotificationsSupported() -> onMainValue blocking forever
	// when the main UI event loop has stopped inside OnQuit.
	notificationsSupported = func() bool {
		<-blockMain
		return true
	}
	notifyMu.Unlock()
	t.Cleanup(func() {
		close(blockMain)
		_ = shutdownAppWithTimeout(2 * time.Second)
		core.Close()
		badgeMu.Lock()
		setBadgeCount = origBadge
		badgeMu.Unlock()
		notifyMu.Lock()
		notificationsSupported = origNotify
		notifyMu.Unlock()
		core.Home, core.VoiceprintDir, core.DB, core.Media = origHome, origVP, origDB, origMedia
	})

	core.Home = tmpHome
	core.VoiceprintDir = tmpVP
	core.DB = nil
	if err := core.Open(); err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	media := &testRecoverMedia{finishing: make(chan struct{}), proceed: make(chan struct{})}
	core.Media = media

	dir, err := core.NewLive(core.LiveMeta{Microphone: true, Title: "Just Recovered"})
	if err != nil {
		t.Fatalf("NewLive: %v", err)
	}
	payload := make([]byte, 2048)
	for i := range payload {
		payload[i] = byte(i%251 + 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.aac"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	startDesktopLoopsWithIntervals(true, time.Millisecond, time.Millisecond)

	// Wait until recoverLive is right inside FinishLive, let FinishLive complete,
	// and immediately invoke shutdownApp while the simulated main thread is blocked.
	select {
	case <-media.finishing:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for recoverLive to reach FinishLive")
	}
	close(media.proceed)

	// Also exercise notifyReady with a blocked main thread.
	notifyReady(&core.Recording{ID: "rec-ready", Title: "Done", Status: "ready", NotesStatus: "ready"})

	start := time.Now()
	closed := shutdownAppWithTimeout(2 * time.Second)
	elapsed := time.Since(start)
	if !closed {
		t.Fatalf("expected clean shutdown without hitting timeout (elapsed=%s)", elapsed)
	}
	if elapsed > time.Second {
		t.Fatalf("shutdown took too long (%s); possible main-thread wait", elapsed)
	}
	if core.DB != nil {
		t.Fatal("expected core.DB to be nil after clean shutdown")
	}
}

func TestShutdownTimeoutLeavesDBOpenWhileHandlerStillRuns(t *testing.T) {
	tmpHome := t.TempDir()
	tmpVP := t.TempDir()
	origHome, origVP, origDB := core.Home, core.VoiceprintDir, core.DB
	t.Cleanup(func() {
		core.Close()
		core.Home, core.VoiceprintDir, core.DB = origHome, origVP, origDB
	})

	core.Home = tmpHome
	core.VoiceprintDir = tmpVP
	core.DB = nil
	if err := core.Open(); err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	handlerEntered := make(chan struct{})
	releaseHandler := make(chan struct{})
	handlerDone := make(chan struct{})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(handlerEntered)
		<-releaseHandler
		// Still queries core.DB after shutdownAppWithTimeout gave up waiting.
		_ = core.SamplePath("nonexistent")
		w.WriteHeader(http.StatusOK)
		close(handlerDone)
	})}
	mediaMu.Lock()
	mediaServer = srv
	mediaBase = "http://" + ln.Addr().String() + "/"
	mediaMu.Unlock()
	go func() { _ = srv.Serve(ln) }()

	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	select {
	case <-handlerEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for slow HTTP handler to start")
	}

	start := time.Now()
	closed := shutdownAppWithTimeout(120 * time.Millisecond)
	elapsed := time.Since(start)
	if closed {
		t.Fatal("expected shutdownAppWithTimeout to report timeout when HTTP handler is stuck")
	}
	if elapsed > time.Second {
		t.Fatalf("shutdownAppWithTimeout exceeded bounded timeout (%s)", elapsed)
	}
	if core.DB == nil {
		t.Fatal("core.DB must stay non-nil on shutdown timeout so still-running handlers do not panic")
	}

	// Let the stuck handler finish its DB query after shutdown returned; must not panic.
	close(releaseHandler)
	select {
	case <-handlerDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for released handler to finish")
	}
}

func TestSessionEndingQuitSignalsExit(t *testing.T) {
	tmpHome := t.TempDir()
	tmpVP := t.TempDir()
	origPost := postSessionEndQuit
	origHome, origVP, origDB := core.Home, core.VoiceprintDir, core.DB
	t.Cleanup(func() {
		postSessionEndQuit = origPost
		sessionEnding.Store(false)
		core.Close()
		core.Home, core.VoiceprintDir, core.DB = origHome, origVP, origDB
	})

	core.Home = tmpHome
	core.VoiceprintDir = tmpVP
	core.DB = nil
	if err := core.Open(); err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	called := 0
	postSessionEndQuit = func() { called++ }
	sessionEnding.Store(false)

	// Simulate WM_ENDSESSION (e.g. MSI Restart Manager) when idle (not recording).
	holdQuit(&mygo.QuitEvent{SessionEnding: true})
	if !sessionEnding.Load() {
		t.Fatal("expected sessionEnding to be set on SessionEnding quit event")
	}
	shutdownApp()
	if called != 1 {
		t.Fatalf("expected postSessionEndQuit called once on session ending, got %d", called)
	}
}

func TestNormalQuitDoesNotSignalSessionEndExit(t *testing.T) {
	tmpHome := t.TempDir()
	tmpVP := t.TempDir()
	origPost := postSessionEndQuit
	origHome, origVP, origDB := core.Home, core.VoiceprintDir, core.DB
	t.Cleanup(func() {
		postSessionEndQuit = origPost
		sessionEnding.Store(false)
		core.Close()
		core.Home, core.VoiceprintDir, core.DB = origHome, origVP, origDB
	})

	core.Home = tmpHome
	core.VoiceprintDir = tmpVP
	core.DB = nil
	if err := core.Open(); err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	called := 0
	postSessionEndQuit = func() { called++ }
	sessionEnding.Store(false)

	holdQuit(&mygo.QuitEvent{SessionEnding: false})
	if sessionEnding.Load() {
		t.Fatal("normal quit must not set sessionEnding")
	}
	shutdownApp()
	if called != 0 {
		t.Fatalf("expected postSessionEndQuit not called on normal quit, got %d", called)
	}
}

func TestShutdownBoundsBlockedUpdatesStop(t *testing.T) {
	tmpHome := t.TempDir()
	tmpVP := t.TempDir()
	origHome, origVP, origDB := core.Home, core.VoiceprintDir, core.DB
	t.Cleanup(func() {
		core.Close()
		core.Home, core.VoiceprintDir, core.DB = origHome, origVP, origDB
	})

	core.Home = tmpHome
	core.VoiceprintDir = tmpVP
	core.DB = nil
	if err := core.Open(); err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	// Hold updates.mu so updates.stop() cannot acquire it before the deadline.
	updates.mu.Lock()
	locked := true
	defer func() {
		if locked {
			updates.mu.Unlock()
		}
	}()

	start := time.Now()
	closed := shutdownAppWithTimeout(120 * time.Millisecond)
	elapsed := time.Since(start)
	if closed {
		t.Fatal("expected shutdownAppWithTimeout to report timeout while updates.mu is held")
	}
	if elapsed > time.Second {
		t.Fatalf("shutdownAppWithTimeout exceeded bounded timeout (%s)", elapsed)
	}
	if core.DB == nil {
		t.Fatal("core.DB must remain open when updates.stop timed out")
	}

	updates.mu.Unlock()
	locked = false
	// Allow the timed-out updates.stop goroutine to complete and reset stopped flag.
	time.Sleep(20 * time.Millisecond)
	updates.mu.Lock()
	updates.stopped = false
	updates.mu.Unlock()
}

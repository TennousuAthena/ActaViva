package main

import (
	"net/http"
	"testing"
	"time"

	"actaviva/internal/core"
)

func TestShutdownAppStopsBackgroundDBLoopsBeforeClose(t *testing.T) {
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
		shutdownApp()
		badgeMu.Lock()
		setBadgeCount = origBadge
		badgeMu.Unlock()
		core.Home = origHome
		core.VoiceprintDir = origVP
		core.DB = origDB
	})

	core.Home = t.TempDir()
	core.VoiceprintDir = t.TempDir()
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
		shutdownApp()
		if core.DB != nil {
			t.Fatalf("cycle %d: expected core.DB to be nil after shutdownApp", cycle)
		}
		// Give any leaked goroutine a window to panic or trip -race if it survived shutdown.
		time.Sleep(15 * time.Millisecond)
	}
}

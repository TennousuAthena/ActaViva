package core

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type cancelTestMedia struct {
	mu           sync.Mutex
	failM4AOnCtx bool
	m4aStarted   chan struct{}
	m4aCalls     int
}

func (m *cancelTestMedia) Probe(ctx context.Context, path string) (MediaInfo, error) {
	if err := ctx.Err(); err != nil {
		return MediaInfo{}, err
	}
	return MediaInfo{Tracks: 1, Audio: true, Seconds: 3.0, Created: time.Now()}, nil
}

func (m *cancelTestMedia) WAV(ctx context.Context, src, dst string, rate int, from, seconds float64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return writeNonSilentWAV(dst, rate, rate/2)
}

func (m *cancelTestMedia) M4A(ctx context.Context, srcs []string, dst string, kbps int) error {
	m.mu.Lock()
	m.m4aCalls++
	wait := m.failM4AOnCtx
	started := m.m4aStarted
	m.mu.Unlock()
	if wait {
		if started != nil {
			select {
			case <-started:
			default:
				close(started)
			}
		}
		<-ctx.Done()
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return writeNonSilentWAV(dst, 16000, 8000)
}

func writeNonSilentWAV(path string, rate, samples int) error {
	dataSize := samples * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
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

func TestFinishLiveCancelPreservesTracksAndRecoversOnce(t *testing.T) {
	tmpHome := t.TempDir()
	tmpVP := t.TempDir()
	origHome, origVP, origDB, origMedia, origFind := Home, VoiceprintDir, DB, Media, findTool
	t.Cleanup(func() {
		Close()
		Home, VoiceprintDir, DB, Media, findTool = origHome, origVP, origDB, origMedia, origFind
	})

	Home = tmpHome
	VoiceprintDir = tmpVP
	DB = nil
	findTool = func(string) string { return "" } // force Media engine path without external ffmpeg
	if err := Open(); err != nil {
		t.Fatalf("Open: %v", err)
	}

	media := &cancelTestMedia{failM4AOnCtx: true, m4aStarted: make(chan struct{})}
	Media = media

	dir, err := NewLive(LiveMeta{Microphone: true, System: true, Title: "Recovered Meeting"})
	if err != nil {
		t.Fatalf("NewLive: %v", err)
	}
	micTrack := filepath.Join(dir, "mic.aac")
	sysTrack := filepath.Join(dir, "system.aac")
	payload := make([]byte, 2048)
	for i := range payload {
		payload[i] = byte(i%251 + 1)
	}
	if err := os.WriteFile(micTrack, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sysTrack, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Cancel mid-mixTracks: FinishLive must return error while preserving dir and both tracks.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := FinishLive(ctx, dir, nil)
		done <- err
	}()
	select {
	case <-media.m4aStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for mixTracks to start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled from FinishLive, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for cancelled FinishLive to return")
	}

	for _, keep := range []string{dir, filepath.Join(dir, "live.json"), micTrack, sysTrack} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("expected %s to remain after cancelled recovery: %v", keep, err)
		}
	}
	if got := PendingLive(""); len(got) != 1 || got[0] != dir {
		t.Fatalf("expected pending live dir %s after cancel, got %v", dir, got)
	}
	if recs := AllRecs(""); len(recs) != 0 {
		t.Fatalf("expected 0 recordings after cancelled recovery, got %d", len(recs))
	}

	// 2. Already-cancelled ctx entering hasSound + mixTracks: hasSound errors default
	// to treating tracks as having sound (never deleting as ErrSilent), and mixTracks fails safely.
	media.mu.Lock()
	media.failM4AOnCtx = false
	media.mu.Unlock()
	cancelledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := FinishLive(cancelledCtx, dir, nil); err == nil || errors.Is(err, ErrSilent) {
		t.Fatalf("expected non-silent cancellation error, got %v", err)
	}
	for _, keep := range []string{dir, filepath.Join(dir, "live.json"), micTrack, sysTrack} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("expected %s to remain after pre-cancelled recovery: %v", keep, err)
		}
	}
	if recs := AllRecs(""); len(recs) != 0 {
		t.Fatalf("expected 0 recordings after pre-cancelled recovery, got %d", len(recs))
	}

	// 3. Next launch recovers cleanly with exactly one recording and removes the live folder.
	id, err := FinishLive(context.Background(), dir, nil)
	if err != nil {
		t.Fatalf("next-launch FinishLive failed: %v", err)
	}
	if id == "" {
		t.Fatal("expected non-empty recovered recording ID")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected live dir %s to be removed after recovery, err=%v", dir, err)
	}
	if got := PendingLive(""); len(got) != 0 {
		t.Fatalf("expected 0 pending live dirs after recovery, got %v", got)
	}
	recs := AllRecs("")
	if len(recs) != 1 || recs[0].ID != id {
		t.Fatalf("expected exactly 1 recording (%s), got %d", id, len(recs))
	}
}

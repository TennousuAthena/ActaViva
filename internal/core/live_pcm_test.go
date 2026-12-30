package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFinishPCM(t *testing.T) {
	library(t)
	dir, err := NewLive(LiveMeta{PCM16: true, Microphone: true, System: true})
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, samples []int16) {
		buf := make([]byte, len(samples)*2)
		for i, v := range samples {
			binary.LittleEndian.PutUint16(buf[i*2:], uint16(v))
		}
		if err := os.WriteFile(filepath.Join(dir, name+".pcm"), buf, 0600); err != nil {
			t.Fatal(err)
		}
	}
	mic := make([]int16, 16123)
	mic[0] = 30000
	mic[1] = -31000
	mic[16122] = 125
	write("mic", mic)
	write("system", []int16{3000, -3000, 1800})
	if err := NameLive(dir, "Library / planning"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := FinishLive(ctx, dir, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	meta, err := os.ReadFile(filepath.Join(dir, "live.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m LiveMeta
	if json.Unmarshal(meta, &m) != nil || m.Recording == "" {
		t.Fatal("missing recovery id")
	}
	id, err := FinishLive(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := GetRec(id)
	if len(PendingLive("")) != 0 || rec == nil || rec.ID != m.Recording || rec.Title != "Library / planning" || !rec.TitleLocked || rec.Duration != float64(len(mic))/16000 {
		t.Fatal("unexpected recovery")
	}
	w, err := openWAV(rec.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	defer w.f.Close()
	frames, err := w.read(0, w.frames)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range map[int]int16{0: 32767, 1: -32768, 2: 1800, 16122: 125} {
		if got := int16(binary.LittleEndian.Uint16(frames[2*i:])); got != want {
			t.Fatalf("frame %d: %d, want %d", i, got, want)
		}
	}
	// Simulate a crash after commit but before removal of the live directory.
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "live.json"), meta, 0600); err != nil {
		t.Fatal(err)
	}
	if again, err := FinishLive(t.Context(), dir, nil); again != id || err != nil || len(AllRecs("")) != 1 {
		t.Fatal("recovered twice")
	}
}

func TestPCMInterruptionsSurviveRecovery(t *testing.T) {
	library(t)
	dir, err := NewLive(LiveMeta{PCM16: true, Microphone: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"mic.pcm":        {1, 0, 2, 0, 3, 0, 4, 0},
		interruptionFile: []byte(`[{"frame":1,"interrupted":100,"resumed":123},{"frame":4,"interrupted":130}]`),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := FinishLive(ctx, dir, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(PendingLive("")) != 1 {
		t.Fatal("lost pending recording")
	}
	id, err := FinishLive(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	gaps := RecordingInterruptions(id)
	if len(gaps) != 2 || gaps[0].Frame != 1 || gaps[0].Resumed == nil || *gaps[0].Resumed != 123 || gaps[1].Interrupted != 130 || gaps[1].Resumed != nil || GetRec(id).Duration != 4.0/16000 {
		t.Fatalf("bad gaps or duration: %+v", gaps)
	}
}

func TestSilentPCM(t *testing.T) {
	library(t)
	dir, err := NewLive(LiveMeta{PCM16: true, Microphone: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "mic.pcm"), make([]byte, 32000), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = FinishLive(t.Context(), dir, nil); !errors.Is(err, ErrSilent) || len(AllRecs("")) != 0 || len(PendingLive("")) != 0 {
		t.Fatal("silence saved as a recording")
	}
}

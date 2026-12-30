package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type archiveCodec struct {
	MediaEngine
	fail bool
}

func (c archiveCodec) M4A(ctx context.Context, src []string, dst string, _ int) error {
	if err := os.WriteFile(dst, []byte("codec output"), 0600); err != nil {
		return err
	}
	if c.fail {
		return errors.New("verification failed")
	}
	return nil
}
func TestWaveArchiveCommit(t *testing.T) {
	library(t)
	old, enabled := WaveCodec, WaveQueue
	t.Cleanup(func() { WaveCodec, WaveQueue = old, enabled })
	WaveQueue = true
	WaveCodec = archiveCodec{fail: true}
	id, err := InsertRec(F{"title": "test", "audio_file": "audio.wav", "stages": map[string]string{"transcribe": "done"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := RecDir(id)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "audio.wav")
	if err = os.WriteFile(src, wavBytes(gapPCM(6000, 30), 16000, 0, 0), 0600); err != nil {
		t.Fatal(err)
	}
	r := GetRec(id)
	if err = saveASRGaps(id, []ASRGap{{"en", 0, 1}}); err != nil || archivePending(r) {
		t.Fatal("partial transcript must retain the original")
	}
	if err = saveASRGaps(id, nil); err != nil || !archivePending(r) {
		t.Fatal("missing archive")
	}
	if archiveWave(t.Context(), r) == nil || !usableWAV(src) || GetRec(id).AudioFile != "audio.wav" || isFile(filepath.Join(dir, "archive.tmp.m4a")) {
		t.Fatal("failed conversion lost audio")
	}
	WaveCodec = archiveCodec{}
	if err = archiveWave(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	r = GetRec(id)
	if isFile(src) || r.AudioFile != "audio.m4a" || r.AudioHash == "" {
		t.Fatal("not committed")
	}
	if err = os.WriteFile(filepath.Join(dir, "audio.m4a"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ArchivedWave(t.Context(), r, 0); err == nil {
		t.Fatal("unexpected decode after hash mismatch")
	}
}

func TestWaveTinyResumesOffline(t *testing.T) {
	gapFixture(t)
	old := WaveQueue
	t.Cleanup(func() { ManageWaveJobs(false); WaveQueue = old; WaveNetwork(true) })
	WaveQueue = true
	ManageWaveJobs(true)
	WaveNetwork(false)
	id, err := InsertRec(F{"title": "offline"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(RecDir(id), 0700); err != nil {
		t.Fatal(err)
	}
	wav := writeWAV(t, gapPCM(6000, 30, 0, 1180, 6000, 30))
	run := &waveRun{id: id, stage: "transcribe", kind: "local"}
	ctx := context.WithValue(t.Context(), postMarker{}, run)
	waveGrants.Store(id, "local")
	_, err = tinyTranscribe(ctx, wav, "auto", func(float64) { waveGrants.Delete(id) })
	if !errors.Is(err, errJobPaused) || !isFile(tinyPositionPath(id)) {
		t.Fatalf("missing checkpoint: %v", err)
	}
	waveGrants.Store(id, "local")
	got, err := tinyTranscribe(ctx, wav, "auto", nil)
	if err != nil || len(got.Segments) != 2 || got.Segments[1].Start < 120 {
		t.Fatalf("resume: %+v %v", got, err)
	}
}

func TestWaveArchiveSkipsSilentSample(t *testing.T) {
	library(t)
	old, enabled := WaveCodec, WaveQueue
	t.Cleanup(func() { WaveCodec, WaveQueue = old, enabled })
	WaveQueue = true
	WaveCodec = archiveCodec{}
	id, err := AddSample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rec := GetRec(id)
	if !rec.IsSilentSample() || rec.AudioFile != "audio.wav" {
		t.Fatalf("unexpected silent sample record: %+v", rec)
	}
	if archivePending(rec) {
		t.Fatal("silent sample must never be archived")
	}
	for _, item := range WavePlan() {
		if item["id"] == id && item["work"] == "archive" {
			t.Fatalf("WavePlan scheduled archive for silent sample: %+v", item)
		}
	}
}

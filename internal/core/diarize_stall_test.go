package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type stubDiarizeSpeech struct {
	diarize func(ctx context.Context, wav string, speakers int, progress func(float64)) ([]byte, error)
}

func (s stubDiarizeSpeech) Diarize(ctx context.Context, wav string, speakers int, progress func(float64)) ([]byte, error) {
	return s.diarize(ctx, wav, speakers, progress)
}

func (s stubDiarizeSpeech) Embed(context.Context, string, string) ([]float64, error) {
	return nil, errors.New("unused")
}

func (s stubDiarizeSpeech) Transcribe(context.Context, string, string, string, string, func(float64)) (SpeechTranscript, error) {
	return SpeechTranscript{}, errors.New("unused")
}

func seedDiarizeTestRec(t *testing.T) *Recording {
	t.Helper()
	library(t)
	id, err := InsertRec(F{
		"title":    "测试录音",
		"duration": 1.0,
		"status":   "processing",
		"stage":    "diarize",
		"stages":   F{"prepare": "done", "transcribe": "done"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workDir(id), 0o755); err != nil {
		t.Fatal(err)
	}
	wav := filepath.Join(workDir(id), "audio16k.wav")
	if err := os.WriteFile(wav, wavBytes(make([]byte, 32000), 16000, 0, 0), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := Transcript{
		Model: "tiny",
		Segments: []Segment{
			{Start: 0.0, End: 1.0, Text: "会议正常开始，原文应当照常显示。"},
		},
	}
	if err := WriteTranscript(filepath.Join(RecDir(id), "asr"), "audio16k", tr); err != nil {
		t.Fatal(err)
	}
	rec := GetRec(id)
	if rec == nil {
		t.Fatal("missing seeded recording")
	}
	return rec
}

func TestStageDiarizeStallFallsBackToTranscript(t *testing.T) {
	rec := seedDiarizeTestRec(t)
	prevSpeech, prevTimeout := Speech, diarizeStallTimeout
	t.Cleanup(func() {
		Speech = prevSpeech
		diarizeStallTimeout = prevTimeout
	})
	diarizeStallTimeout = 80 * time.Millisecond

	cancelledByGuard := make(chan bool, 1)
	Speech = stubDiarizeSpeech{
		diarize: func(ctx context.Context, _ string, _ int, _ func(float64)) ([]byte, error) {
			<-ctx.Done()
			cancelledByGuard <- true
			return nil, ctx.Err()
		},
	}

	start := time.Now()
	status, err := stageDiarize(context.Background(), rec, nil)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("stageDiarize returned error on stall: %v", err)
	}
	if status != "skipped" {
		t.Fatalf("stageDiarize status = %q, want skipped", status)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("stageDiarize took too long to skip stalled download: %v", elapsed)
	}
	select {
	case <-cancelledByGuard:
	case <-time.After(time.Second):
		t.Fatal("stalled Diarize context was not canceled")
	}
	rec.Stages["diarize"] = status
	if err := UpdateRec(rec.ID, F{"stages": rec.Stages}); err != nil {
		t.Fatal(err)
	}
	mergeStatus, err := stageMerge(context.Background(), GetRec(rec.ID), nil)
	if err != nil || mergeStatus != "done" {
		t.Fatalf("stageMerge = (%q, %v), want (done, nil)", mergeStatus, err)
	}
	lines := GetLines(rec.ID)
	if len(lines) != 1 || lines[0].Text != "会议正常开始，原文应当照常显示。" {
		t.Fatalf("unexpected transcript lines after skipped diarization: %+v", lines)
	}
}

func TestStageDiarizeHeartbeatPreventsFalseStall(t *testing.T) {
	rec := seedDiarizeTestRec(t)
	prevSpeech, prevTimeout := Speech, diarizeStallTimeout
	t.Cleanup(func() {
		Speech = prevSpeech
		diarizeStallTimeout = prevTimeout
	})
	diarizeStallTimeout = 90 * time.Millisecond

	var seenUI []float64
	Speech = stubDiarizeSpeech{
		diarize: func(ctx context.Context, _ string, _ int, progress func(float64)) ([]byte, error) {
			// Simulate model download/load heartbeats (-1) longer than diarizeStallTimeout.
			for i := 0; i < 4; i++ {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(45 * time.Millisecond):
					progress(-1)
				}
			}
			progress(0.5)
			progress(1.0)
			return []byte(`{"segments":[{"start":0,"end":1,"duration":1,"speaker":0}],"num_speakers":1}`), nil
		},
	}

	status, err := stageDiarize(context.Background(), rec, func(v float64) {
		seenUI = append(seenUI, v)
	})
	if err != nil || status != "done" {
		t.Fatalf("stageDiarize with heartbeats = (%q, %v), want (done, nil)", status, err)
	}
	for _, v := range seenUI {
		if v < 0 {
			t.Fatalf("negative heartbeat leaked to UI progress callback: %v", seenUI)
		}
	}
	if len(seenUI) != 2 || seenUI[0] != 0.5 || seenUI[1] != 1.0 {
		t.Fatalf("unexpected UI progress values: %v", seenUI)
	}
}

func TestStageDiarizeParentCancelIsNotSkipped(t *testing.T) {
	rec := seedDiarizeTestRec(t)
	prevSpeech, prevTimeout := Speech, diarizeStallTimeout
	t.Cleanup(func() {
		Speech = prevSpeech
		diarizeStallTimeout = prevTimeout
	})
	diarizeStallTimeout = 5 * time.Second

	Speech = stubDiarizeSpeech{
		diarize: func(ctx context.Context, _ string, _ int, _ func(float64)) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel()
	}()
	status, err := stageDiarize(ctx, rec, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("stageDiarize on parent cancel = (%q, %v), want context.Canceled", status, err)
	}
}

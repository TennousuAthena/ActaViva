package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

type stubStagedDiarizeSpeech struct {
	diarizeStaged func(ctx context.Context, wav string, speakers int, progress func(DiarizeStage, float64)) ([]byte, error)
}

func (s stubStagedDiarizeSpeech) Diarize(context.Context, string, int, func(float64)) ([]byte, error) {
	return nil, errors.New("expected DiarizeStaged")
}

func (s stubStagedDiarizeSpeech) DiarizeStaged(ctx context.Context, wav string, speakers int, progress func(DiarizeStage, float64)) ([]byte, error) {
	return s.diarizeStaged(ctx, wav, speakers, progress)
}

func (s stubStagedDiarizeSpeech) Embed(context.Context, string, string) ([]float64, error) {
	return nil, errors.New("unused")
}

func (s stubStagedDiarizeSpeech) Transcribe(context.Context, string, string, string, string, func(float64)) (SpeechTranscript, error) {
	return SpeechTranscript{}, errors.New("unused")
}

const sampleDiarizationJSON = `{"segments":[{"start":0,"end":1,"duration":1,"speaker":0}],"num_speakers":1}`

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

func TestStageDiarizeLoadingTenMinutesDoesNotSkip(t *testing.T) {
	rec := seedDiarizeTestRec(t)
	prevSpeech := Speech
	t.Cleanup(func() { Speech = prevSpeech })

	var uiValues []float64
	Speech = stubStagedDiarizeSpeech{
		diarizeStaged: func(ctx context.Context, _ string, _ int, progress func(DiarizeStage, float64)) ([]byte, error) {
			// Model is already local or finished fetching: Loading takes 10 minutes with zero progress.
			progress(DiarizeLoading, 0)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(10 * time.Minute):
			}
			progress(DiarizeRunning, 1.0)
			return []byte(sampleDiarizationJSON), nil
		},
	}

	synctest.Test(t, func(t *testing.T) {
		status, err := stageDiarize(context.Background(), rec, func(v float64) {
			uiValues = append(uiValues, v)
		})
		if err != nil || status != "done" {
			t.Fatalf("stageDiarize after 10m Loading = (%q, %v), want (done, nil)", status, err)
		}
	})
	if len(uiValues) != 1 || uiValues[0] != 1.0 {
		t.Fatalf("unexpected UI progress values: %v", uiValues)
	}
	raw, err := os.ReadFile(filepath.Join(RecDir(rec.ID), "diarization.json"))
	if err != nil || string(raw) != sampleDiarizationJSON {
		t.Fatalf("diarization.json = (%q, %v), want %q", string(raw), err, sampleDiarizationJSON)
	}
}

func TestStageDiarizeRunningTenMinutesDoesNotSkip(t *testing.T) {
	rec := seedDiarizeTestRec(t)
	prevSpeech := Speech
	t.Cleanup(func() { Speech = prevSpeech })

	var uiValues []float64
	Speech = stubStagedDiarizeSpeech{
		diarizeStaged: func(ctx context.Context, _ string, _ int, progress func(DiarizeStage, float64)) ([]byte, error) {
			progress(DiarizeLoading, 0)
			progress(DiarizeRunning, 0.5)
			// Long VBx clustering phase with zero progress for 10 minutes.
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(10 * time.Minute):
			}
			progress(DiarizeRunning, 1.0)
			return []byte(sampleDiarizationJSON), nil
		},
	}

	synctest.Test(t, func(t *testing.T) {
		status, err := stageDiarize(context.Background(), rec, func(v float64) {
			uiValues = append(uiValues, v)
		})
		if err != nil || status != "done" {
			t.Fatalf("stageDiarize after 10m Running = (%q, %v), want (done, nil)", status, err)
		}
	})
	if len(uiValues) != 2 || uiValues[0] != 0.5 || uiValues[1] != 1.0 {
		t.Fatalf("unexpected UI progress values: %v", uiValues)
	}
	raw, err := os.ReadFile(filepath.Join(RecDir(rec.ID), "diarization.json"))
	if err != nil || string(raw) != sampleDiarizationJSON {
		t.Fatalf("diarization.json = (%q, %v), want %q", string(raw), err, sampleDiarizationJSON)
	}
}

func TestStageDiarizeFetchStallNinetySecondsSkipsAndDeliversTranscript(t *testing.T) {
	cases := []struct {
		name string
		run  func(ctx context.Context, progress func(DiarizeStage, float64)) ([]byte, error)
	}{
		{
			name: "stalled_before_first_callback",
			run: func(ctx context.Context, _ func(DiarizeStage, float64)) ([]byte, error) {
				// Simulates stalling during source probe or waiting on download gate.
				<-ctx.Done()
				return nil, ctx.Err()
			},
		},
		{
			name: "stalled_mid_download",
			run: func(ctx context.Context, progress func(DiarizeStage, float64)) ([]byte, error) {
				progress(DiarizeFetching, 0.0)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(45 * time.Second):
				}
				progress(DiarizeFetching, 0.25)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		},
		{
			name: "reentered_fetching_after_loading",
			run: func(ctx context.Context, progress func(DiarizeStage, float64)) ([]byte, error) {
				progress(DiarizeLoading, 0)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(5 * time.Minute):
				}
				// Returning to Fetching must re-arm the 90s fetch stall timer.
				progress(DiarizeFetching, 0.1)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := seedDiarizeTestRec(t)
			prevSpeech := Speech
			t.Cleanup(func() { Speech = prevSpeech })

			var uiValues []float64
			Speech = stubStagedDiarizeSpeech{
				diarizeStaged: func(ctx context.Context, _ string, _ int, progress func(DiarizeStage, float64)) ([]byte, error) {
					return tc.run(ctx, progress)
				},
			}

			var status string
			var err error
			synctest.Test(t, func(t *testing.T) {
				status, err = stageDiarize(context.Background(), rec, func(v float64) {
					uiValues = append(uiValues, v)
				})
			})
			if err != nil {
				t.Fatalf("stageDiarize returned error on fetch stall: %v", err)
			}
			if status != "skipped" {
				t.Fatalf("stageDiarize status = %q, want skipped", status)
			}
			if len(uiValues) != 0 {
				t.Fatalf("internal fetch/load callbacks leaked to UI progress: %v", uiValues)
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
		})
	}
}

func TestStageDiarizeActiveFetchProgressPreventsFalseStall(t *testing.T) {
	rec := seedDiarizeTestRec(t)
	prevSpeech := Speech
	t.Cleanup(func() { Speech = prevSpeech })

	var uiValues []float64
	Speech = stubStagedDiarizeSpeech{
		diarizeStaged: func(ctx context.Context, _ string, _ int, progress func(DiarizeStage, float64)) ([]byte, error) {
			// Slow download lasting 3 minutes total, advancing every 45s (< 90s).
			for i := 1; i <= 4; i++ {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(45 * time.Second):
					progress(DiarizeFetching, float64(i)*0.25)
				}
			}
			progress(DiarizeLoading, 0)
			progress(DiarizeRunning, 0.5)
			progress(DiarizeRunning, 1.0)
			return []byte(sampleDiarizationJSON), nil
		},
	}

	synctest.Test(t, func(t *testing.T) {
		status, err := stageDiarize(context.Background(), rec, func(v float64) {
			uiValues = append(uiValues, v)
		})
		if err != nil || status != "done" {
			t.Fatalf("stageDiarize with active fetch = (%q, %v), want (done, nil)", status, err)
		}
	})
	if len(uiValues) != 2 || uiValues[0] != 0.5 || uiValues[1] != 1.0 {
		t.Fatalf("unexpected UI progress values: %v", uiValues)
	}
}

func TestStageDiarizeParentCancelIsNotSkipped(t *testing.T) {
	rec := seedDiarizeTestRec(t)
	prevSpeech := Speech
	t.Cleanup(func() { Speech = prevSpeech })

	Speech = stubStagedDiarizeSpeech{
		diarizeStaged: func(ctx context.Context, _ string, _ int, progress func(DiarizeStage, float64)) ([]byte, error) {
			progress(DiarizeFetching, 0.1)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(10 * time.Second)
			cancel()
		}()
		status, err := stageDiarize(ctx, rec, nil)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("stageDiarize on parent cancel = (%q, %v), want context.Canceled", status, err)
		}
	})
}

package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Use distinct levels for each language. A restricted detector will always
// claim Mandarin when English is unavailable, including on weak replies.
type gapRuntime struct{}

func (gapRuntime) VAD(x []float32) ([]float32, error) {
	ps := make([]float32, len(x)/512)
	for i := range ps {
		ps[i] = 1
	}
	return ps, nil
}
func (gapRuntime) Detect(x []float32, candidates string) (string, float32, error) {
	peak := slices.Max(x)
	if candidates != "" && !strings.Contains(candidates, "en") {
		return "zh", .973, nil
	}
	switch {
	case peak > .25:
		return "en", .95, nil
	case peak > .125:
		return "zh", .96, nil
	default:
		return "zh", .2, nil
	}
}
func (gapRuntime) Decode(_ context.Context, _ []float32, lang, _ string, _ func() ([]byte, error), emit func(string) error) error {
	return emit(fmt.Sprintf("[{\"Text\":%q,\"Start\":0.2,\"End\":1}]", lang))
}
func (gapRuntime) Close() {}

func gapFixture(t *testing.T) func(string) {
	t.Helper()
	library(t)
	prev, assets := NewTiny, tinyAssets
	t.Cleanup(func() { NewTiny, tinyAssets = prev, assets })
	NewTiny = func([]byte, []byte) (TinyRuntime, error) { return gapRuntime{}, nil }
	tinyAssets = maps.Clone(assets)
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write([]byte("fixture"))
	z.Close()
	install := func(code string) {
		for _, f := range tinyFiles(tinyCodes[code]) {
			tinyAssets[f] = tinyAsset{int64(b.Len()), fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))}
			if err := tinyInstall(t.Context(), bytes.NewReader(b.Bytes()), tinyPath(f), tinyAssets[f], func(int64) {}); err != nil {
				t.Fatal(err)
			}
		}
	}
	install("zh")
	return install
}

// Each unit is 0.1 s of 16 kHz PCM, pairs are level and number of units.
func gapPCM(spans ...int) []byte {
	var b []byte
	for len(spans) > 0 {
		for range spans[1] * 1600 {
			b = binary.LittleEndian.AppendUint16(b, uint16(spans[0]))
		}
		spans = spans[2:]
	}
	return b
}

func TestTinyMissingRanges(t *testing.T) {
	gapFixture(t)
	offline := testOffline(t)
	const zh, en, weak = 6000, 10000, 2000
	for _, tc := range []struct {
		name  string
		spans []int
		count int
		gap   ASRGap
	}{
		{"middle", []int{zh, 30, 0, 10, en, 30, 0, 10, zh, 30}, 2, ASRGap{"en", 4, 7}},
		{"next window", []int{zh, 30, 0, 1180, en, 30}, 1, ASRGap{"en", 121, 124}},
		{"weak between missing", []int{zh, 30, 0, 10, en, 30, 0, 10, weak, 4, 0, 10, en, 30}, 1, ASRGap{"en", 4, 12.4}},
		{"weak before missing", []int{weak, 4, 0, 10, en, 30, 0, 10, zh, 30}, 1, ASRGap{"en", 0, 4.4}},
		{"all missing", []int{en, 30, 0, 10, weak, 4, 0, 10, en, 30}, 0, ASRGap{"en", 0, 8.4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wav := writeWAV(t, gapPCM(tc.spans...))
			result, err := recordingTranscript(t.Context(), ASRSettings{Provider: "builtin", Model: TinyModel}, wav, "auto", nil)
			if tc.count == 0 {
				var missing *tinyMissing
				if !errors.As(err, &missing) || missing.code != "en" || offline.runs != 0 {
					t.Fatalf("missing: %v, fallback %d", err, offline.runs)
				}
				return
			}
			if err != nil || len(result.Segments) != tc.count || len(result.Gaps) != 1 || result.Gaps[0] != tc.gap {
				t.Fatalf("got %+v, %v", result, err)
			}
			for _, s := range result.Segments {
				if !strings.HasPrefix(s.Text, "zh") || s.Start < tc.gap.End && s.End > tc.gap.Start {
					t.Fatalf("decoded missing speech: %+v", s)
				}
			}
		})
	}
}

func TestTinyMissingNoticeSurvivesRestartAndRetry(t *testing.T) {
	install := gapFixture(t)
	if _, err := UpdateSettings(func(s *Settings) { s.ASR = ASRSettings{Provider: "builtin", Model: TinyModel, DisableSystem: true} }); err != nil {
		t.Fatal(err)
	}
	id, err := InsertRec(F{"title": "test"})
	if err != nil {
		t.Fatal(err)
	}
	wav := filepath.Join(workDir(id), "audio16k.wav")
	if err = os.MkdirAll(filepath.Dir(wav), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(wav, wavBytes(gapPCM(6000, 30, 0, 10, 10000, 30), 16000, 0, 0), 0600); err != nil {
		t.Fatal(err)
	}
	run := func() {
		if state, err := stageTranscribe(t.Context(), GetRec(id), nil); err != nil || state != "done" {
			t.Fatal(state, err)
		}
	}
	run()
	Close()
	if err = Open(); err != nil {
		t.Fatal(err)
	}
	if notice := ASRGapNotice(id); !strings.Contains(notice, LanguageName("en")) {
		t.Fatal(notice)
	}
	install("en")
	if ASRGapNotice(id) == "" {
		t.Fatal("install alone should not replace saved recognition")
	}
	run()
	if notice := ASRGapNotice(id); notice != "" {
		t.Fatalf("notice after re-transcription: %s", notice)
	}
}

//go:build !harmony && !ios && !android

package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"actaviva/modules/tinyasr"
)

// Explicit test inputs only. Nothing is downloaded or sent to a service.
func TestTinyLive(t *testing.T) {
	dir := os.Getenv("ACTAVIVA_TINY_FIXTURES")
	packs := os.Getenv("ACTAVIVA_TINY_PACKS")
	if dir == "" || packs == "" {
		t.Skip("set ACTAVIVA_TINY_FIXTURES and ACTAVIVA_TINY_PACKS")
	}
	if !tinyasr.Available() {
		t.Fatal("build the desktop TinyASR library first")
	}
	old, prev := Home, NewTiny
	Home = t.TempDir()
	defer func() { Home, NewTiny = old, prev }()
	NewTiny = func(vad, lid []byte) (TinyRuntime, error) { return tinyasr.New(vad, lid) }
	install := func(name string) {
		t.Helper()
		f, err := os.Open(filepath.Join(packs, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := tinyInstall(t.Context(), f, tinyPath(name), tinyAssets[name], func(int64) {}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range tinyFiles(tinyCodes["zh"]) {
		install(name)
	}
	asr := ASRSettings{Provider: "builtin", Model: TinyModel}
	_, err := recordingTranscript(t.Context(), asr, filepath.Join(dir, "audio/yue_normal.wav"), "auto", nil)
	var missing *tinyMissing
	if !errors.As(err, &missing) || missing.code != "yue" {
		t.Errorf("missing Cantonese: %v", err)
	}
	mixed := filepath.Join(dir, "accept2/mixE1_0.4.wav")
	partial, err := recordingTranscript(t.Context(), asr, mixed, "auto", nil)
	if err != nil || len(partial.Gaps) != 1 || partial.Gaps[0].Language != "en" || len(partial.Segments) < 2 || partial.Segments[0].End > partial.Gaps[0].Start || partial.Segments[len(partial.Segments)-1].Start < partial.Gaps[0].End {
		t.Fatalf("one installed pack: %v %+v", err, partial)
	}
	for _, code := range []string{"yue", "ja", "en"} {
		install(tinyCodes[code])
	}
	for _, item := range []struct {
		file string
		want []string
	}{
		{"audio/ja_normal", []string{"おはようございます", "本日の定例"}},
		{"accept/short_answers_ja", []string{"はい", "ええ"}},
		{"audio/long_ja", []string{"原因を調査", "途中で別の言語", "議事録の作成言語"}},
		{"audio/zh_ja_mix", []string{"东京团队", "日本語の音声認識", "短い発話", "非常感谢"}},
		{"accept2/mixJ_0.4", []string{"门店", "日本側は新しい日程", "割引", "仓库"}},
		{"audio/yue_normal", []string{"大家好"}},
		{"accept2/mixE1_0.4", []string{"海外", "new schedule", "5% discount", "仓库"}},
		{"noise_eval/noise_cough_clatter", nil},
		{"noise_eval/noise_only_knocks_rustle", nil},
	} {
		t.Run(item.file, func(t *testing.T) {
			start := time.Now()
			r, err := tinyTranscribe(t.Context(), filepath.Join(dir, item.file+".wav"), "auto", nil)
			if err != nil || len(r.Gaps) != 0 {
				t.Fatal(err, r.Gaps)
			}
			var text string
			var end float64
			for _, s := range r.Segments {
				if s.Start < end || s.End <= s.Start || s.End > r.Seconds {
					t.Errorf("timestamps: %#v after %f", s, end)
				}
				end = s.End
				text += s.Text
			}
			t.Logf("%.2fs in %.3fs, %d segments: %s", r.Seconds, time.Since(start).Seconds(), len(r.Segments), text)
			if item.want == nil && text != "" {
				t.Error("noise produced text")
			}
			if item.want != nil && len(r.Segments) < 2 {
				t.Error("expected sentence boundaries")
			}
			for _, word := range item.want {
				if !strings.Contains(strings.ToLower(text), word) {
					t.Errorf("missing %q", word)
				}
			}
		})
	}

	t.Run("manual Japanese without TinyLID", func(t *testing.T) {
		if err := os.Remove(tinyPath(tinyLID)); err != nil {
			t.Fatal(err)
		}
		r, err := recordingTranscript(t.Context(), asr, filepath.Join(dir, "audio/ja_normal.wav"), "Japanese", nil)
		if err != nil || len(r.Segments) < 2 || !strings.Contains(r.Segments[0].Text, "おはようございます") {
			t.Fatalf("manual recognition: %v %+v", err, r.Segments)
		}
	})
}

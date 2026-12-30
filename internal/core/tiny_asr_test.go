package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"actaviva/internal/i18n"
)

func TestTinyCatalog(t *testing.T) {
	old := Home
	Home = t.TempDir()
	defer func() { Home = old }()
	if len(tinyCodes) != 29 || len(tinyAssets) != 22 {
		t.Fatal("catalog changed")
	}
	for _, l := range recognitionCatalog {
		file := tinyCodes[tinyCode(l.id)]
		supported := l.id != "Filipino"
		if IsTinyPack(file) != supported || ASRLanguageSupport(ASRSettings{Provider: "builtin", Model: TinyModel}, l.id).Supported != supported {
			t.Errorf("%s: %q", l.id, file)
		}
	}
	for file, a := range tinyAssets {
		sum, err := hex.DecodeString(a.sha)
		if err != nil || len(sum) != sha256.Size || a.size <= 0 {
			t.Fatal(file)
		}
	}
	for _, tc := range []struct{ lang, locale, code string }{{"auto", "ja-JP", "ja"}, {"Japanese", "en-US", "ja"}, {"auto", "zh-HK", "yue"}, {"auto", "zh-Hant-HK", "yue"}, {"English", "zh-Hans", "en"}, {"Russian", "en", "ru"}} {
		packs := TinyPacks(tc.lang, tc.locale)
		var pick string
		for _, p := range packs {
			if p.Recommended {
				if pick != "" {
					t.Fatal("multiple recommendations")
				}
				pick = p.File
			}
			if p.Present || p.Size != tinyAssets[p.File].size+tinyAssets[tinyVAD].size+tinyAssets[tinyLID].size {
				t.Fatalf("wrong initial state: %+v", p)
			}
		}
		if len(packs) != 20 || pick != tinyCodes[tc.code] {
			t.Fatalf("%+v: %s", tc, pick)
		}
	}
	for _, file := range []string{"../zh.tzf.gz", tinyVAD, tinyLID, ""} {
		if DeleteTinyPack(file) == nil || DownloadTinyPack(t.Context(), file, "", nil) == nil {
			t.Fatalf("not a pack: %q", file)
		}
	}
	if files, _ := os.ReadDir(Home); len(files) > 0 {
		t.Fatal("catalog or invalid operation created files")
	}
}

func TestTinyIntegrity(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "model")
	a := tinyAsset{4, fmt.Sprintf("%x", sha256.Sum256([]byte("good")))}
	install := func(ctx context.Context, data string) error {
		return tinyInstall(ctx, strings.NewReader(data), dest, a, func(int64) {})
	}
	for _, bad := range []string{"evil", "goo", "good!"} {
		if !errors.Is(install(t.Context(), bad), errTinyData) {
			t.Fatal("accepted bad data")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(install(ctx, "good"), context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal("failed download left files")
	}
	if err := install(t.Context(), "good"); err != nil {
		t.Fatal(err)
	}
	if install(t.Context(), "evil") == nil {
		t.Fatal("bad replacement")
	}
	if b, _ := os.ReadFile(dest); string(b) != "good" {
		t.Fatal("lost previous file")
	}
}

func TestTinyDefaultAndFallback(t *testing.T) {
	old, prev := Home, NewTiny
	Home = t.TempDir()
	defer func() { Home, NewTiny = old, prev }()
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		t.Fatal("attempted inference with no packs")
		return nil, nil
	}
	a := LoadSettings().ASR
	if a.Model != TinyModel || a.Provider != "builtin" || LocalPreview(a) {
		t.Fatalf("new library: %+v", a)
	}
	for _, keep := range []ASRSettings{{Provider: "builtin"}, {Provider: "builtin", Model: "1.7B-4bit"}, {Provider: "omlx", Model: "custom"}} {
		if _, err := UpdateSettings(func(s *Settings) { s.ASR = keep }); err != nil {
			t.Fatal(err)
		}
		if LoadSettings().ASR != keep {
			t.Fatalf("changed %v", keep)
		}
	}
	r := testOffline(t)
	wav := writeWAV(t, pcmOf(threeSpans...))
	if _, err := recordingTranscript(t.Context(), a, wav, "auto", nil); err != nil || r.runs != 1 || r.prepared {
		t.Fatalf("offline fallback: %v", err)
	}
	if _, err := recordingTranscript(t.Context(), a, wav, "Japanese", nil); err == nil || r.runs != 1 {
		t.Fatal("masked missing language")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := recordingTranscript(ctx, a, wav, "auto", nil); !errors.Is(err, context.Canceled) || r.runs != 1 {
		t.Fatal("masked cancellation")
	}
	if _, err := os.Stat(filepath.Join(Home, "models")); !os.IsNotExist(err) {
		t.Fatal("implicit download")
	}
}

func TestTinyDownloadOriginAndMirror(t *testing.T) {
	old, assets := Home, tinyAssets
	Home = t.TempDir()
	tinyAssets = maps.Clone(assets)
	defer func() { Home, tinyAssets = old, assets }()
	const data = "verified"
	pack := tinyCodes["ja"]
	for _, name := range tinyFiles(pack) {
		tinyAssets[name] = tinyAsset{int64(len(data)), fmt.Sprintf("%x", sha256.Sum256([]byte(data)))}
	}
	t.Setenv("HF_TOKEN", "unused-test-value")
	var calls []string
	httpTest := releaseTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || !strings.HasPrefix(req.URL.Path, "/TelegramMessenger/TinyASR/resolve/"+tinyRevision+"/models/") || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.URL.RawQuery != "" {
			t.Fatal("unexpected request")
		}
		calls = append(calls, req.URL.Host)
		body := data
		if req.URL.Host == "huggingface.co" {
			body = "tampered"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if err := downloadTinyPack(t.Context(), pack, "", nil, httpTest); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, " ") != strings.TrimSpace(strings.Repeat("huggingface.co hf-mirror.com ", 3)) {
		t.Fatal(calls)
	}
	for _, name := range tinyFiles(pack) {
		if b, err := os.ReadFile(tinyPath(name)); err != nil || string(b) != data {
			t.Fatal(name, err)
		}
	}
	if err := downloadTinyPack(t.Context(), pack, "", nil, httpTest); err != nil || len(calls) != 6 {
		t.Fatal("re-downloaded installed pack")
	}
	if err := DeleteTinyPack(pack); err != nil || !tinyPresent(tinyVAD) || !tinyPresent(tinyLID) || tinyPresent(pack) {
		t.Fatal("deletion affected shared models")
	}
}

func TestTinySentencesClampPadding(t *testing.T) {
	words := []tinyWord{{Text: "Hello.", Start: 0, End: .75}, {Text: "Again!", Start: 1, End: 2.5}, {Text: "…", Start: 2.6, End: 3, Join: true}}
	got := tinySentences(nil, words, 19.8, 20, 22)
	if len(got) != 2 || got[0].Start != 20 || got[0].End > got[1].Start || got[1].End != 22 || got[1].Text != "Again!…" {
		t.Fatalf("padded words: %+v", got)
	}
}

func TestTinyPackNotice(t *testing.T) {
	old := i18n.Lang()
	defer i18n.Set(old)
	for _, lang := range i18n.Languages() {
		i18n.Set(lang)
		got := failureText("transcribe", &tinyMissing{"yue"})
		if !strings.Contains(got, LanguageName("Cantonese")) {
			t.Fatal(got)
		}
		if strings.Contains(failureText("transcribe", &tinyMissing{"path/userdata"}), "userdata") {
			t.Fatal("unrecognized language exposed")
		}
	}
}

func TestTinyReadStreamingIntegrity(t *testing.T) {
	old, assets := Home, tinyAssets
	Home = t.TempDir()
	tinyAssets = maps.Clone(assets)
	defer func() { Home, tinyAssets = old, assets }()
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte("verified-payload"))
	_ = w.Close()
	raw := gz.Bytes()
	pack := tinyCodes["zh"]
	tinyAssets[pack] = tinyAsset{int64(len(raw)), fmt.Sprintf("%x", sha256.Sum256(raw))}
	if err := os.MkdirAll(filepath.Dir(tinyPath(pack)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tinyPath(pack), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := tinyRead(pack)
	if err != nil || string(got) != "verified-payload" {
		t.Fatalf("tinyRead valid: got %q err %v", string(got), err)
	}
	// Trailing bytes after gzip trailer must be rejected before returning payload.
	if err := os.WriteFile(tinyPath(pack), append(bytes.Clone(raw), 'x'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tinyRead(pack); !errors.Is(err, errTinyData) {
		t.Fatalf("expected errTinyData for trailing byte, got %v", err)
	}
	// Corrupted byte of identical size must be rejected.
	bad := bytes.Clone(raw)
	bad[len(bad)-1] ^= 0xff
	if err := os.WriteFile(tinyPath(pack), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tinyRead(pack); !errors.Is(err, errTinyData) {
		t.Fatalf("expected errTinyData for corruption, got %v", err)
	}
}

type fakeTinyRuntime struct{}

func (fakeTinyRuntime) VAD(pcm []float32) ([]float32, error) {
	frames := max(1, len(pcm)/512)
	out := make([]float32, frames)
	for i := range out {
		var peak float32
		for _, v := range pcm[i*512 : min(len(pcm), (i+1)*512)] {
			if v < 0 {
				v = -v
			}
			if v > peak {
				peak = v
			}
		}
		if peak > 0.05 {
			out[i] = 0.9
		}
	}
	return out, nil
}

func (fakeTinyRuntime) Detect(pcm []float32, _ string) (string, float32, error) {
	var peak float32
	for _, v := range pcm {
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
	}
	if peak < 0.5 {
		return "zh", 0.95, nil
	}
	return "ja", 0.95, nil
}

func (fakeTinyRuntime) Decode(_ context.Context, _ []float32, dialect, _ string, load func() ([]byte, error), onWords func(string) error) error {
	if _, err := load(); err != nil {
		return err
	}
	if strings.HasPrefix(dialect, "zh") {
		return onWords(`[{"text":"图书馆九点开放。","start":0.0,"end":0.8}]`)
	}
	return onWords(`[{"text":"明日は九時です。","start":0.0,"end":0.8}]`)
}

func (fakeTinyRuntime) Close() {}

func TestTinyDownloadErrorClassificationAndCancel(t *testing.T) {
	old, assets := Home, tinyAssets
	Home = t.TempDir()
	tinyAssets = maps.Clone(assets)
	defer func() { Home, tinyAssets = old, assets }()
	const data = "verified-pack"
	pack := tinyCodes["zh"]
	for _, name := range tinyFiles(pack) {
		tinyAssets[name] = tinyAsset{int64(len(data)), fmt.Sprintf("%x", sha256.Sum256([]byte(data)))}
	}
	// Checksum failure is classified as IsTinyDataError.
	badHash := releaseTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("corrupted-pak"))}, nil
	})
	if err := downloadTinyPack(t.Context(), pack, "huggingface", nil, badHash); err == nil || !IsTinyDataError(err) {
		t.Fatalf("expected checksum data error, got %v", err)
	}
	// HTTP 503 and network errors are NOT checksum errors.
	serverDown := releaseTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	if err := downloadTinyPack(t.Context(), pack, "huggingface", nil, serverDown); err == nil || IsTinyDataError(err) {
		t.Fatalf("expected non-checksum HTTP error, got %v", err)
	}
	offline := releaseTransport(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("network unreachable")
	})
	if err := downloadTinyPack(t.Context(), pack, "huggingface", nil, offline); err == nil || IsTinyDataError(err) {
		t.Fatalf("expected non-checksum offline error, got %v", err)
	}
	// Cancelling mid-download leaves no partial files behind.
	ctx, cancel := context.WithCancel(t.Context())
	slow := releaseTransport(func(req *http.Request) (*http.Response, error) {
		cancel()
		return nil, ctx.Err()
	})
	if err := downloadTinyPack(ctx, pack, "huggingface", nil, slow); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}
	if _, err := os.Stat(tinyPath(pack)); !os.IsNotExist(err) {
		t.Fatalf("pack should not exist after failed/canceled downloads: %v", err)
	}
}

type checkpointRuntime struct {
	decodes *atomic.Int32
	onCall  func(int32)
}

func (r checkpointRuntime) VAD(x []float32) ([]float32, error) {
	ps := make([]float32, len(x)/512)
	for i := range ps {
		ps[i] = 1
	}
	return ps, nil
}
func (r checkpointRuntime) Detect([]float32, string) (string, float32, error) { return "zh", 0.99, nil }
func (r checkpointRuntime) Decode(ctx context.Context, _ []float32, lang, _ string, _ func() ([]byte, error), emit func(string) error) error {
	n := r.decodes.Add(1)
	if r.onCall != nil {
		r.onCall(n)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return emit(fmt.Sprintf(`[{"Text":"part-%d","Start":0.2,"End":1.0}]`, n))
}
func (r checkpointRuntime) Close() {}

func TestTinyCheckpointAndMemoryResume(t *testing.T) {
	gapFixture(t)
	prevWin := tinyWindowSeconds
	tinyWindowSeconds = 15
	t.Cleanup(func() { tinyWindowSeconds = prevWin })

	var decodes atomic.Int32
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		return checkpointRuntime{
			decodes: &decodes,
			onCall: func(n int32) {
				if n == 2 {
					TinyMemoryWarning()
				}
			},
		}, nil
	}
	id, err := InsertRec(F{"title": "resume"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(RecDir(id), 0o700); err != nil {
		t.Fatal(err)
	}
	// Two windows: 3s speech at t=0, 14s silence, 3s speech at t=17s (total 20s > 15s window).
	wav := writeWAV(t, gapPCM(6000, 30, 0, 140, 6000, 30))
	ctx := withTinyRec(t.Context(), id)
	_, err = tinyTranscribe(ctx, wav, "Chinese", nil)
	if !errors.Is(err, errTinyMemory) {
		t.Fatalf("expected errTinyMemory, got %v", err)
	}
	if !isFile(tinyPositionPath(id)) {
		t.Fatal("expected pending-tiny.json checkpoint after window 1")
	}
	// Resume without memory warning: window 1 must not be decoded again!
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		return checkpointRuntime{decodes: &decodes}, nil
	}
	res, err := tinyTranscribe(ctx, wav, "Chinese", nil)
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if len(res.Segments) != 2 || res.Segments[0].Text != "part-1" || res.Segments[1].Text != "part-3" {
		t.Fatalf("unexpected resumed segments: %+v", res.Segments)
	}
	if decodes.Load() != 3 {
		t.Fatalf("expected 3 total decode calls (1 committed + 1 interrupted + 1 resumed), got %d", decodes.Load())
	}
}

func TestTinyQueueBackgroundKillAndResume(t *testing.T) {
	gapFixture(t)
	prevWin, prevPrograms := tinyWindowSeconds, Programs
	tinyWindowSeconds = 15
	Programs = false
	t.Cleanup(func() { tinyWindowSeconds, Programs = prevWin, prevPrograms })

	if _, err := UpdateSettings(func(s *Settings) { s.ASR = ASRSettings{Provider: "builtin", Model: TinyModel} }); err != nil {
		t.Fatal(err)
	}
	var decodes atomic.Int32
	hitWindow2 := make(chan struct{})
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		return checkpointRuntime{
			decodes: &decodes,
			onCall: func(n int32) {
				if n == 2 {
					select {
					case <-hitWindow2:
					default:
						close(hitWindow2)
					}
					TinyMemoryWarning()
				}
			},
		}, nil
	}
	id, err := InsertRec(F{"title": "bg-resume", "stages": map[string]string{"prepare": "done"}, "status": "queued", "stage": "transcribe"})
	if err != nil {
		t.Fatal(err)
	}
	wav := filepath.Join(workDir(id), "audio16k.wav")
	if err := os.WriteFile(wav, wavBytes(gapPCM(6000, 30, 0, 140, 6000, 30), 16000, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Queue.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-hitWindow2:
	case <-t.Context().Done():
		t.Fatal("timed out waiting for window 2")
	}
	// Simulate app termination in background after window 1 checkpointed.
	Queue.Stop()
	if !isFile(tinyPositionPath(id)) {
		t.Fatal("pending-tiny.json missing after background interruption")
	}
	// Reopen queue without memory warning: must resume from window 2 and clear checkpoint.
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		return checkpointRuntime{decodes: &decodes}, nil
	}
	if err := Queue.Start(); err != nil {
		t.Fatal(err)
	}
	defer Queue.Stop()
	var rec *Recording
	for range 200 {
		rec = GetRec(id)
		if rec != nil && (rec.Status == "ready" || rec.Status == "failed") {
			break
		}
		sleepCtx(t.Context(), 25*1e6)
	}
	if rec == nil || rec.Status != "ready" {
		t.Fatalf("expected resumed recording ready, got %+v", rec)
	}
	if isFile(tinyPositionPath(id)) {
		t.Fatal("pending-tiny.json should be removed after completion")
	}
	lines := GetLines(id)
	if len(lines) != 2 || lines[0].Text != "part-1" || lines[1].Text != "part-3" {
		t.Fatalf("unexpected resumed lines: %+v", lines)
	}
}

func TestTinyMemoryWarningStallStopsWithoutLoop(t *testing.T) {
	gapFixture(t)
	prevWin, prevPrograms, prevDelay, prevMax := tinyWindowSeconds, Programs, tinyMemoryRetryDelay, maxTinyMemoryStalls
	tinyWindowSeconds = 15
	Programs = false
	tinyMemoryRetryDelay = 20 * time.Millisecond
	maxTinyMemoryStalls = 3
	t.Cleanup(func() {
		tinyWindowSeconds, Programs, tinyMemoryRetryDelay, maxTinyMemoryStalls = prevWin, prevPrograms, prevDelay, prevMax
	})

	if _, err := UpdateSettings(func(s *Settings) { s.ASR = ASRSettings{Provider: "builtin", Model: TinyModel} }); err != nil {
		t.Fatal(err)
	}
	var decodes atomic.Int32
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		return checkpointRuntime{
			decodes: &decodes,
			onCall: func(n int32) {
				// Window 1 (n==1) commits pending-tiny.json; every attempt on window 2 hits a memory warning.
				if n >= 2 {
					TinyMemoryWarning()
				}
			},
		}, nil
	}
	id, err := InsertRec(F{"title": "mem-stall", "stages": map[string]string{"prepare": "done"}, "status": "queued", "stage": "transcribe"})
	if err != nil {
		t.Fatal(err)
	}
	wav := filepath.Join(workDir(id), "audio16k.wav")
	if err := os.WriteFile(wav, wavBytes(gapPCM(6000, 30, 0, 140, 6000, 30), 16000, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Queue.Start(); err != nil {
		t.Fatal(err)
	}
	defer Queue.Stop()
	var rec *Recording
	for range 200 {
		rec = GetRec(id)
		if rec != nil && (rec.Status == "failed" || rec.Status == "ready") {
			break
		}
		sleepCtx(t.Context(), 25*time.Millisecond)
	}
	if rec == nil || rec.Status != "failed" || !strings.Contains(rec.Error, tr("内存不足，转写已暂停，请稍后重试")) {
		t.Fatalf("expected bounded memory failure, got %+v", rec)
	}
	if !isFile(tinyPositionPath(id)) {
		t.Fatal("pending-tiny.json should be preserved for manual retry")
	}
	// Once memory recovers, explicit Requeue resumes from window 2 without re-decoding window 1.
	beforeRetry := decodes.Load()
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		return checkpointRuntime{decodes: &decodes}, nil
	}
	if err := Requeue(id, "transcribe"); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		rec = GetRec(id)
		if rec != nil && (rec.Status == "ready" || rec.Status == "failed") {
			break
		}
		sleepCtx(t.Context(), 25*time.Millisecond)
	}
	if rec == nil || rec.Status != "ready" {
		t.Fatalf("expected ready after manual retry, got %+v", rec)
	}
	if decodes.Load() != beforeRetry+1 {
		t.Fatalf("expected 1 resumed decode call after retry, got %d (before=%d)", decodes.Load(), beforeRetry)
	}
	lines := GetLines(id)
	if len(lines) != 2 || lines[0].Text != "part-1" {
		t.Fatalf("expected preserved window 1 + resumed window 2, got %+v", lines)
	}
	if isFile(tinyPositionPath(id)) {
		t.Fatal("pending-tiny.json should be removed after completion")
	}
}

type gapKillRuntime struct {
	gapRuntime
	calls  *atomic.Int32
	killAt int32
	onKill func()
}

func (r gapKillRuntime) Decode(ctx context.Context, pcm []float32, lang, pack string, read func() ([]byte, error), emit func(string) error) error {
	if r.calls != nil && r.calls.Add(1) == r.killAt {
		if r.onKill != nil {
			r.onKill()
		}
		TinyMemoryWarning()
		return ctx.Err()
	}
	return r.gapRuntime.Decode(ctx, pcm, lang, pack, read, emit)
}

func TestTinyCheckpointInvalidatedWhenPackInstalled(t *testing.T) {
	install := gapFixture(t)
	prevWin, prevPrograms := tinyWindowSeconds, Programs
	tinyWindowSeconds = 15
	Programs = false
	t.Cleanup(func() { tinyWindowSeconds, Programs = prevWin, prevPrograms })

	if _, err := UpdateSettings(func(s *Settings) { s.ASR = ASRSettings{Provider: "builtin", Model: TinyModel, DisableSystem: true} }); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	hitKill := make(chan struct{})
	NewTiny = func([]byte, []byte) (TinyRuntime, error) {
		return gapKillRuntime{
			calls:  &calls,
			killAt: 2,
			onKill: func() {
				select {
				case <-hitKill:
				default:
					close(hitKill)
				}
			},
		}, nil
	}
	id, err := InsertRec(F{"title": "pack-added-midway", "stages": map[string]string{"prepare": "done"}, "status": "queued", "stage": "transcribe"})
	if err != nil {
		t.Fatal(err)
	}
	// Window 1: zh (3s) + silence (1s) + en (3s, missing initially!) + silence (10s). Window 2: zh (3s).
	wav := filepath.Join(workDir(id), "audio16k.wav")
	if err := os.WriteFile(wav, wavBytes(gapPCM(6000, 30, 0, 10, 10000, 30, 0, 100, 6000, 30), 16000, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Queue.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-hitKill:
	case <-t.Context().Done():
		t.Fatal("timed out waiting for window 2 kill")
	}
	// App killed after window 1 checkpointed with missing English gap.
	Queue.Stop()
	if !isFile(tinyPositionPath(id)) {
		t.Fatal("expected pending-tiny.json with partial zh + missing en gap")
	}
	// User installs English pack before app relaunches.
	install("en")
	NewTiny = func([]byte, []byte) (TinyRuntime, error) { return gapRuntime{}, nil }
	if err := Queue.Start(); err != nil {
		t.Fatal(err)
	}
	defer Queue.Stop()
	var rec *Recording
	for range 200 {
		rec = GetRec(id)
		if rec != nil && (rec.Status == "ready" || rec.Status == "failed") {
			break
		}
		sleepCtx(t.Context(), 25*time.Millisecond)
	}
	if rec == nil || rec.Status != "ready" {
		t.Fatalf("expected ready after relaunch with en pack, got %+v", rec)
	}
	if notice := ASRGapNotice(id); notice != "" {
		t.Fatalf("stale gap notice survived pack install: %q", notice)
	}
	lines := GetLines(id)
	var hasZH, hasEN bool
	for _, l := range lines {
		if strings.HasPrefix(l.Text, "zh") {
			hasZH = true
		}
		if l.Text == "en" {
			hasEN = true
		}
	}
	if !hasZH || !hasEN {
		t.Fatalf("expected both zh and en after pack install, got %+v", lines)
	}
	if isFile(tinyPositionPath(id)) {
		t.Fatal("pending-tiny.json should be removed after completion")
	}
}

func TestTinyPartialMissingPackAndRetry(t *testing.T) {
	oldHome, oldTiny, assets := Home, NewTiny, tinyAssets
	Home = t.TempDir()
	tinyAssets = maps.Clone(assets)
	defer func() {
		Close()
		Home, NewTiny, tinyAssets = oldHome, oldTiny, assets
	}()
	if err := Open(); err != nil {
		t.Fatal(err)
	}
	// Build a valid gzipped payload for fake runtime loads.
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	if _, err := zw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := gzBuf.Bytes()
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	installFake := func(name string) {
		tinyAssets[name] = tinyAsset{int64(len(raw)), sum}
		p := tinyPath(name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	installFake(tinyVAD)
	installFake(tinyLID)
	installFake(tinyCodes["zh"])
	NewTiny = func(_, _ []byte) (TinyRuntime, error) { return &fakeTinyRuntime{}, nil }

	// Two spoken spans separated by 800ms of silence: 0.25 amplitude (zh) then 0.75 amplitude (ja).
	var pcm []byte
	addSpan := func(amp int16, sec float64) {
		for i := range int(sec * 16000) {
			v := amp
			if i%2 == 1 {
				v = -amp
			}
			pcm = binary.LittleEndian.AppendUint16(pcm, uint16(v))
		}
	}
	addSpan(8000, 1.2)
	addSpan(0, 0.8)
	addSpan(24000, 1.2)
	wav := writeWAV(t, pcm)
	first, err := TinyTranscribe(t.Context(), wav, "auto", nil)
	if err != nil {
		t.Fatalf("partial transcribe failed: %v", err)
	}
	if len(first.Segments) != 1 || !strings.Contains(first.Segments[0].Text, "图书馆") {
		t.Fatalf("expected preserved zh segment, got %+v", first.Segments)
	}
	if len(first.Gaps) != 1 || first.Gaps[0].Language != "ja" {
		t.Fatalf("expected ja gap, got %+v", first.Gaps)
	}
	recID := "test-partial-rec"
	if err := SaveASRGaps(recID, first.Gaps); err != nil {
		t.Fatal(err)
	}
	if notice := ASRGapNotice(recID); !strings.Contains(notice, LanguageName("ja")) {
		t.Fatalf("missing Japanese in gap notice: %q", notice)
	}
	// Install missing Japanese pack and retry: both segments recognized, gap cleared.
	installFake(tinyCodes["ja"])
	second, err := TinyTranscribe(t.Context(), wav, "auto", nil)
	if err != nil {
		t.Fatalf("retry transcribe failed: %v", err)
	}
	if len(second.Segments) != 2 || len(second.Gaps) != 0 {
		t.Fatalf("expected 2 segments and 0 gaps after adding ja pack, got segs=%+v gaps=%+v", second.Segments, second.Gaps)
	}
	if err := SaveASRGaps(recID, second.Gaps); err != nil {
		t.Fatal(err)
	}
	if notice := ASRGapNotice(recID); notice != "" {
		t.Fatalf("expected cleared gap notice, got %q", notice)
	}
}

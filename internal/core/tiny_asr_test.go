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
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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

type tinyChunkReader struct {
	ctx       context.Context
	data      []byte
	offset    int
	first     int
	chunk     int
	interval  time.Duration
	stallAt   int // >= 0: stall forever after sending this many bytes
	sentFirst bool
}

func (r *tinyChunkReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	if r.stallAt >= 0 && r.offset >= r.stallAt {
		<-r.ctx.Done()
		return 0, r.ctx.Err()
	}
	var want int
	if !r.sentFirst && r.first > 0 {
		r.sentFirst = true
		want = r.first
	} else {
		if r.interval > 0 {
			timer := time.NewTimer(r.interval)
			select {
			case <-r.ctx.Done():
				timer.Stop()
				return 0, r.ctx.Err()
			case <-timer.C:
			}
		}
		want = r.chunk
		if want <= 0 {
			want = len(r.data) - r.offset
		}
	}
	if r.stallAt >= 0 && r.offset+want > r.stallAt {
		want = r.stallAt - r.offset
	}
	if want > len(p) {
		want = len(p)
	}
	if want > len(r.data)-r.offset {
		want = len(r.data) - r.offset
	}
	n := copy(p, r.data[r.offset:r.offset+want])
	r.offset += n
	return n, nil
}

func assertNoTinyPartials(t *testing.T, pack string) {
	t.Helper()
	dir := filepath.Dir(tinyPath(pack))
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".partial-") {
			t.Fatalf("leftover partial file: %s", e.Name())
		}
	}
}

func setupTinyDownloadFixture(t *testing.T, pack string, payload []byte) {
	t.Helper()
	oldHome, oldAssets := Home, tinyAssets
	Home = t.TempDir()
	tinyAssets = maps.Clone(oldAssets)
	t.Cleanup(func() {
		Home = oldHome
		tinyAssets = oldAssets
	})
	sum := fmt.Sprintf("%x", sha256.Sum256(payload))
	for _, name := range tinyFiles(pack) {
		tinyAssets[name] = tinyAsset{int64(len(payload)), sum}
	}
}

func TestTinyDownloadFailoverAndTimeouts(t *testing.T) {
	pack := tinyCodes["zh"]
	checkCleanReq := func(t *testing.T, req *http.Request) {
		t.Helper()
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.URL.RawQuery != "" {
			t.Errorf("request leaked headers/query: %v %v", req.Header, req.URL.RawQuery)
		}
	}

	t.Run("header_timeout_fails_over_and_sticks", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("a"), 8*1024)
			setupTinyDownloadFixture(t, pack, payload)
			t.Setenv("HF_TOKEN", "secret-never-sent")
			var mu sync.Mutex
			var calls []string
			start := time.Now()
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				checkCleanReq(t, req)
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "huggingface.co" {
					<-req.Context().Done()
					return nil, req.Context().Err()
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})
			if err := downloadTinyPack(t.Context(), pack, "", nil, rt); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed != defaultTinyDownloadPolicy.headerTimeout {
				t.Fatalf("elapsed = %v, want %v", elapsed, defaultTinyDownloadPolicy.headerTimeout)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "hf-mirror.com", "hf-mirror.com"}
			if !slices.Equal(calls, want) {
				t.Fatalf("calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
			for _, f := range tinyFiles(pack) {
				if !tinyPresent(f) {
					t.Fatalf("missing installed file %s", f)
				}
			}
		})
	})

	t.Run("slow_transfer_fails_over_monotonic_progress_and_sticks", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			// 600 KB payload: 40 KB/s takes 15s (> 10s slowWindow) and is below 50 KB/s.
			payload := bytes.Repeat([]byte("b"), 600*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			start := time.Now()
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				checkCleanReq(t, req)
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "huggingface.co" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:      req.Context(),
							data:     payload,
							first:    40 * 1024,
							chunk:    40 * 1024,
							interval: time.Second,
							stallAt:  -1,
						}),
					}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})
			var fracs []float64
			if err := downloadTinyPack(t.Context(), pack, "", func(f float64) {
				fracs = append(fracs, f)
			}, rt); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed != defaultTinyDownloadPolicy.slowWindow {
				t.Fatalf("elapsed = %v, want %v", elapsed, defaultTinyDownloadPolicy.slowWindow)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "hf-mirror.com", "hf-mirror.com"}
			if !slices.Equal(calls, want) {
				t.Fatalf("calls = %v, want %v", calls, want)
			}
			if len(fracs) < 2 || fracs[len(fracs)-1] != 1 {
				t.Fatalf("unexpected progress series: %v", fracs)
			}
			for i, f := range fracs {
				if f < 0 || f > 1 {
					t.Fatalf("progress out of range: %v", fracs)
				}
				if i > 0 && f < fracs[i-1] {
					t.Fatalf("progress regressed: %v", fracs)
				}
			}
			assertNoTinyPartials(t, pack)
		})
	})

	t.Run("mid_stream_stall_auto_fails_over", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("c"), 16*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			start := time.Now()
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "huggingface.co" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:     req.Context(),
							data:    payload,
							first:   1024,
							stallAt: 1024,
						}),
					}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})
			if err := downloadTinyPack(t.Context(), pack, "", nil, rt); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed != defaultTinyDownloadPolicy.slowWindow {
				t.Fatalf("elapsed = %v, want %v", elapsed, defaultTinyDownloadPolicy.slowWindow)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "hf-mirror.com", "hf-mirror.com"}
			if !slices.Equal(calls, want) {
				t.Fatalf("calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
		})
	})

	t.Run("first_source_error_fails_over", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("d"), 4*1024)
			setupTinyDownloadFixture(t, pack, payload)
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "huggingface.co" {
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})
			if err := downloadTinyPack(t.Context(), pack, "", nil, rt); err != nil {
				t.Fatal(err)
			}
			assertNoTinyPartials(t, pack)
		})
	})

	t.Run("both_sources_slow_last_completes_without_pingpong", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			// 600 KB at 40 KB/s = 15s per file (slower than 50 KB/s, steady inside 30s stallTimeout).
			payload := bytes.Repeat([]byte("e"), 600*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(&tinyChunkReader{
						ctx:      req.Context(),
						data:     payload,
						first:    40 * 1024,
						chunk:    40 * 1024,
						interval: time.Second,
						stallAt:  -1,
					}),
				}, nil
			})
			if err := downloadTinyPack(t.Context(), pack, "", nil, rt); err != nil {
				t.Fatal(err)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "hf-mirror.com", "hf-mirror.com"}
			if !slices.Equal(calls, want) {
				t.Fatalf("calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
		})
	})

	t.Run("slow_origin_mirror_error_backtracks_and_sticks", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			// 600 KB at steady 40 KB/s (< 50 KB/s): origin is abandoned at 10s,
			// mirror fails 503, then download backtracks ONCE to origin with no
			// speed floor and uses origin directly for the remaining 2 files.
			payload := bytes.Repeat([]byte("m"), 600*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "hf-mirror.com" {
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(&tinyChunkReader{
						ctx:      req.Context(),
						data:     payload,
						first:    40 * 1024,
						chunk:    40 * 1024,
						interval: time.Second,
						stallAt:  -1,
					}),
				}, nil
			})
			var fracs []float64
			if err := downloadTinyPack(t.Context(), pack, "", func(f float64) {
				fracs = append(fracs, f)
			}, rt); err != nil {
				t.Fatal(err)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "huggingface.co", "huggingface.co", "huggingface.co"}
			if !slices.Equal(calls, want) {
				t.Fatalf("calls = %v, want %v", calls, want)
			}
			if len(fracs) < 2 || fracs[len(fracs)-1] != 1 {
				t.Fatalf("unexpected progress series: %v", fracs)
			}
			for i, f := range fracs {
				if f < 0 || f > 1 || (i > 0 && f < fracs[i-1]) {
					t.Fatalf("non-monotonic or invalid progress: %v", fracs)
				}
			}
			assertNoTinyPartials(t, pack)
		})
	})

	t.Run("slow_header_origin_mirror_error_backtracks_and_sticks", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			// Origin takes 12s to answer headers (> 8s headerTimeout, < 30s stallTimeout).
			// Mirror returns 503. Backtracking ONCE waits up to 30s so 12s succeeds,
			// and subsequent files go directly to origin without hitting mirror again.
			payload := bytes.Repeat([]byte("n"), 16*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "hf-mirror.com" {
					return nil, errors.New("mirror unreachable")
				}
				timer := time.NewTimer(12 * time.Second)
				select {
				case <-req.Context().Done():
					timer.Stop()
					return nil, req.Context().Err()
				case <-timer.C:
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})
			if err := downloadTinyPack(t.Context(), pack, "", nil, rt); err != nil {
				t.Fatal(err)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "huggingface.co", "huggingface.co", "huggingface.co"}
			if !slices.Equal(calls, want) {
				t.Fatalf("calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
		})
	})

	t.Run("slow_origin_mirror_stall_backtracks_and_caps_at_once", func(t *testing.T) {
		// Case A: slow steady origin (40 KB/s) + mirror stalls 30s -> backtracks once and completes.
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("p"), 600*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "hf-mirror.com" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:     req.Context(),
							data:    payload,
							first:   1024,
							stallAt: 1024,
						}),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(&tinyChunkReader{
						ctx:      req.Context(),
						data:     payload,
						first:    40 * 1024,
						chunk:    40 * 1024,
						interval: time.Second,
						stallAt:  -1,
					}),
				}, nil
			})
			if err := downloadTinyPack(t.Context(), pack, "", nil, rt); err != nil {
				t.Fatal(err)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "huggingface.co", "huggingface.co", "huggingface.co"}
			if !slices.Equal(calls, want) {
				t.Fatalf("case A calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
		})

		// Case B: origin slow on attempt 1, mirror stalls 30s, then origin ALSO fails on backtrack
		// (returns HTTP 502) -> stops after 1 backtrack and returns the real HTTP 502 error.
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("q"), 600*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			originCalls := 0
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				if req.URL.Host == "huggingface.co" {
					originCalls++
				}
				oc := originCalls
				mu.Unlock()
				if req.URL.Host == "hf-mirror.com" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:     req.Context(),
							data:    payload,
							first:   1024,
							stallAt: 1024,
						}),
					}, nil
				}
				if oc == 1 {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:      req.Context(),
							data:     payload,
							first:    40 * 1024,
							chunk:    40 * 1024,
							interval: time.Second,
							stallAt:  -1,
						}),
					}, nil
				}
				return &http.Response{StatusCode: http.StatusBadGateway, Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			err := downloadTinyPack(t.Context(), pack, "", nil, rt)
			if err == nil || !strings.Contains(err.Error(), "502") || IsTinyDataError(err) {
				t.Fatalf("case B expected http 502 error, got %v", err)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "huggingface.co"}
			if !slices.Equal(calls, want) {
				t.Fatalf("case B calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
		})

		// Case B2: origin slow on attempt 1, mirror stalls 30s, then origin ALSO stalls 30s on backtrack
		// -> stops after 1 backtrack and returns errTinyStall.
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("s"), 600*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			originCalls := 0
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				if req.URL.Host == "huggingface.co" {
					originCalls++
				}
				oc := originCalls
				mu.Unlock()
				if req.URL.Host == "huggingface.co" && oc == 1 {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:      req.Context(),
							data:     payload,
							first:    40 * 1024,
							chunk:    40 * 1024,
							interval: time.Second,
							stallAt:  -1,
						}),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(&tinyChunkReader{
						ctx:     req.Context(),
						data:    payload,
						first:   1024,
						stallAt: 1024,
					}),
				}, nil
			})
			start := time.Now()
			err := downloadTinyPack(t.Context(), pack, "", nil, rt)
			if !errors.Is(err, errTinyStall) || IsTinyDataError(err) {
				t.Fatalf("case B2 expected errTinyStall, got %v", err)
			}
			// 10s origin slow + 30s mirror stall + 30s origin backtrack stall = 70s virtual time.
			if elapsed := time.Since(start); elapsed != 70*time.Second {
				t.Fatalf("case B2 elapsed = %v, want 70s", elapsed)
			}
			want := []string{"huggingface.co", "hf-mirror.com", "huggingface.co"}
			if !slices.Equal(calls, want) {
				t.Fatalf("case B2 calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
		})

		// Case C: origin sends zero body bytes (stalled, not merely slow) + mirror returns 503
		// -> must NOT backtrack to a zero-data source; returns mirror's HTTP 503 directly.
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("r"), 16*1024)
			setupTinyDownloadFixture(t, pack, payload)
			var mu sync.Mutex
			var calls []string
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "hf-mirror.com" {
					return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(""))}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(&tinyChunkReader{
						ctx:     req.Context(),
						data:    payload,
						stallAt: 0,
					}),
				}, nil
			})
			err := downloadTinyPack(t.Context(), pack, "", nil, rt)
			if err == nil || !strings.Contains(err.Error(), "503") {
				t.Fatalf("case C expected http 503 error, got %v", err)
			}
			want := []string{"huggingface.co", "hf-mirror.com"}
			if !slices.Equal(calls, want) {
				t.Fatalf("case C calls = %v, want %v", calls, want)
			}
			assertNoTinyPartials(t, pack)
		})
	})

	t.Run("explicit_hub_never_switches_and_only_errors_on_stall", func(t *testing.T) {
		payload := bytes.Repeat([]byte("f"), 600*1024)
		for _, tc := range []struct{ hub, wantHost string }{
			{"huggingface", "huggingface.co"},
			{"mirror", "hf-mirror.com"},
		} {
			// Slow steady 40 KB/s must complete on explicit hub without switching.
			synctest.Test(t, func(t *testing.T) {
				setupTinyDownloadFixture(t, pack, payload)
				var mu sync.Mutex
				var calls []string
				slowRT := releaseTransport(func(req *http.Request) (*http.Response, error) {
					mu.Lock()
					calls = append(calls, req.URL.Host)
					mu.Unlock()
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:      req.Context(),
							data:     payload,
							first:    40 * 1024,
							chunk:    40 * 1024,
							interval: time.Second,
							stallAt:  -1,
						}),
					}, nil
				})
				if err := downloadTinyPack(t.Context(), pack, tc.hub, nil, slowRT); err != nil {
					t.Fatalf("%s slow steady failed: %v", tc.hub, err)
				}
				for _, h := range calls {
					if h != tc.wantHost {
						t.Fatalf("%s switched to %s", tc.hub, h)
					}
				}
			})

			// Complete body stall on explicit hub fails at 30s with errTinyStall without switching.
			synctest.Test(t, func(t *testing.T) {
				setupTinyDownloadFixture(t, pack, payload)
				var mu sync.Mutex
				var calls []string
				start := time.Now()
				stallRT := releaseTransport(func(req *http.Request) (*http.Response, error) {
					mu.Lock()
					calls = append(calls, req.URL.Host)
					mu.Unlock()
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:     req.Context(),
							data:    payload,
							first:   100,
							stallAt: 100,
						}),
					}, nil
				})
				err := downloadTinyPack(t.Context(), pack, tc.hub, nil, stallRT)
				if !errors.Is(err, errTinyStall) || IsTinyDataError(err) {
					t.Fatalf("%s expected errTinyStall, got %v", tc.hub, err)
				}
				if elapsed := time.Since(start); elapsed != defaultTinyDownloadPolicy.stallTimeout {
					t.Fatalf("%s stall elapsed = %v, want %v", tc.hub, elapsed, defaultTinyDownloadPolicy.stallTimeout)
				}
				if !slices.Equal(calls, []string{tc.wantHost}) {
					t.Fatalf("%s stall calls = %v, want [%s]", tc.hub, calls, tc.wantHost)
				}
				assertNoTinyPartials(t, pack)
			})

			// Hanging headers on explicit hub also fail at 30s with errTinyStall without switching.
			synctest.Test(t, func(t *testing.T) {
				setupTinyDownloadFixture(t, pack, payload)
				var mu sync.Mutex
				var calls []string
				start := time.Now()
				hangHeaderRT := releaseTransport(func(req *http.Request) (*http.Response, error) {
					mu.Lock()
					calls = append(calls, req.URL.Host)
					mu.Unlock()
					<-req.Context().Done()
					return nil, req.Context().Err()
				})
				err := downloadTinyPack(t.Context(), pack, tc.hub, nil, hangHeaderRT)
				if !errors.Is(err, errTinyStall) || IsTinyDataError(err) {
					t.Fatalf("%s header hang expected errTinyStall, got %v", tc.hub, err)
				}
				if elapsed := time.Since(start); elapsed != defaultTinyDownloadPolicy.stallTimeout {
					t.Fatalf("%s header hang elapsed = %v, want %v", tc.hub, elapsed, defaultTinyDownloadPolicy.stallTimeout)
				}
				if !slices.Equal(calls, []string{tc.wantHost}) {
					t.Fatalf("%s header hang calls = %v, want [%s]", tc.hub, calls, tc.wantHost)
				}
				assertNoTinyPartials(t, pack)
			})
		}
	})

	t.Run("cancel_during_failover_is_immediate_and_cleans_partials", func(t *testing.T) {
		// Cancel while mirror is transferring after failing over from slow origin:
		// returns context.Canceled immediately and does NOT backtrack.
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("g"), 600*1024)
			setupTinyDownloadFixture(t, pack, payload)
			ctx, cancel := context.WithCancel(t.Context())
			var mu sync.Mutex
			var calls []string
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				if req.URL.Host == "huggingface.co" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body: io.NopCloser(&tinyChunkReader{
							ctx:      req.Context(),
							data:     payload,
							first:    40 * 1024,
							chunk:    40 * 1024,
							interval: time.Second,
							stallAt:  -1,
						}),
					}, nil
				}
				go func() {
					time.Sleep(2 * time.Second)
					cancel()
				}()
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(&tinyChunkReader{
						ctx:     req.Context(),
						data:    payload,
						first:   1024,
						stallAt: 1024,
					}),
				}, nil
			})
			start := time.Now()
			err := downloadTinyPack(ctx, pack, "", nil, rt)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", err)
			}
			// 10s slow failover + 2s before user cancel = 12s virtual time (never waited 30s or backtracked).
			if elapsed := time.Since(start); elapsed != 12*time.Second {
				t.Fatalf("elapsed = %v, want 12s", elapsed)
			}
			if !slices.Equal(calls, []string{"huggingface.co", "hf-mirror.com"}) {
				t.Fatalf("unexpected calls: %v", calls)
			}
			assertNoTinyPartials(t, pack)
		})

		// Cancel before first source times out: never touches mirror.
		synctest.Test(t, func(t *testing.T) {
			payload := bytes.Repeat([]byte("g"), 16*1024)
			setupTinyDownloadFixture(t, pack, payload)
			ctx, cancel := context.WithCancel(t.Context())
			var mu sync.Mutex
			var calls []string
			rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, req.URL.Host)
				mu.Unlock()
				go func() {
					time.Sleep(2 * time.Second)
					cancel()
				}()
				<-req.Context().Done()
				return nil, req.Context().Err()
			})
			start := time.Now()
			if err := downloadTinyPack(ctx, pack, "", nil, rt); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", err)
			}
			if elapsed := time.Since(start); elapsed != 2*time.Second {
				t.Fatalf("elapsed = %v, want 2s", elapsed)
			}
			if !slices.Equal(calls, []string{"huggingface.co"}) {
				t.Fatalf("cancelled download still tried fallback: %v", calls)
			}
			assertNoTinyPartials(t, pack)
		})
	})

	// Uses real loopback TCP sockets via httptest.NewServer, which cannot run
	// inside a synctest bubble; uses relaxed margins for busy CI hosts.
	t.Run("real_http_transport_unblocks_on_slow_and_cancel", func(t *testing.T) {
		relaxedPolicy := tinyDownloadPolicy{
			headerTimeout:  200 * time.Millisecond,
			slowWindow:     250 * time.Millisecond,
			minBytesPerSec: 50 * 1024,
			stallTimeout:   time.Second,
			tick:           25 * time.Millisecond,
		}
		payload := bytes.Repeat([]byte("h"), 16*1024)
		setupTinyDownloadFixture(t, pack, payload)
		slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fl, _ := w.(http.Flusher)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:512])
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()
		}))
		defer slowSrv.Close()
		fastSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		}))
		defer fastSrv.Close()

		base := http.DefaultTransport.(*http.Transport).Clone()
		defer base.CloseIdleConnections()
		rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
			cloned := req.Clone(req.Context())
			target := fastSrv.URL
			if req.URL.Host == "huggingface.co" {
				target = slowSrv.URL
			}
			u, err := http.NewRequestWithContext(req.Context(), http.MethodGet, target+req.URL.Path, nil)
			if err != nil {
				return nil, err
			}
			cloned.URL = u.URL
			cloned.Host = u.Host
			return base.RoundTrip(cloned)
		})
		if err := downloadTinyPackWithPolicy(t.Context(), pack, "", nil, rt, relaxedPolicy); err != nil {
			t.Fatal(err)
		}
		assertNoTinyPartials(t, pack)
	})
}

type tinyLiveCountBody struct {
	io.ReadCloser
	t0    time.Time
	host  string
	path  string
	bytes atomic.Int64
	logf  func(string, ...any)
}

func (b *tinyLiveCountBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.bytes.Add(int64(n))
	}
	return n, err
}

func (b *tinyLiveCountBody) Close() error {
	err := b.ReadCloser.Close()
	b.logf("BODY DONE host=%s path=%s bytes=%d elapsed=%s", b.host, filepath.Base(b.path), b.bytes.Load(), time.Since(b.t0).Round(time.Millisecond))
	return err
}

// Live test, off by default and never in CI:
// ACTAVIVA_TINY_LIVE_AUTO=1 go test -v -count=1 -run TestTinyDownloadAutoLive ./internal/core
func TestTinyDownloadAutoLive(t *testing.T) {
	if os.Getenv("ACTAVIVA_TINY_LIVE_AUTO") != "1" {
		t.Skip("set ACTAVIVA_TINY_LIVE_AUTO=1 to run live auto download test")
	}
	oldHome := Home
	Home = t.TempDir()
	defer func() { Home = oldHome }()

	base := http.DefaultTransport.(*http.Transport).Clone()
	defer base.CloseIdleConnections()
	rt := releaseTransport(func(req *http.Request) (*http.Response, error) {
		t0 := time.Now()
		resp, err := base.RoundTrip(req)
		if err != nil {
			t.Logf("REQ FAIL host=%s path=%s elapsed=%s err=%v", req.URL.Host, filepath.Base(req.URL.Path), time.Since(t0).Round(time.Millisecond), err)
			return nil, err
		}
		t.Logf("REQ RESP host=%s path=%s status=%d header_elapsed=%s", req.URL.Host, filepath.Base(req.URL.Path), resp.StatusCode, time.Since(t0).Round(time.Millisecond))
		if resp.StatusCode == http.StatusOK {
			resp.Body = &tinyLiveCountBody{ReadCloser: resp.Body, t0: t0, host: req.URL.Host, path: req.URL.Path, logf: t.Logf}
		}
		return resp, nil
	})

	start := time.Now()
	var prev float64
	if err := downloadTinyPackWithPolicy(t.Context(), tinyCodes["zh"], "", func(f float64) {
		if f < prev || f > 1 {
			t.Errorf("invalid progress transition: %v -> %v", prev, f)
		}
		prev = f
	}, rt, defaultTinyDownloadPolicy); err != nil {
		t.Fatalf("live auto download failed after %s: %v", time.Since(start).Round(time.Millisecond), err)
	}
	t.Logf("TOTAL ELAPSED=%s final_progress=%.4f", time.Since(start).Round(time.Millisecond), prev)
	for _, f := range tinyFiles(tinyCodes["zh"]) {
		if !tinyPresent(f) {
			t.Fatalf("missing file %s", f)
		}
	}
	assertNoTinyPartials(t, tinyCodes["zh"])
}

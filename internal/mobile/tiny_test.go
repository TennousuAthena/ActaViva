//go:build harmony || mobile

package mobile

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

type stubTinyRuntime struct{}

func (stubTinyRuntime) VAD([]float32) ([]float32, error)                  { return nil, nil }
func (stubTinyRuntime) Detect([]float32, string) (string, float32, error) { return "", 0, nil }
func (stubTinyRuntime) Decode(context.Context, []float32, string, string, func() ([]byte, error), func(string) error) error {
	return nil
}
func (stubTinyRuntime) Close() {}

func withStubTiny(t *testing.T) {
	t.Helper()
	prev := core.NewTiny
	core.NewTiny = func(_, _ []byte) (core.TinyRuntime, error) { return stubTinyRuntime{}, nil }
	t.Cleanup(func() { core.NewTiny = prev })
}

func openTinyTestLib(t *testing.T, home string) {
	t.Helper()
	loc, voice, was, lang := time.Local, core.VoiceprintDir, core.Home, i18n.Lang()
	for _, name := range []string{"TMPDIR", "GODEBUG", "SSL_CERT_DIR", "ACTAVIVA_NO_FFMPEG"} {
		t.Setenv(name, os.Getenv(name))
	}
	if err := OpenOnce(Request{Home: home, Locale: "zh-Hans"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		core.Close()
		time.Local, core.VoiceprintDir, core.Home = loc, voice, was
		i18n.Set(lang)
	})
}

func TestHarmonyTinyDefaultAndLegacyUnchanged(t *testing.T) {
	withStubTiny(t)
	// 1. Fresh library defaults to Lightweight (TinyASR) with system fallback enabled.
	fresh := t.TempDir()
	openTinyTestLib(t, fresh)
	cfg, err := Run(t.Context(), "config", Request{})
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.(core.F)
	asr := m["asr"].(service)
	if !m["tinyAvailable"].(bool) || !m["tinySelected"].(bool) || m["tinyReady"].(bool) || m["tinyHasPacks"].(bool) {
		t.Fatalf("unexpected fresh tiny flags: %+v", m)
	}
	if asr.Provider != "builtin" || asr.Model != core.TinyModel || m["disableSystem"].(bool) {
		t.Fatalf("unexpected fresh ASR defaults: asr=%+v disableSystem=%v", asr, m["disableSystem"])
	}

	// Switching to System Mandarin separates builtin(model="") from TinyASR.
	cfg, err = Run(t.Context(), "asrSave", Request{ASR: service{Clear: true}, DisableSystem: false})
	if err != nil {
		t.Fatal(err)
	}
	m = cfg.(core.F)
	if m["tinySelected"].(bool) || m["asr"].(service).Model != "" || m["asr"].(service).URL != "" {
		t.Fatalf("system Mandarin conflated with TinyASR: %+v", m)
	}

	// Switching back to TinyASR preserves explicit disableSystem choice on HarmonyOS.
	cfg, err = Run(t.Context(), "tinySelect", Request{DisableSystem: true})
	if err != nil {
		t.Fatal(err)
	}
	m = cfg.(core.F)
	if !m["tinySelected"].(bool) || !m["disableSystem"].(bool) {
		t.Fatalf("tinySelect did not preserve disableSystem: %+v", m)
	}
	cfg, err = Run(t.Context(), "tinySelect", Request{DisableSystem: false})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.(core.F)["disableSystem"].(bool) {
		t.Fatal("tinySelect failed to re-enable system fallback")
	}

	// Download hub setting persists and rejects invalid hubs.
	for _, hub := range []string{"mirror", "huggingface", ""} {
		cfg, err = Run(t.Context(), "modelHub", Request{Value: hub})
		if err != nil || cfg.(core.F)["hub"].(string) != hub {
			t.Fatalf("modelHub(%q): cfg=%+v err=%v", hub, cfg, err)
		}
	}
	if _, err := Run(t.Context(), "modelHub", Request{Value: "invalid"}); err == nil {
		t.Fatal("accepted invalid hub")
	}

	// Language support matches TinyASR catalog (Filipino unsupported, Japanese supported).
	cfg, err = Run(t.Context(), "recordingLanguage", Request{Value: "Filipino"})
	if err != nil {
		t.Fatal(err)
	}
	sup := cfg.(core.F)["languageSupport"].(core.LanguageSupport)
	if sup.Supported || sup.Note == "" {
		t.Fatalf("expected Filipino unsupported note, got %+v", sup)
	}
	cfg, err = Run(t.Context(), "recordingLanguage", Request{Value: "Japanese"})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.(core.F)["languageSupport"].(core.LanguageSupport).Supported {
		t.Fatal("Japanese should be supported by TinyASR")
	}
	core.Close()

	// 2. Legacy library with builtin (System Mandarin) stays unchanged.
	legacyBuiltin := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacyBuiltin, "settings.json"), []byte(`{"asr":{"provider":"builtin"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := OpenOnce(Request{Home: legacyBuiltin, Locale: "zh-Hans"}); err != nil {
		t.Fatal(err)
	}
	cfg, err = Run(t.Context(), "config", Request{})
	if err != nil {
		t.Fatal(err)
	}
	m = cfg.(core.F)
	if m["tinySelected"].(bool) || m["asr"].(service).Model != "" || m["asr"].(service).URL != "" {
		t.Fatalf("legacy builtin library was altered: %+v", m)
	}
	core.Close()

	// 3. Legacy library with cloud ASR stays unchanged.
	legacyCloud := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacyCloud, "settings.json"), []byte(`{"asr":{"provider":"openai","base_url":"https://api.openai.com/v1","model":"whisper-1"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := OpenOnce(Request{Home: legacyCloud, Locale: "zh-Hans"}); err != nil {
		t.Fatal(err)
	}
	cfg, err = Run(t.Context(), "config", Request{})
	if err != nil {
		t.Fatal(err)
	}
	m = cfg.(core.F)
	if m["tinySelected"].(bool) || m["asr"].(service).Provider != "openai" || m["asr"].(service).Model != "whisper-1" {
		t.Fatalf("legacy cloud library was altered: %+v", m)
	}
}

func TestHarmonyTinyNoPacksAndSystemFallback(t *testing.T) {
	withStubTiny(t)
	home := t.TempDir()
	openTinyTestLib(t, home)

	// Create a short recorded PCM recording.
	dirVal, err := Run(t.Context(), "start", Request{Mic: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := dirVal.(string)
	pcm := make([]byte, 32000)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(1200))
	}
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
		t.Fatal(err)
	}
	idVal, err := Run(t.Context(), "finish", Request{Value: dir})
	if err != nil {
		t.Fatal(err)
	}
	recID := idVal.(string)

	// Auto language with no packs + fallback enabled -> delegates to System Mandarin.
	res, err := Run(t.Context(), "transcribe", Request{ID: recID, CanFallback: true})
	if err != nil || !res.(core.F)["system"].(bool) {
		t.Fatalf("expected system fallback for auto with no packs, got res=%+v err=%v", res, err)
	}

	// Chinese language with no packs + fallback enabled -> delegates to System Mandarin.
	if _, err := Run(t.Context(), "recordingLanguage", Request{Value: "Chinese"}); err != nil {
		t.Fatal(err)
	}
	res, err = Run(t.Context(), "transcribe", Request{ID: recID, CanFallback: true})
	if err != nil || !res.(core.F)["system"].(bool) {
		t.Fatalf("expected system fallback for Chinese with no packs, got res=%+v err=%v", res, err)
	}

	// Japanese with no packs -> NEVER falls back to System Mandarin.
	if _, err := Run(t.Context(), "recordingLanguage", Request{Value: "Japanese"}); err != nil {
		t.Fatal(err)
	}
	if res, err = Run(t.Context(), "transcribe", Request{ID: recID, CanFallback: true}); err == nil || !strings.Contains(err.Error(), "日语") {
		t.Fatalf("expected Japanese missing pack error without fallback, got res=%+v err=%v", res, err)
	}

	// Filipino -> unsupported error, NEVER falls back to System Mandarin.
	if _, err := Run(t.Context(), "recordingLanguage", Request{Value: "Filipino"}); err != nil {
		t.Fatal(err)
	}
	if res, err = Run(t.Context(), "transcribe", Request{ID: recID, CanFallback: true}); err == nil || !strings.Contains(err.Error(), "不支持") {
		t.Fatalf("expected Filipino unsupported error, got res=%+v err=%v", res, err)
	}

	// Auto language with system fallback disabled -> actionable download error.
	if _, err := Run(t.Context(), "recordingLanguage", Request{Value: "auto"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), "tinySelect", Request{DisableSystem: true}); err != nil {
		t.Fatal(err)
	}
	if res, err = Run(t.Context(), "transcribe", Request{ID: recID, CanFallback: true}); err == nil || !strings.Contains(err.Error(), "语言包") {
		t.Fatalf("expected download pack error when fallback disabled, got res=%+v err=%v", res, err)
	}
}

func TestHarmonyTinyDownloadCancelAndOffline(t *testing.T) {
	withStubTiny(t)
	prevLoopback := core.WaveLoopbackOnly
	core.WaveLoopbackOnly = true
	t.Cleanup(func() { core.WaveLoopbackOnly = prevLoopback })

	home := t.TempDir()
	openTinyTestLib(t, home)

	// Cancelled download returns context.Canceled and creates no files.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, "tinyDownload", Request{Value: "zh.tzf.gz"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// Pack list works without WaveQueue and recommends zh for zh-Hans locale.
	packsVal, err := Run(t.Context(), "tinyPacks", Request{Locale: "zh-Hans"})
	if err != nil {
		t.Fatal(err)
	}
	packs := packsVal.([]core.TinyPack)
	if len(packs) != 20 {
		t.Fatalf("expected 20 packs, got %d", len(packs))
	}
	var zhRec bool
	for _, p := range packs {
		if p.File == "zh.tzf.gz" && p.Recommended && !p.Present {
			zhRec = true
		}
	}
	if !zhRec {
		t.Fatalf("expected zh.tzf.gz recommended and not present: %+v", packs)
	}
}

func TestReadLivePCMLagAndMix(t *testing.T) {
	dir := t.TempDir()
	// More than 15 seconds of unread audio pauses captions cleanly.
	lag := make([]byte, 32000*16)
	if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), lag, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readLivePCM(dir, 0, true, false); err == nil || !strings.Contains(err.Error(), "字幕已暂停") {
		t.Fatalf("expected lag pause error, got %v", err)
	}

	// Mixing mic + system saturates int16 cleanly.
	mixDir := t.TempDir()
	mic := make([]byte, 640)
	sys := make([]byte, 640)
	for i := 0; i < 640; i += 2 {
		binary.LittleEndian.PutUint16(mic[i:], uint16(22000))
		binary.LittleEndian.PutUint16(sys[i:], uint16(15000))
	}
	if err := os.WriteFile(filepath.Join(mixDir, "mic.pcm"), mic, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mixDir, "system.pcm"), sys, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readLivePCM(mixDir, 0, true, true)
	if err != nil || len(got) != 640 {
		t.Fatalf("mix failed: len=%d err=%v", len(got), err)
	}
	if sample := int16(binary.LittleEndian.Uint16(got[0:2])); sample != 32767 {
		t.Fatalf("expected saturated 32767, got %d", sample)
	}
}

func TestHarmonyRetranscribeRequiresConfirmAndArchivesHistory(t *testing.T) {
	home := t.TempDir()
	openTinyTestLib(t, home)

	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"text":"重新转写后的原文。","segments":[{"start":0.0,"end":1.0,"text":"重新转写后的原文。"}]}`)
	}))
	defer server.Close()
	// Configure loopback ASR fixture with consent.
	draft := service{Provider: "custom", URL: server.URL + "/v1", Model: "fixture"}
	notice := draftNotice(Request{Value: "asr", ASR: draft})
	draft.Consent = notice.Scope
	if _, err := Run(t.Context(), "asrSave", Request{ASR: draft, DisableSystem: true}); err != nil {
		t.Fatal(err)
	}
	dirVal, err := Run(t.Context(), "start", Request{Mic: true})
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]byte, 32000)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:], uint16(1200))
	}
	if err := os.WriteFile(filepath.Join(dirVal.(string), "mic.pcm"), pcm, 0600); err != nil {
		t.Fatal(err)
	}
	idVal, err := Run(t.Context(), "finish", Request{Value: dirVal.(string)})
	if err != nil {
		t.Fatal(err)
	}
	recID := idVal.(string)
	// Save user-edited transcript first.
	if _, err := Run(t.Context(), "lines", Request{ID: recID, Lines: []core.Line{{Start: 0, End: 1, Speaker: -1, Text: "用户改过的原文。"}}}); err != nil {
		t.Fatal(err)
	}
	// Without explicit confirmation (Enabled=false), transcribe MUST NOT replace existing transcript.
	if _, err := Run(t.Context(), "transcribe", Request{ID: recID, Enabled: false}); err == nil {
		t.Fatal("expected unconfirmed retranscribe to be rejected")
	}
	if calls.Load() != 0 {
		t.Fatalf("unconfirmed retranscribe contacted ASR (%d calls)", calls.Load())
	}
	if lines := core.GetLines(recID); len(lines) != 1 || lines[0].Text != "用户改过的原文。" {
		t.Fatalf("existing transcript altered without confirmation: %+v", lines)
	}
	// With explicit confirmation (Enabled=true), transcript is replaced and prior version is archived.
	if _, err := Run(t.Context(), "transcribe", Request{ID: recID, Enabled: true}); err != nil {
		t.Fatalf("confirmed retranscribe failed: %v", err)
	}
	if lines := core.GetLines(recID); len(lines) != 1 || lines[0].Text != "重新转写后的原文。" {
		t.Fatalf("expected replaced transcript, got %+v", lines)
	}
	history, err := core.TranscriptHistory(recID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(history)
	if len(history) != 1 || !strings.Contains(string(raw), "用户改过的原文。") {
		t.Fatalf("expected prior transcript archived in transcript_history, got %s", string(raw))
	}
}

func TestHarmonyTranscribeDedupWritesOnceAndStopsOnDelete(t *testing.T) {
	loc, voice, was, lang := time.Local, core.VoiceprintDir, core.Home, i18n.Lang()
	for _, name := range []string{"TMPDIR", "GODEBUG", "SSL_CERT_DIR", "ACTAVIVA_NO_FFMPEG"} {
		t.Setenv(name, os.Getenv(name))
	}
	a := &app{t: t, replies: map[int64]chan string{}, asked: map[string]int{}, started: make(chan struct{}, 9)}
	ready := make(chan struct{})
	home := t.TempDir()
	s, err := Open(Options{Home: home, Temp: filepath.Join(home, "tmp"), Locale: "zh-Hans", Zone: "Asia/Shanghai", Offers: []string{"secrets"}},
		func(kind Kind, id int64, data []byte) { a.hear(ready, kind, id, string(data)) })
	if err != nil {
		t.Fatal(err)
	}
	a.s = s
	close(ready)
	t.Cleanup(func() { s.Close(); time.Local, core.VoiceprintDir, core.Home = loc, voice, was; i18n.Set(lang) })

	started := make(chan struct{}, 2)
	release := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 2)
	var asrCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		asrCalls.Add(1)
		started <- struct{}{}
		select {
		case <-release:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"text":"单次写入的原文。","segments":[{"start":0.0,"end":1.0,"text":"单次写入的原文。"}]}`)
		case <-r.Context().Done():
			cancelled <- struct{}{}
		}
	}))
	defer server.Close()
	draft := a.approve("asr", service{Provider: "custom", URL: server.URL + "/v1", Model: "fixture"})
	a.call("asrSave", core.F{"asr": draft, "disableSystem": true}, nil)

	makeRec := func() string {
		var dir, id string
		a.call("start", core.F{"mic": true}, &dir)
		pcm := make([]byte, 32000)
		for i := 0; i < len(pcm); i += 2 {
			binary.LittleEndian.PutUint16(pcm[i:], uint16(1200))
		}
		if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), pcm, 0600); err != nil {
			t.Fatal(err)
		}
		a.call("finish", core.F{"value": dir}, &id)
		return id
	}

	// 1. Concurrent transcribe on same recording is rejected; completes and writes once.
	rec1 := makeRec()
	_, ch1 := a.send("transcribe", core.F{"id": rec1})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("transcribe did not start")
	}
	a.reject("transcribe", core.F{"id": rec1})
	release <- struct{}{}
	if errMsg := a.wait(ch1, nil); errMsg != "" {
		t.Fatalf("first transcribe failed: %s", errMsg)
	}
	if asrCalls.Load() != 1 {
		t.Fatalf("expected 1 ASR call, got %d", asrCalls.Load())
	}
	if lines := core.GetLines(rec1); len(lines) != 1 || lines[0].Text != "单次写入的原文。" {
		t.Fatalf("unexpected lines: %+v", lines)
	}
	if hist, _ := core.TranscriptHistory(rec1); len(hist) != 0 {
		t.Fatalf("single write should not archive a duplicate revision: %+v", hist)
	}

	// 2. Deleting a recording stops its in-flight transcription and writes nothing.
	rec2 := makeRec()
	_, ch2 := a.send("transcribe", core.F{"id": rec2})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("second transcribe did not start")
	}
	a.call("delete", core.F{"id": rec2}, nil)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("delete did not cancel in-flight transcribe")
	}
	if errMsg := a.wait(ch2, nil); errMsg == "" {
		t.Fatal("expected deleted recording transcribe to fail")
	}
	if core.GetRec(rec2) != nil || len(core.GetLines(rec2)) != 0 {
		t.Fatal("deleted recording should not have lines or row")
	}
}

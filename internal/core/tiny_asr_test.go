package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

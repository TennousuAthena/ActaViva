package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"actaviva/internal/i18n"
	"golang.org/x/net/websocket"
)

func TestRecognitionLanguagesOrder(t *testing.T) {
	old := i18n.Lang()
	defer i18n.Set(old)

	wantHead := []string{"auto", "Chinese", "English", "Cantonese", "Japanese", "Korean"}
	for _, uiLang := range i18n.Languages() {
		i18n.Set(uiLang)
		list := RecognitionLanguages()
		if len(list) != 31 {
			t.Fatalf("%s: got %d languages, want 31", uiLang, len(list))
		}
		for i, id := range wantHead {
			if list[i].ID != id || list[i].Name == "" {
				t.Fatalf("%s: index %d = %+v, want id %q", uiLang, i, list[i], id)
			}
		}
		// Remaining 25 must be sorted by localized name (pinyin / alphabetical).
		for i := len(wantHead) + 1; i < len(list); i++ {
			a, b := list[i-1].Name, list[i].Name
			ka, kb := PinyinKey(a), PinyinKey(b)
			if ka > kb || (ka == kb && a > b) {
				t.Fatalf("%s: unsorted at %d: %q (%s) before %q (%s)", uiLang, i, a, ka, b, kb)
			}
		}
	}
}

func TestNormalizeAndCanonicalLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"": "auto", "auto": "auto", "Auto": "auto", "自动": "auto", "自动识别": "auto", "自动检测": "auto",
		"zh": "Chinese", "cmn": "Chinese", "Chinese": "Chinese", "中文": "Chinese", "zh-CN": "Chinese",
		"yue": "Cantonese", "粤语": "Cantonese", "粵語": "Cantonese", "zh-HK": "Cantonese",
		"ja": "Japanese", "jpn": "Japanese", "日语": "Japanese", "日語": "Japanese",
		"th": "Thai", "泰语": "Thai", "泰語": "Thai",
		"fil": "Filipino", "tl": "Filipino", "Tagalog": "Filipino", "菲律宾语": "Filipino",
		"it": "Italian", "意大利语": "Italian", "義大利語": "Italian",
		"mk": "Macedonian", "马其顿语": "Macedonian", "馬其頓語": "Macedonian",
	} {
		if got := CanonicalLanguage(in); got != want {
			t.Errorf("CanonicalLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSystemLocaleAllLanguages(t *testing.T) {
	old := i18n.Lang()
	defer i18n.Set(old)

	i18n.Set(i18n.Hans)
	if SystemLocale("auto") != "" || SystemLocale("") != "" {
		t.Fatal("auto should request OS default locale")
	}
	if SystemLocale("Chinese") != "zh-CN" || SystemLocale("Cantonese") != "zh-HK" ||
		SystemLocale("Thai") != "th-TH" || SystemLocale("Filipino") != "fil-PH" ||
		SystemLocale("Macedonian") != "mk-MK" {
		t.Fatalf("unexpected locales: zh=%s yue=%s th=%s fil=%s mk=%s",
			SystemLocale("Chinese"), SystemLocale("Cantonese"), SystemLocale("Thai"), SystemLocale("Filipino"), SystemLocale("Macedonian"))
	}
	for _, l := range recognitionCatalog {
		loc := SystemLocale(l.id)
		if !strings.Contains(loc, "-") {
			t.Errorf("SystemLocale(%q) = %q, expected BCP-47 tag", l.id, loc)
		}
	}
	i18n.Set(i18n.Hant)
	if SystemLocale("Chinese") != "zh-TW" {
		t.Fatalf("Hant Chinese locale = %q, want zh-TW", SystemLocale("Chinese"))
	}
}

func TestASRLanguageSupportMatrix(t *testing.T) {
	old := i18n.Lang()
	defer i18n.Set(old)
	i18n.Set(i18n.Hans)

	for _, tc := range []struct {
		provider, model, lang string
		supported, autoOnly   bool
		noteContains          string
	}{
		{"builtin", "0.6B", "auto", true, false, ""},
		{"builtin", "0.6B", "Thai", true, false, ""},
		{"omlx", "", "Macedonian", true, false, ""},
		{"whispercpp", "whisper-1", "auto", true, false, ""},
		{"whispercpp", "whisper-1", "Cantonese", true, false, ""},
		{"groq", "whisper-large-v3-turbo", "Cantonese", true, false, ""},
		{"mistral", "voxtral-mini-latest", "Cantonese", true, false, ""},
		{"elevenlabs", "scribe_v3", "Filipino", true, false, ""},
		{"openai", "gpt-4o-transcribe", "Japanese", true, false, ""},
		{"openai", "gpt-4o-transcribe", "Cantonese", false, false, "不能指定粤语，将自动检测"},
		{"openai", "whisper-1", "Cantonese", false, false, "不能指定粤语，将自动检测"},
		{"openai", "gpt-transcribe", "Cantonese", true, false, ""},
		{"qwen", "qwen3-asr-flash", "Cantonese", true, false, ""},
		{"qwen", "qwen3-asr-flash", "Thai", true, false, ""},
		{"qwen", "qwen3-asr-flash", "Dutch", false, false, "不能指定荷兰语，将自动检测"},
		{"qwen", "qwen3-asr-flash", "Macedonian", false, false, "不能指定马其顿语，将自动检测"},
		{"ling", "Ming-3.0-asr-tiny", "Chinese", true, false, ""},
		{"ling", "Ming-3.0-asr-tiny", "English", true, false, ""},
		{"ling", "Ming-3.0-asr-tiny", "Japanese", false, false, "不能指定日语，将自动检测"},
		{"ling", "Ming-3.0-asr-tiny", "Cantonese", false, false, "不能指定粤语，将自动检测"},
		{"zhipu", "glm-asr-2512", "auto", true, true, ""},
		{"zhipu", "glm-asr-2512", "Japanese", false, true, "仅支持自动检测"},
		{"siliconflow", "FunAudioLLM/SenseVoiceSmall", "auto", true, true, ""},
		{"siliconflow", "FunAudioLLM/SenseVoiceSmall", "Chinese", false, true, "仅支持自动检测"},
		{"custom", "whisper-1", "Cantonese", true, false, ""},
		{"", "", "Japanese", true, false, ""},
	} {
		got := ASRLanguageSupport(ASRSettings{Provider: tc.provider, Model: tc.model}, tc.lang)
		if got.Supported != tc.supported || got.AutoOnly != tc.autoOnly || (tc.noteContains != "" && !strings.Contains(got.Note, tc.noteContains)) || (tc.supported && got.Note != "") {
			t.Errorf("%s/%s (%s): got %+v, want supported=%v autoOnly=%v note~%q",
				tc.provider, tc.model, tc.lang, got, tc.supported, tc.autoOnly, tc.noteContains)
		}
	}

	i18n.Set(i18n.Hant)
	if got := ASRLanguageSupport(ASRSettings{Provider: "qwen"}, "Dutch"); got.Supported || got.Note != "此服務無法指定荷蘭語，將自動偵測" {
		t.Errorf("zh-Hant qwen note: %+v", got)
	}
	i18n.Set(i18n.En)
	if got := ASRLanguageSupport(ASRSettings{Provider: "zhipu"}, "Thai"); got.Supported || got.Note != "This service only supports auto-detect" {
		t.Errorf("en zhipu note: %+v", got)
	}
	if got := ASRLanguageSupport(ASRSettings{Provider: "qwen"}, "Dutch"); got.Supported || got.Note != "This service can’t set Dutch; auto-detect will be used" {
		t.Errorf("en qwen note: %+v", got)
	}
}

func TestASRLanguageSupportUnseenModels(t *testing.T) {
	// Models discovered dynamically from /models must behave sensibly even
	// when their exact ID is not hard-coded.
	for _, tc := range []struct {
		provider, model, lang string
		wantField, wantVal    string
		wantSupported         bool
	}{
		{"openai", "gpt-transcribe-2027-01", "Cantonese", "languages[]", "yue", true},
		{"openai", "gpt-5-transcribe", "Japanese", "language", "ja", true},
		{"openai", "gpt-5-transcribe", "Cantonese", "", "", false},
		{"qwen", "qwen4-asr-flash", "Japanese", "language", "ja", true},
		{"qwen", "qwen4-asr-flash", "Dutch", "", "", false},
		{"groq", "whisper-large-v4", "Cantonese", "language", "yue", true},
		{"mistral", "voxtral-small-transcribe-3-0", "Cantonese", "language", "yue", true},
		{"elevenlabs", "scribe_v4", "Filipino", "language_code", "fil", true},
		{"zhipu", "glm-asr-next", "Chinese", "", "", false},
		{"siliconflow", "Vendor/FutureASR", "English", "", "", false},
		{"custom", "future-asr-v2", "Thai", "language", "th", true},
	} {
		a := ASRSettings{Provider: tc.provider, Model: tc.model}
		f, v := ASRLanguageParam(a, tc.lang)
		sup := ASRLanguageSupport(a, tc.lang)
		if f != tc.wantField || v != tc.wantVal || sup.Supported != tc.wantSupported {
			t.Errorf("%s/%s (%s): param=(%q,%q) sup=%+v, want param=(%q,%q) supported=%v",
				tc.provider, tc.model, tc.lang, f, v, sup, tc.wantField, tc.wantVal, tc.wantSupported)
		}
	}
}

type capturedMultipart struct {
	mu       sync.Mutex
	paths    []string
	requests [][]string
}

func startCaptureASR(t *testing.T) (string, *capturedMultipart) {
	t.Helper()
	cap := &capturedMultipart{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"status":"healthy"}`)
			return
		}
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		var fields []string
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			b, _ := io.ReadAll(p)
			if p.FormName() != "file" {
				fields = append(fields, p.FormName()+"="+string(b))
			}
		}
		cap.mu.Lock()
		cap.paths = append(cap.paths, r.URL.Path)
		cap.requests = append(cap.requests, fields)
		cap.mu.Unlock()
		fmt.Fprint(w, `{"text":"ok"}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, cap
}

func TestASRProviderRequestParameters(t *testing.T) {
	asrTestSetup(t, "")
	wav := writeWAV(t, pcmOf([2]float64{1, 3}))

	type multipartCase struct {
		name, provider, model, lang, wantPath string
		wantFields                            []string
	}
	for _, tc := range []multipartCase{
		{"omlx auto", "omlx", "Qwen3-ASR-1.7B-8bit", "auto", "/v1/audio/transcriptions", []string{"model=Qwen3-ASR-1.7B-8bit", "max_tokens=160"}},
		{"omlx ja", "omlx", "Qwen3-ASR-1.7B-8bit", "Japanese", "/v1/audio/transcriptions", []string{"model=Qwen3-ASR-1.7B-8bit", "max_tokens=160", "language=Japanese"}},
		{"omlx th", "omlx", "Qwen3-ASR-1.7B-8bit", "Thai", "/v1/audio/transcriptions", []string{"model=Qwen3-ASR-1.7B-8bit", "max_tokens=160", "language=Thai"}},
		{"whispercpp auto", "whispercpp", "whisper-1", "auto", "/inference", []string{"model=whisper-1", "response_format=verbose_json", "language=auto"}},
		{"whispercpp yue", "whispercpp", "whisper-1", "Cantonese", "/inference", []string{"model=whisper-1", "response_format=verbose_json", "language=yue"}},
		{"whispercpp fil", "whispercpp", "whisper-1", "Filipino", "/inference", []string{"model=whisper-1", "response_format=verbose_json", "language=tl"}},
		{"openai gpt4o ja", "openai", "gpt-4o-transcribe", "Japanese", "/v1/audio/transcriptions", []string{"model=gpt-4o-transcribe", "response_format=json", "language=ja"}},
		{"openai gpt4o yue unsupported", "openai", "gpt-4o-transcribe", "Cantonese", "/v1/audio/transcriptions", []string{"model=gpt-4o-transcribe", "response_format=json"}},
		{"openai gpt-transcribe yue", "openai", "gpt-transcribe", "Cantonese", "/v1/audio/transcriptions", []string{"model=gpt-transcribe", "response_format=json", "languages[]=yue"}},
		{"openai gpt-transcribe auto", "openai", "gpt-transcribe", "auto", "/v1/audio/transcriptions", []string{"model=gpt-transcribe", "response_format=json"}},
		{"groq yue", "groq", "whisper-large-v3-turbo", "Cantonese", "/v1/audio/transcriptions", []string{"model=whisper-large-v3-turbo", "response_format=verbose_json", "language=yue"}},
		{"groq th", "groq", "whisper-large-v3-turbo", "Thai", "/v1/audio/transcriptions", []string{"model=whisper-large-v3-turbo", "response_format=verbose_json", "language=th"}},
		{"groq auto", "groq", "whisper-large-v3-turbo", "auto", "/v1/audio/transcriptions", []string{"model=whisper-large-v3-turbo", "response_format=verbose_json"}},
		{"mistral yue", "mistral", "voxtral-mini-latest", "Cantonese", "/v1/audio/transcriptions", []string{"model=voxtral-mini-latest", "response_format=json", "language=yue"}},
		{"mistral fil", "mistral", "voxtral-mini-latest", "Filipino", "/v1/audio/transcriptions", []string{"model=voxtral-mini-latest", "response_format=json", "language=tl"}},
		{"elevenlabs yue", "elevenlabs", "scribe_v3", "Cantonese", "/v1/speech-to-text", []string{"model_id=scribe_v3", "timestamps_granularity=word", "tag_audio_events=false", "language_code=yue"}},
		{"elevenlabs fil", "elevenlabs", "scribe_v3", "Filipino", "/v1/speech-to-text", []string{"model_id=scribe_v3", "timestamps_granularity=word", "tag_audio_events=false", "language_code=fil"}},
		{"elevenlabs auto", "elevenlabs", "scribe_v3", "auto", "/v1/speech-to-text", []string{"model_id=scribe_v3", "timestamps_granularity=word", "tag_audio_events=false"}},
		{"ling zh", "ling", "Ming-3.0-asr-tiny", "Chinese", "/v1/audio/transcriptions", []string{"model=Ming-3.0-asr-tiny", "response_format=json", "language=zh"}},
		{"ling en", "ling", "Ming-3.0-asr-tiny", "English", "/v1/audio/transcriptions", []string{"model=Ming-3.0-asr-tiny", "response_format=json", "language=en"}},
		{"ling ja unsupported", "ling", "Ming-3.0-asr-tiny", "Japanese", "/v1/audio/transcriptions", []string{"model=Ming-3.0-asr-tiny", "response_format=json"}},
		{"zhipu ja ignored", "zhipu", "glm-asr-2512", "Japanese", "/v1/audio/transcriptions", []string{"model=glm-asr-2512", "stream=false"}},
		{"siliconflow zh ignored", "siliconflow", "FunAudioLLM/SenseVoiceSmall", "Chinese", "/v1/audio/transcriptions", []string{"model=FunAudioLLM/SenseVoiceSmall"}},
		{"custom yue", "custom", "whisper-1", "Cantonese", "/v1/audio/transcriptions", []string{"model=whisper-1", "response_format=verbose_json", "language=yue"}},
		{"custom th", "custom", "whisper-1", "Thai", "/v1/audio/transcriptions", []string{"model=whisper-1", "response_format=verbose_json", "language=th"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url, cap := startCaptureASR(t)
			base := url
			if tc.provider != "whispercpp" {
				base += "/v1"
			}
			a := ASRSettings{Provider: tc.provider, BaseURL: base, Model: tc.model, APIKey: "fixture"}
			if _, err := RecognizeService(t.Context(), a, wav, tc.lang, false, nil); err != nil {
				t.Fatal(err)
			}
			if len(cap.requests) != 1 || cap.paths[0] != tc.wantPath || !slices.Equal(cap.requests[0], tc.wantFields) {
				t.Fatalf("path=%v fields=%v, want path=%s fields=%v", cap.paths, cap.requests, tc.wantPath, tc.wantFields)
			}
		})
	}

	// Qwen uses JSON asr_options.language: verify Thai, Filipino, and unsupported Dutch.
	for _, tc := range []struct {
		lang, wantCode string
	}{
		{"Thai", "th"},
		{"Filipino", "fil"},
		{"Dutch", ""},
		{"auto", ""},
	} {
		t.Run("qwen "+tc.lang, func(t *testing.T) {
			var gotCode string
			var hasCode bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var q struct {
					Options map[string]any `json:"asr_options"`
				}
				if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
					t.Error(err)
				}
				if v, ok := q.Options["language"].(string); ok {
					gotCode, hasCode = v, true
				}
				fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
			}))
			defer srv.Close()
			a := ASRSettings{Provider: "qwen", BaseURL: srv.URL + "/v1/chat/completions", Model: "qwen3-asr-flash", APIKey: "fixture"}
			if _, err := RecognizeService(t.Context(), a, wav, tc.lang, false, nil); err != nil {
				t.Fatal(err)
			}
			if hasCode != (tc.wantCode != "") || gotCode != tc.wantCode {
				t.Fatalf("qwen %s: has=%v code=%q, want %q", tc.lang, hasCode, gotCode, tc.wantCode)
			}
		})
	}
}

func TestAutoDetectChunkingPreservesShortRepliesAndCloudParity(t *testing.T) {
	asrTestSetup(t, "")

	// 1. Short replies (0.2 s, 0.3 s, 0.4 s) with silence before and after must
	// never be dropped in either auto-detect or pinned mode (both with long
	// 1.5 s pauses and with conversational 0.8 s pauses).
	for _, dur := range []float64{0.2, 0.3, 0.4} {
		// Isolated short reply flanked by 1.5 s silence on both sides.
		isolated := writeWAV(t, pcmOf([2]float64{0, 1.5}, [2]float64{1, dur}, [2]float64{0, 1.5}))
		// Multi-turn dialogue: 2.0 s question, 0.8 s pause, short reply, 0.8 s pause, 2.0 s follow-up.
		dialogue := writeWAV(t, pcmOf(
			[2]float64{1, 2.0}, [2]float64{0, 0.8}, [2]float64{1, dur}, [2]float64{0, 0.8}, [2]float64{1, 2.0},
		))
		replyStart, replyEnd := 2.8, 2.8+dur
		for _, tc := range []struct {
			name, path string
			wantLo     float64
			wantHi     float64
		}{
			{fmt.Sprintf("isolated_%.1fs", dur), isolated, 1.5, 1.5 + dur},
			{fmt.Sprintf("dialogue_%.1fs", dur), dialogue, replyStart, replyEnd},
		} {
			for _, lang := range []string{"auto", "Chinese"} {
				w, err := openWAV(tc.path)
				if err != nil {
					t.Fatal(err)
				}
				d := w.duration()
				runs, err := w.silences(vadQuiet, int64(math.Round(vadMinSilence*float64(w.rate))))
				if err != nil {
					w.f.Close()
					t.Fatal(err)
				}
				var chunks [][2]float64
				if lang == "auto" {
					pauses, err := w.silences(vadQuiet, int64(math.Round(omlxAutoSilence*float64(w.rate))))
					w.f.Close()
					if err != nil {
						t.Fatal(err)
					}
					chunks = buildAutoChunks(d, silenceSeconds(pauses, w.rate, d), omlxAutoPad, omlxAutoMergeGap, vadMaxChunk, omlxAutoMinRaw)
				} else {
					w.f.Close()
					chunks = buildChunks(d, silenceSeconds(runs, w.rate, d), vadPad, vadMergeGap, vadMaxChunk, vadMinSpeech)
				}
				covered := false
				for _, c := range chunks {
					if c[0] <= tc.wantLo+0.002 && c[1] >= tc.wantHi-0.002 {
						covered = true
						break
					}
				}
				if !covered {
					t.Fatalf("%s (%s): short utterance [%.2f, %.2f] was dropped; chunks=%v", tc.name, lang, tc.wantLo, tc.wantHi, chunks)
				}
			}
		}
	}

	// 2. Short sentence sandwiched between two long sentences of another
	// language (0.4 s pauses): oMLX auto-detect keeps the short middle sentence
	// in its own chunk instead of absorbing it into the long neighbors.
	sandwiched := writeWAV(t, pcmOf(
		[2]float64{1, 5.5}, [2]float64{0, 0.4}, [2]float64{1, 1.4}, [2]float64{0, 0.4}, [2]float64{1, 5.5},
	))
	urlAuto, capAuto := startCaptureASR(t)
	var progressSteps []int
	trAuto, err := RecognizeService(t.Context(), ASRSettings{Provider: "omlx", BaseURL: urlAuto + "/v1", APIKey: "k"}, sandwiched, "auto", false, func(done, total int) {
		progressSteps = append(progressSteps, done*100+total)
	})
	if err != nil || trAuto.Chunks != 3 || len(capAuto.requests) != 3 {
		t.Fatalf("oMLX auto sandwiched chunks = %d (reqs=%d), err=%v; want 3", trAuto.Chunks, len(capAuto.requests), err)
	}
	if !slices.Equal(progressSteps, []int{103, 203, 303}) {
		t.Fatalf("unexpected progress steps: %v", progressSteps)
	}

	// 3. Impulsive bursts shorter than omlxAutoMinRaw (e.g. 50 ms knock) are
	// filtered out instead of sent as standalone chunks.
	knocks := writeWAV(t, pcmOf(
		[2]float64{0, 0.8}, [2]float64{1, 0.05}, [2]float64{0, 0.8}, [2]float64{1, 1.5}, [2]float64{0, 0.8},
	))
	urlKnocks, capKnocks := startCaptureASR(t)
	trKnocks, err := RecognizeService(t.Context(), ASRSettings{Provider: "omlx", BaseURL: urlKnocks + "/v1", APIKey: "k"}, knocks, "auto", false, nil)
	if err != nil || trKnocks.Chunks != 1 || len(capKnocks.requests) != 1 {
		t.Fatalf("oMLX auto with 50ms knock: chunks=%d reqs=%d err=%v, want 1", trKnocks.Chunks, len(capKnocks.requests), err)
	}

	// 4. Pinned oMLX and all cloud providers keep exact 0cc040d chunking.
	urlPinned, capPinned := startCaptureASR(t)
	trPinned, err := RecognizeService(t.Context(), ASRSettings{Provider: "omlx", BaseURL: urlPinned + "/v1", APIKey: "k"}, sandwiched, "Chinese", false, nil)
	if err != nil || trPinned.Chunks != 1 || len(capPinned.requests) != 1 {
		t.Fatalf("oMLX pinned sandwiched chunks = %d (reqs=%d), err=%v; want 1", trPinned.Chunks, len(capPinned.requests), err)
	}

	for _, provider := range []string{"openai", "groq", "mistral", "elevenlabs", "ling", "zhipu", "siliconflow", "custom"} {
		u1, c1 := startCaptureASR(t)
		tr1, err := RecognizeService(t.Context(), ASRSettings{Provider: provider, BaseURL: u1 + "/v1", APIKey: "k"}, sandwiched, "auto", false, nil)
		if err != nil {
			t.Fatalf("%s auto: %v", provider, err)
		}
		u2, c2 := startCaptureASR(t)
		tr2, err := RecognizeService(t.Context(), ASRSettings{Provider: provider, BaseURL: u2 + "/v1", APIKey: "k"}, sandwiched, "Chinese", false, nil)
		if err != nil {
			t.Fatalf("%s pinned: %v", provider, err)
		}
		if tr1.Chunks != tr2.Chunks || len(c1.requests) != len(c2.requests) || tr1.Chunks != 1 {
			t.Fatalf("%s chunk mismatch: auto=%d pinned=%d, want 1", provider, tr1.Chunks, tr2.Chunks)
		}
	}

	// 5. Cancellation stops immediately between auto-detect chunks.
	ctx, cancel := context.WithCancel(t.Context())
	urlCancel, capCancel := startCaptureASR(t)
	_, err = RecognizeService(ctx, ASRSettings{Provider: "omlx", BaseURL: urlCancel + "/v1", APIKey: "k"}, sandwiched, "auto", false, func(done, _ int) {
		if done == 1 {
			cancel()
		}
	})
	if err == nil || len(capCancel.requests) != 1 {
		t.Fatalf("cancel after chunk 1: reqs=%d err=%v, want 1 req + canceled", len(capCancel.requests), err)
	}
}

func TestDefaultLanguageAndLegacySettingsCompat(t *testing.T) {
	savedHome := Home
	t.Cleanup(func() { Home = savedHome })
	oldLang := i18n.Lang()
	defer i18n.Set(oldLang)

	// New libraries default to "auto" in every UI language.
	for _, ui := range i18n.Languages() {
		i18n.Set(ui)
		Home = t.TempDir()
		if got := LoadSettings().Language; got != AutoLanguage {
			t.Fatalf("new library (%s): default language = %q, want %q", ui, got, AutoLanguage)
		}
	}

	// Existing libraries preserve their saved language unchanged.
	for _, saved := range []string{"Chinese", "English", "Japanese", "auto"} {
		Home = t.TempDir()
		raw := fmt.Sprintf(`{"language": %q, "voice_names": {"user": "我"}}`, saved)
		if err := os.WriteFile(SettingsPath(), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := LoadSettings().Language; got != saved {
			t.Fatalf("legacy settings %q: loaded %q", saved, got)
		}
	}

	// Empty language in an old settings file falls back to "auto".
	Home = t.TempDir()
	if err := os.WriteFile(SettingsPath(), []byte(`{"language": ""}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings().Language; got != AutoLanguage {
		t.Fatalf("empty legacy language: loaded %q, want %q", got, AutoLanguage)
	}
}

func TestRequeueUpdatesLanguageOnlyForTranscribe(t *testing.T) {
	library(t)
	asrTestSetup(t, "")
	id, err := InsertRec(F{
		"title":    "Old Meeting",
		"status":   "ready",
		"language": "Chinese",
		"stages":   F{"prepare": "done", "transcribe": "done", "diarize": "done", "identify": "done", "merge": "done", "notes": "done", "index": "done"},
	})
	if err != nil {
		t.Fatal(err)
	}
	url, cap := startCaptureASR(t)
	if _, err := UpdateSettings(func(s *Settings) {
		s.Language = "Japanese"
		s.ASR = ASRSettings{Provider: "omlx", BaseURL: url + "/v1", APIKey: "k"}
	}); err != nil {
		t.Fatal(err)
	}

	// Requeueing notes or speaker stages must NOT overwrite the recording's language.
	for _, stage := range []string{"notes", "diarize", "identify"} {
		if err := Requeue(id, stage); err != nil {
			t.Fatal(stage, err)
		}
		if got := GetRec(id).Language; got != "Chinese" {
			t.Fatalf("Requeue(%s) changed language to %q, want Chinese", stage, got)
		}
	}

	// Requeueing transcribe updates rec.Language to the current setting and uses it.
	if err := Requeue(id, "transcribe"); err != nil {
		t.Fatal(err)
	}
	rec := GetRec(id)
	if rec.Language != "Japanese" {
		t.Fatalf("Requeue(transcribe) language = %q, want Japanese", rec.Language)
	}
	wav := filepath.Join(workDir(id), "audio16k.wav")
	if err := os.WriteFile(wav, wavBytes(pcmOf([2]float64{1, 3}), 16000, 0, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if state, err := stageTranscribe(t.Context(), rec, nil); err != nil || state != "done" {
		t.Fatalf("stageTranscribe: %s %v", state, err)
	}
	if len(cap.requests) != 1 || !slices.Contains(cap.requests[0], "language=Japanese") {
		t.Fatalf("retranscribe sent %v, want language=Japanese", cap.requests)
	}

	// Requeueing from prepare also updates language when transcribe is not imported.
	if _, err := UpdateSettings(func(s *Settings) { s.Language = "auto" }); err != nil {
		t.Fatal(err)
	}
	if err := Requeue(id, "prepare"); err != nil {
		t.Fatal(err)
	}
	if got := GetRec(id).Language; got != "auto" {
		t.Fatalf("Requeue(prepare) language = %q, want auto", got)
	}

	// Notes language stays tied to UI language, independent of recognition language.
	oldLang := i18n.Lang()
	defer i18n.Set(oldLang)
	i18n.Set(i18n.Hans)
	if got := writeIn(); !strings.Contains(got, "Simplified Chinese") {
		t.Fatalf("writeIn() in Hans = %q", got)
	}
	i18n.Set(i18n.En)
	if got := writeIn(); got != "English" {
		t.Fatalf("writeIn() in En = %q", got)
	}
}

func TestStreamOMLXRecognitionLanguages(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"auto", ""},
		{"Thai", "Thai"},
		{"粤语", "Cantonese"},
		{"fil", "Filipino"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			var got string
			var has bool
			a := previewEndpoint(t, websocket.Handler(func(ws *websocket.Conn) {
				_ = ws.SetDeadline(time.Now().Add(3 * time.Second))
				var s map[string]string
				if websocket.JSON.Receive(ws, &s) != nil {
					return
				}
				got, has = s["language"]
				_ = websocket.Message.Send(ws, `{"type":"ready"}`)
				var msg map[string]string
				_ = websocket.JSON.Receive(ws, &msg)
				_ = websocket.Message.Send(ws, `{"type":"transcript.done","text":""}`)
			}))
			frames := make(chan []byte)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			err := StreamOMLX(ctx, a, tc.in, frames, func() { close(frames) }, func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			if has != (tc.want != "") || got != tc.want {
				t.Fatalf("StreamOMLX(%q): has=%v got=%q, want %q", tc.in, has, got, tc.want)
			}
		})
	}
}

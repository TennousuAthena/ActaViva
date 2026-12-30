package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestShortCloudASR(t *testing.T) {
	for _, tc := range []struct {
		provider, url, model string
		fields               []string
	}{
		{"ling", "https://api.ant-ling.com/v1/audio/transcriptions", "Ming-3.0-asr-tiny", []string{"response_format=json", "language=zh"}},
		{"zhipu", "https://open.bigmodel.cn/api/paas/v4/audio/transcriptions", "glm-asr-2512", []string{"stream=false"}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			a := ASRSettings{Provider: tc.provider, APIKey: "fixture"}
			if ASREndpoint(a) != tc.url || ASRModel(a) != tc.model || ASRLocal(a) || LocalPreview(a) {
				t.Fatal("wrong preset or live audio enabled")
			}
			f := &fakeASR{answer: func(int, asrRequest) (int, string) { return 200, `{"text":"a complete sentence."}` }}
			a.BaseURL = f.start(t) + "/v1"
			list, err := ListASRModels(t.Context(), ProviderOf(a.Provider), "", a.APIKey)
			if err == nil || len(list.ASR) != 0 || ProviderOf(a.Provider).ManualASR != tc.model {
				t.Fatal(list, err)
			}
			pcm := pcmOf([2]float64{1, 87})
			path := writeWAV(t, pcm)
			transcript, err := RecognizeService(t.Context(), a, path, "Chinese", false, nil)
			if err != nil || f.failure != nil || transcript.Chunks != 3 || len(f.requests) != 3 || strings.HasPrefix(transcript.Engine, "oMLX") {
				t.Fatal(err, f.failure, transcript.Chunks)
			}
			var all []byte
			for _, r := range f.requests {
				if r.samples() > 30*16000 || r.Auth != "Bearer fixture" || !slices.Equal(r.Fields, append([]string{"model=" + tc.model}, tc.fields...)) {
					t.Fatal(r.samples(), r.Fields)
				}
				all = append(all, r.WAV[44:]...)
			}
			if !bytes.Equal(all, pcm) {
				t.Fatal("lost audio or repeated a boundary")
			}
			// Long repetitive recognition triggers retries with a little added silence.
			f.answer = func(int, asrRequest) (int, string) { return 200, `{"text":"` + strings.Repeat("错", 310) + `"}` }
			if _, err := RecognizeService(t.Context(), a, writeWAV(t, pcmOf([2]float64{1, 29})), "auto", false, nil); err != nil {
				t.Fatal(err)
			}
			if len(f.requests) <= 4 {
				t.Fatal("expected a repetition retry")
			}
			for _, r := range f.requests[3:] {
				if r.samples() > 30*16000 {
					t.Fatal("retry too long")
				}
			}
		})
	}
}

func TestQwenASR(t *testing.T) {
	a := ASRSettings{Provider: "qwen", APIKey: "fixture"}
	if ASREndpoint(a) != "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions" || LocalPreview(a) {
		t.Fatal("incorrect route")
	}
	audio := pcmOf([2]float64{1, 2})
	wav := writeWAV(t, audio)
	for _, tc := range []struct {
		lang, code, reply string
		fail              bool
	}{
		{"Cantonese", "yue", `{"choices":[{"message":{"content":"a test"},"finish_reason":"stop"}]}`, false},
		{"auto", "", `{"choices":[{"message":{"content":"a test"}}]}`, false},
		{"English", "en", `{"choices":[{"message":{"content":"partial"},"finish_reason":"length"}]}`, true},
		{"auto", "", `{"choices":[]}`, true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("unexpected request")
			}
			var q struct {
				Model    string
				Stream   bool
				Options  map[string]any `json:"asr_options"`
				Messages []struct {
					Role    string
					Content []struct {
						Type  string
						Input struct{ Data string } `json:"input_audio"`
					}
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&q); err != nil || len(q.Messages) != 1 || len(q.Messages[0].Content) != 1 {
				t.Error("invalid input_audio")
				return
			}
			code, ok := q.Options["language"]
			if (tc.code != "") != ok || (ok && code != tc.code) {
				t.Error("unexpected language", code)
			}
			c := q.Messages[0].Content[0]
			data, ok := strings.CutPrefix(c.Input.Data, "data:audio/wav;base64,")
			raw, err := base64.StdEncoding.DecodeString(data)
			if q.Model != "qwen3-asr-flash" || q.Stream || q.Messages[0].Role != "user" || c.Type != "input_audio" || !ok || err != nil || len(raw) < 44 || !bytes.Equal(raw[44:], audio) {
				t.Error("incorrect audio payload")
			}
			io.WriteString(w, tc.reply)
		}))
		a.BaseURL = server.URL + "/v1/chat/completions"
		result, err := primaryTranscript(once(t.Context()), a, wav, tc.lang, nil)
		server.Close()
		if (err != nil) != tc.fail || (!tc.fail && (len(result.Segments) != 1 || result.Segments[0].Text != "a test")) {
			t.Fatal(tc.lang, err, result.Segments)
		}
	}
}

func TestElevenLabsASR(t *testing.T) {
	a := ASRSettings{Provider: "elevenlabs", APIKey: "fixture"}
	if ASREndpoint(a) != "https://api.elevenlabs.io/v1/speech-to-text" || ASRModel(a) != "scribe_v3" || ASRLocal(a) || LocalPreview(a) {
		t.Fatal("wrong Scribe route or live audio enabled")
	}
	pcm := pcmOf([2]float64{1, 3})
	wav := writeWAV(t, pcm)
	for _, tc := range []struct{ model, lang, code string }{{"scribe_v3", "auto", ""}, {"scribe_v2", "English", "en"}, {"scribe_v3", "Cantonese", "yue"}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" && r.URL.Path == "/v1/models" {
				if r.Header.Get("xi-api-key") != "fixture" || r.Header.Get("Authorization") != "" {
					t.Error("wrong catalog credentials")
				}
				io.WriteString(w, `[{"model_id":"scribe_v2"},{"model_id":"scribe_v2_realtime"},{"model_id":"scribe_v3"}]`)
				return
			}
			if r.Method != "POST" || r.URL.Path != "/v1/speech-to-text" || r.Header.Get("xi-api-key") != "fixture" || r.Header.Get("Authorization") != "" {
				t.Error("unexpected Scribe route or headers")
			}
			file, h, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || h.Header.Get("Content-Type") != "audio/wav" || len(data) < 44 || !bytes.Equal(data[44:], pcm) {
				t.Error("incorrect Scribe WAV")
			}
			if r.FormValue("model_id") != tc.model || r.FormValue("timestamps_granularity") != "word" || r.FormValue("tag_audio_events") != "false" || r.FormValue("model") != "" ||
				r.FormValue("language_code") != tc.code || (r.MultipartForm.Value["language_code"] == nil) != (tc.code == "") {
				t.Error("incorrect Scribe form", r.MultipartForm.Value)
			}
			io.WriteString(w, `{"text":"See you. Bye!","words":[{"type":"word","text":"See","start":0.1,"end":0.4},{"type":"spacing","text":" "},{"type":"word","text":"you.","start":0.5,"end":1.2},{"text":"Bye!","start":1.3,"end":2.1}]}`)
		}))
		a.Model, a.BaseURL = tc.model, server.URL+"/v1"
		list, err := ListASRModels(t.Context(), ProviderOf(a.Provider), a.BaseURL, a.APIKey)
		if err != nil || len(list.ASR) != 2 || list.ASR[0].ID != "scribe_v3" || list.ASR[1].ID != "scribe_v2" {
			server.Close()
			t.Fatal(list, err)
		}
		got, err := primaryTranscript(once(t.Context()), a, wav, tc.lang, nil)
		server.Close()
		if err != nil || got.Model != tc.model || !slices.Equal(got.Segments, []Segment{{0.1, 1.2, "See you."}, {1.3, 2.1, "Bye!"}}) {
			t.Fatal(err, got)
		}
	}
}

func TestScribeAlignment(t *testing.T) {
	got, err := parseScribe([]byte(`{"text":"你好。再见！","words":[{"text":"你","start":0,"end":0.2},{"text":"好。","start":0.3,"end":0.7},{"text":"再见！","start":0.9,"end":1.5}]}`))
	if err != nil || !slices.Equal(got.segments, []Segment{{0, .7, "你好。"}, {.9, 1.5, "再见！"}}) {
		t.Fatal(got, err)
	}
	for _, words := range []string{
		`null`, `[{"text":"a b c","start":"?","end":1}]`, `[{"text":"a b c","end":1}]`,
		`[{"text":"a","start":0,"end":1}]`, `[{"text":"mismatch","start":0,"end":1}]`,
		`[{"text":"a","start":0,"end":1},{"text":"b","start":2,"end":3},{"text":"c","start":1,"end":2}]`,
	} {
		got, err := parseScribe([]byte(`{"text":"a b c","words":` + words + `}`))
		if err != nil || got.text != "a b c" || len(got.segments) != 0 {
			t.Fatal(words, got, err)
		}
	}
	if _, err := parseScribe([]byte(`{"words":[]}`)); err == nil {
		t.Fatal("missing transcript accepted")
	}
}

func TestASRApprovalScope(t *testing.T) {
	a := ASRSettings{Provider: "ling", Model: "Ming-3.0-asr-tiny"}
	n := a.Notice()
	if n.Scope == "" || n.Accepted("") != "" {
		t.Fatal("unconfirmed")
	}
	a.Consent = n.Scope
	a.APIKey = "new"
	a.DisableSystem = true
	a.BaseURL = ProviderOf("ling").BaseURL + "/"
	if a.Notice().Accepted(a.Consent) == "" {
		t.Fatal("same destination needs another approval")
	}
	for _, changed := range []ASRSettings{{Provider: "ling", Model: "different"}, {Provider: "ling", BaseURL: "https://other.invalid"}, {Provider: "custom", BaseURL: a.BaseURL, Model: a.Model}} {
		if changed.Notice().Accepted(a.Consent) != "" {
			t.Fatal("reused approval across scopes")
		}
	}
}

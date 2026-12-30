package core

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func modelIDs(list []ModelInfo) []string {
	var ids []string
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	return ids
}

func TestServiceCatalogs(t *testing.T) {
	for _, tc := range []struct {
		provider, body string
		chat, asr      []string
	}{
		{"openai", `{"data":[{"id":"gpt-live-transcribe"},{"id":"custom-transcribe-2027-01-01"},{"id":"gpt-transcribe"},{"id":"new-chat"}],"has_more":false}`, []string{"new-chat"}, []string{"gpt-transcribe", "custom-transcribe-2027-01-01"}},
		{"anthropic", `{"data":[{"type":"model","id":"new-claude","display_name":"Example"}],"has_more":false}`, []string{"new-claude"}, nil},
		{"gemini", `{"data":[{"id":"models/new-gemini"}]}`, []string{"new-gemini"}, nil},
		{"deepseek", `{"object":"list","data":[{"id":"chat-future","object":"model"}]}`, []string{"chat-future"}, nil},
		{"siliconflow", `{"data":[{"id":"company/unfamiliar"}],"object":"list"}`, nil, []string{"company/unfamiliar"}},
		{"groq", `{"data":[{"id":"future-whisper","active":true},{"id":"retired-whisper","active":false}]}`, nil, []string{"future-whisper"}},
		{"mistral", `{"data":[{"id":"voice-new","capabilities":{"audio_transcription":true}},{"id":"voxtral-example","audio_transcription_capabilities":{"modes":["realtime"]}},{"id":"mixed","audio_transcription_capabilities":{"modes":["offline","realtime"]}}]}`, nil, []string{"mixed", "voice-new"}},
		{"elevenlabs", `[{"model_id":"scribe_v8","name":"Scribe"},{"model_id":"scribe_v8_realtime"},{"model_id":"eleven_voice","can_do_text_to_speech":true}]`, nil, []string{"scribe_v8"}},
		{"custom", `{"data":[{"id":"generic-stt"},{"id":"live-asr"},{"id":"generic-stt"},{"id":"models/future-chat"}]}`, []string{"models/future-chat"}, []string{"generic-stt"}},
		{"omlx", `{"data":[{"id":"unfamiliar","model_type":"audio_stt"}]}`, nil, []string{"unfamiliar"}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/v1/models" {
					t.Error(r.Method, r.URL.Path)
				}
				if tc.provider == "siliconflow" && r.URL.Query().Get("sub_type") != "speech-to-text" {
					t.Error("missing speech filter")
				}
				switch tc.provider {
				case "anthropic":
					if r.Header.Get("x-api-key") != "example" || r.Header.Get("anthropic-version") == "" || r.Header.Get("Authorization") != "" {
						t.Error("wrong Anthropic credentials")
					}
				case "elevenlabs":
					if r.Header.Get("xi-api-key") != "example" || r.Header.Get("Authorization") != "" {
						t.Error("wrong ElevenLabs credentials")
					}
				default:
					if r.Header.Get("Authorization") != "Bearer example" {
						t.Error("missing credentials")
					}
				}
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			list := ListModels
			if tc.asr != nil {
				list = ListASRModels
			}
			got, err := list(t.Context(), ProviderOf(tc.provider), server.URL+"/v1", "example")
			if err != nil || !slices.Equal(modelIDs(got.Chat), tc.chat) || !slices.Equal(modelIDs(got.ASR), tc.asr) {
				t.Fatalf("unexpected catalog: %+v %v", got, err)
			}
		})
	}
}

func TestQwenSpeechCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/models" || q.Get("capabilities") != "ASR" || r.Header.Get("Authorization") != "Bearer example" {
			t.Error(r.URL)
		}
		switch q.Get("page_no") {
		case "1":
			io.WriteString(w, `{"success":true,"output":{"total":4,"page_no":1,"models":[{"model":"future","name":"New","capabilities":["ASR"]},{"model":"future-asr-realtime","capabilities":["Realtime-ASR"]}]}}`)
		case "2":
			io.WriteString(w, `{"success":true,"output":{"total":4,"page_no":2,"models":[{"model":"future-asr-filetrans","capabilities":["ASR"]},{"model":"new-asr","capabilities":["ASR"]}]}}`)
		default:
			t.Error("unexpected page")
		}
	}))
	defer server.Close()
	got, err := ListASRModels(t.Context(), ProviderOf("qwen"), server.URL+"/compatible-mode/v1", "example")
	if err != nil || !slices.Equal(modelIDs(got.ASR), []string{"future", "new-asr"}) || got.ASR[0].Label != "New" {
		t.Fatal(got, err)
	}
}

func TestCatalogPages(t *testing.T) {
	for provider, cursor := range map[string]string{"openai": "after", "anthropic": "after_id"} {
		t.Run(provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get(cursor) == "first/item" {
					io.WriteString(w, `{"data":[{"id":"next"}],"has_more":false}`)
					return
				}
				io.WriteString(w, `{"data":[{"id":"first/item"}],"has_more":true,"last_id":"first/item"}`)
			}))
			defer server.Close()
			got, err := ListModels(t.Context(), ProviderOf(provider), server.URL+"/v1", "example")
			if err != nil || !slices.Equal(modelIDs(got.Chat), []string{"first/item", "next"}) {
				t.Fatal(got, err)
			}
		})
	}
}

func TestCatalogErrorsNeverOfferGuesses(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"no key", 0, "", "请填写 API Key"},
		{"unauthorized", 401, "", "API Key 无效"},
		{"missing", 404, "", "未提供模型列表"},
		{"invalid", 200, `{"error":"not a list"}`, "返回内容不是模型列表"},
		{"empty", 200, `{"data":[]}`, "模型列表为空"},
		{"streaming only", 200, `{"data":[{"id":"new-asr-realtime"},{"id":"gpt-live-transcribe"},{"id":"speech-to-text-streaming"},{"id":"fast-asr","model_type":"realtime_asr"}]}`, "未找到文件转写模型"},
		{"timeout", 200, "", "获取模型列表超时"},
		{"repeated cursor", 200, `{"data":[{"id":"whisper-new"}],"has_more":true,"last_id":"same"}`, "返回内容不是模型列表"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 0 {
					t.Error("request without key")
					return
				}
				if tc.name == "timeout" {
					<-r.Context().Done()
					return
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			ctx := t.Context()
			key := "example"
			if tc.name == "no key" {
				key = ""
			}
			if tc.name == "timeout" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancel()
			}
			got, err := ListASRModels(ctx, ProviderOf("openai"), server.URL+"/v1", key)
			if !errors.Is(err, i18n.Error(tc.want)) || len(got.Chat)+len(got.ASR) != 0 {
				t.Fatal(got, err)
			}
		})
	}
}

func TestLegacyModelChoices(t *testing.T) {
	for id, model := range map[string]string{"groq": "whisper-large-v3-turbo", "openai": "gpt-4o-transcribe", "elevenlabs": "scribe_v3", "qwen": "qwen3-asr-flash", "ling": "Ming-3.0-asr-tiny", "zhipu": "glm-asr-2512", "mistral": "voxtral-mini-latest", "siliconflow": "FunAudioLLM/SenseVoiceSmall", "custom": "whisper-1"} {
		a := ASRSettings{Provider: id}
		explicit := ASRSettings{Provider: id, Model: model}
		if ASRModel(a) != model || a.Notice().Scope != explicit.Notice().Scope {
			t.Error("old default changed", id)
		}
	}
	f := newFakeLLM(t, 200, "")
	a := ASRSettings{Provider: "openai", Model: "private-asr", BaseURL: f.URL + "/v1", APIKey: "example"}
	a.Consent = a.Notice().Scope
	got, err := ListASRModels(t.Context(), ProviderOf(a.Provider), a.BaseURL, a.APIKey)
	if err == nil || len(got.ASR) != 0 || ASRModel(a) != "private-asr" || a.Notice().Accepted(a.Consent) == "" {
		t.Fatal(got, err)
	}
	b, _ := json.Marshal(Providers())
	if strings.Contains(string(b), `"models":`) || strings.Contains(string(b), `"asr_models":`) {
		t.Fatal("ranking hints leaked into preset choices")
	}
}

func TestModelListExceptions(t *testing.T) {
	for _, id := range []string{"ling", "zhipu"} {
		p := ProviderOf(id)
		list, err := ListASRModels(t.Context(), p, "", "")
		if p.ManualASR == "" || !errors.Is(err, i18n.Error("此服务未提供模型列表")) || len(list.ASR) != 0 {
			t.Fatal(id, list, err)
		}
	}
	for id, want := range map[string][]string{"claude-cli": {"sonnet", "opus", "haiku"}, "whispercpp": {"whisper-1"}, "builtin": {"0.6B", "1.7B-4bit"}} {
		list, err := ListModels(t.Context(), ProviderOf(id), "", "")
		if err != nil || !slices.Equal(append(modelIDs(list.Chat), modelIDs(list.ASR)...), want) {
			t.Fatal(id, list, err)
		}
	}
	for _, id := range []string{"openai", "anthropic", "deepseek", "gemini"} {
		list, err := ListModels(t.Context(), ProviderOf(id), "", "")
		if !errors.Is(err, i18n.Error("请填写 API Key")) || len(list.Chat) != 0 || len(list.ASR) != 0 {
			t.Fatal(id, list, err)
		}
	}
}

// Follow a newly discovered ID all the way to a file transcription. The
// catalog and audio endpoints need not share a path or request format.
func TestCatalogToTranscription(t *testing.T) {
	asrTestSetup(t, "")
	wav := writeWAV(t, pcmOf([2]float64{1, 3}))
	for _, tc := range []struct{ provider, base, catalog, body, endpoint, model, field string }{
		{"openai", "/v1", "/v1/models", `{"data":[{"id":"gpt-transcribe"}]}`, "/v1/audio/transcriptions", "gpt-transcribe", "languages[]"},
		{"siliconflow", "/v1", "/v1/models", `{"data":[{"id":"vendor/new-speech"}]}`, "/v1/audio/transcriptions", "vendor/new-speech", ""},
		{"elevenlabs", "/v1", "/v1/models", `[{"model_id":"scribe_v9"}]`, "/v1/speech-to-text", "scribe_v9", "language_code"},
		{"qwen", "/compatible-mode/v1", "/api/v1/models", `{"success":true,"output":{"total":1,"page_no":1,"models":[{"model":"qwen4-asr-flash","capabilities":["ASR"]}]}}`, "/compatible-mode/v1/chat/completions", "qwen4-asr-flash", "language"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.provider == "elevenlabs" {
					if r.Header.Get("xi-api-key") != "example" || r.Header.Get("Authorization") != "" {
						t.Error("wrong speech credentials")
					}
				} else if r.Header.Get("Authorization") != "Bearer example" {
					t.Error("missing credentials")
				}
				if r.Method == "GET" && r.URL.Path == tc.catalog {
					io.WriteString(w, tc.body)
					return
				}
				if r.Method != "POST" || r.URL.Path != tc.endpoint {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					w.WriteHeader(404)
					return
				}
				if tc.provider == "qwen" {
					var req struct {
						Model   string
						Options map[string]any `json:"asr_options"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != tc.model || req.Options[tc.field] != "yue" {
						t.Errorf("unexpected options: %+v, %v", req, err)
					}
					io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
					return
				}
				model := "model"
				if tc.provider == "elevenlabs" {
					model = "model_id"
				}
				if r.FormValue(model) != tc.model {
					t.Error("wrong model")
				}
				for _, field := range []string{"language", "languages[]", "language_code"} {
					want := ""
					if field == tc.field {
						want = "yue"
					}
					if r.FormValue(field) != want {
						t.Errorf("unexpected %s: %q", field, r.FormValue(field))
					}
				}
				io.WriteString(w, `{"text":"ok"}`)
			}))
			defer srv.Close()
			a := ASRSettings{Provider: tc.provider, BaseURL: srv.URL + tc.base, APIKey: "example"}
			list, err := ListASRModels(t.Context(), ProviderOf(a.Provider), a.BaseURL, a.APIKey)
			if err != nil || len(list.ASR) != 1 {
				t.Fatalf("catalog: %+v, %v", list, err)
			}
			a.Model = list.ASR[0].ID
			transcript, err := RecognizeService(t.Context(), a, wav, "Cantonese", false, nil)
			if err != nil || transcript.Model != tc.model || len(transcript.Segments) == 0 {
				t.Fatalf("transcription: %+v, %v", transcript, err)
			}
		})
	}
}

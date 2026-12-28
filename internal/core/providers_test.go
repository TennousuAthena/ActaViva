package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestGuessKeyByShape(t *testing.T) {
	hex32 := strings.Repeat("ab12", 8)
	cases := map[string][]string{
		"sk-ant-api03-" + strings.Repeat("x", 20): {"anthropic"},
		"sk-or-v1-" + hex32:                       {"openrouter"},
		"gsk_" + strings.Repeat("A", 40):          {"groq"},
		"xai-" + strings.Repeat("b", 40):          {"xai"},
		"AIza" + strings.Repeat("c", 35):          {"gemini"},
		"sk-proj-" + strings.Repeat("d", 40):      {"openai"},
		"sk-" + hex32:                             {"deepseek", "qwen"},
		"sk-" + strings.Repeat("q", 48):           {"moonshot", "siliconflow"},
		hex32 + ".AbCdEfGh12345678":               {"zhipu"},
		"0f8fad5b-d9cb-469f-a165-70867728950e":    {"doubao"},
		"nonsense":                                {},
	}
	for key, want := range cases {
		if got := GuessKey(key); !reflect.DeepEqual(got, want) {
			t.Errorf("GuessKey(%.12s…) = %v, want %v", key, got, want)
		}
	}
}

func TestGuessURL(t *testing.T) {
	cases := map[string]string{
		"https://api.deepseek.com/v1":                       "deepseek",
		"https://api.deepseek.com:443":                      "deepseek",
		"http://127.0.0.1:11434/v1":                         "ollama",
		"http://localhost:3425/v1":                          "magpie",
		"https://dashscope.aliyuncs.com/compatible-mode/v1": "qwen",
		"https://example.com/v1":                            "",
		"not a url":                                         "",
	}
	for u, want := range cases {
		if got := GuessURL(u); got != want {
			t.Errorf("GuessURL(%q) = %q, want %q", u, got, want)
		}
	}
	if !IsLocalURL("http://127.0.0.1:8080") || !IsLocalURL("http://localhost:9000/v1") || IsLocalURL("https://api.openai.com/v1") {
		t.Error("IsLocalURL told local and cloud apart wrongly")
	}
}

func TestClassifyModels(t *testing.T) {
	data := []map[string]any{
		{"id": "Qwen3-ASR-1.7B-8bit", "model_type": "audio_stt"},
		{"id": "PaddleOCR-VL-1.8-bf16", "model_type": "vlm"},
		{"id": "qwen3:8b"},
		{"id": "text-embedding-3-small"},
		{"id": "whisper-large-v3-turbo"},
		{"id": "deepseek-chat", "display_name": "DeepSeek Chat"},
		{"id": "deepseek-reasoner"},
	}
	got := classify(ProviderOf("deepseek"), data)
	var chat, asr []string
	for _, m := range got.Chat {
		chat = append(chat, m.ID)
	}
	for _, m := range got.ASR {
		asr = append(asr, m.ID)
	}
	if want := []string{"deepseek-chat", "deepseek-reasoner", "qwen3:8b"}; !reflect.DeepEqual(chat, want) {
		t.Errorf("chat = %v, want %v (suggested first, no OCR or embeddings)", chat, want)
	}
	if want := []string{"Qwen3-ASR-1.7B-8bit", "whisper-large-v3-turbo"}; !reflect.DeepEqual(asr, want) {
		t.Errorf("asr = %v, want %v", asr, want)
	}
	if got.Chat[0].Label != "DeepSeek Chat" {
		t.Errorf("label = %q", got.Chat[0].Label)
	}
}

func TestASREndpoints(t *testing.T) {
	cases := []struct {
		a     ASRSettings
		want  string
		local bool
	}{
		{ASRSettings{Provider: "omlx", BaseURL: defaultASRBase}, "http://127.0.0.1:8000/v1/audio/transcriptions", true},
		{ASRSettings{Provider: "groq"}, "https://api.groq.com/openai/v1/audio/transcriptions", false},
		{ASRSettings{Provider: "whispercpp"}, "http://127.0.0.1:8080/inference", true},
		{ASRSettings{Provider: "custom", BaseURL: "http://127.0.0.1:9000/v1/audio/transcriptions"}, "http://127.0.0.1:9000/v1/audio/transcriptions", true},
		{ASRSettings{Provider: "custom", BaseURL: "https://asr.example.com/v1"}, "https://asr.example.com/v1/audio/transcriptions", false},
	}
	for _, c := range cases {
		if got := ASREndpoint(c.a); got != c.want {
			t.Errorf("ASREndpoint(%+v) = %q, want %q", c.a, got, c.want)
		}
		if got := ASRLocal(c.a); got != c.local {
			t.Errorf("ASRLocal(%+v) = %v", c.a, got)
		}
	}
	if m := ASRModel(ASRSettings{Provider: "groq"}); m != "whisper-large-v3-turbo" {
		t.Errorf("default Groq model = %q", m)
	}
}

func TestDropRefused(t *testing.T) {
	body := map[string]any{"model": "m", "response_format": 1, "reasoning_effort": "low"}
	if !dropRefused(body, `{"error":"Unrecognized request argument supplied: reasoning_effort"}`) || body["reasoning_effort"] != nil || body["response_format"] == nil {
		t.Errorf("should drop only the named field: %v", body)
	}
	if !dropRefused(body, `{"error":"invalid params"}`) || len(body) != 1 {
		t.Errorf("an unnamed refusal drops every optional field: %v", body)
	}
	if dropRefused(body, "bad") {
		t.Error("nothing is left to drop")
	}
}

func TestTagsAndLooks(t *testing.T) {
	got := cleanTags([]string{" #组会 ", "组会", "", "一个非常非常非常长的标签名字啊"})
	if want := []string{"组会", "一个非常非常非常长的标签"}; !reflect.DeepEqual(got, want) {
		t.Errorf("cleanTags = %v, want %v", got, want)
	}
	if k := withLook(KindDef{ID: "meeting", Base: "meeting"}); k.Icon != "users" || k.Color != "blue" {
		t.Errorf("meeting look = %s/%s", k.Icon, k.Color)
	}
	k := withLook(KindDef{ID: "k12ab34", Base: "lecture"})
	if k.Icon != "teacher" || k.Color == "" || k.Color == "gray" || k.Color != withLook(KindDef{ID: "k12ab34", Base: "lecture"}).Color {
		t.Errorf("a new kind takes its template's icon and a steady color: %+v", k)
	}
}

// Whatever leaves this computer says so, a program here that passes it on
// included.
func TestReach(t *testing.T) {
	for _, c := range []struct{ provider, base, model, where, host string }{
		{"builtin", "", "0.6B", "here", ""},
		{"omlx", "", "", "here", ""},
		{"omlx", "http://localhost:8000/v1", "", "here", ""},
		{"omlx", "http://[::1]:8000/v1", "", "here", ""},
		{"omlx", "http://192.168.1.5:8000/v1", "", "device", "192.168.1.5"},
		{"ollama", "http://mini.local:11434/v1", "qwen3", "device", "mini.local"},
		{"ollama", "http://100.101.1.2:11434/v1", "qwen3", "device", "100.101.1.2"},
		{"ollama", "", "qwen3:8b", "here", ""},
		{"ollama", "", "gpt-oss:120b-cloud", "relay", "Ollama"},
		{"magpie", "", "auto", "relay", "magpie"},
		{"custom", "http://127.0.0.1:3425/v1", "auto", "relay", "magpie"},
		{"custom", "http://[::1]:3425/v1", "auto", "relay", "magpie"},
		{"custom", "http://LOCALHOST:11434/v1", "example-cloud", "relay", "Ollama"},
		{"custom", "http://user@example.org/v1", "test", "invalid", ""},
		{"custom", "http://example.org?token=example", "test", "invalid", ""},
		{"custom", "http://", "test", "invalid", ""},
		{"omlx", "http://localhost:5999/v1", "auto", "here", "localhost:5999"},
		{"claude-cli", "", "sonnet", "relay", "Anthropic"},
		{"deepseek", "", "", "cloud", "api.deepseek.com"},
		{"custom", "https://example.com/v1", "", "cloud", "example.com"},
		{"custom", "http://127.0.0.1.example.com/v1", "", "cloud", "127.0.0.1.example.com"},
		{"custom", "", "", "here", ""},
		{"custom", "http://127.0.0.1:4000/v1", "", "here", "127.0.0.1:4000"},
	} {
		if r := ReachOf(ProviderOf(c.provider), c.base, c.model); r.Where != c.where || r.Host != c.host {
			t.Errorf("%s at %q with %q goes %+v, not %s %s", c.provider, c.base, c.model, r, c.where, c.host)
		}
	}
	if !ReachOf(ProviderOf("custom"), "http://example.com/v1", "").Plain || ReachOf(ProviderOf("openai"), "", "").Plain {
		t.Error("a plain connection isn't told from an encrypted one")
	}
	if !ReachOf(ProviderOf("omlx"), "http://192.168.1.5:8000/v1", "").Plain || ReachOf(ProviderOf("omlx"), "http://100.101.1.2:8000/v1", "").Plain {
		t.Error("a virtual network encrypts by itself, a local one doesn't")
	}
}

func TestTextPrivacy(t *testing.T) {
	s := Settings{LLMs: []LLMService{
		{ID: "a", Provider: "omlx", Model: "example"},
		{ID: "b", Provider: "magpie", Model: "auto"},
		{ID: "c", Provider: "custom", BaseURL: "http://example.org/v1", Model: "chat"},
	}, LLMUses: map[string]string{UseAsk: "b", UseInsight: "c"}}
	if p := s.TextPrivacy(UseNotes); !p.Local || p.Warning != "" {
		t.Fatal("unused service affects notes", p)
	}
	if p := s.TextPrivacy(UseAsk); p.Local || p.Warning != "" || !strings.Contains(p.Text, "magpie") {
		t.Fatal("ordinary relay should be informational", p)
	}
	if p := s.TextPrivacy(UseInsight); p.Local || p.Warning == "" || !strings.Contains(p.Text, "example.org") {
		t.Fatal("insecure transfer needs a separate warning", p)
	}
	s.LLMBackup = true
	if p := s.TextPrivacy(UseNotes); p.Local || p.Warning == "" || p.Text == "" {
		t.Fatal("remote backup missing", p)
	}
}

func TestModelPrivacy(t *testing.T) {
	local := LLMService{ID: "local", Provider: "ollama", Model: "example"}
	remote := LLMService{ID: "outside", Provider: "magpie", Model: "auto"}
	s := Settings{ASR: ASRSettings{Provider: "builtin"}}
	if p := s.ModelPrivacy(); p.Local || p.Text != "" {
		t.Fatal("no notes model yet", p)
	}
	s.LLMs = []LLMService{local, remote}
	if p := s.ModelPrivacy(); !p.Local || p.Text == "" {
		t.Fatal("unused service counted as an upload", p)
	}
	for _, use := range LLMUses {
		s.LLMUses = map[string]string{use: remote.ID}
		if p := s.ModelPrivacy(); p.Local || p.Text == "" {
			t.Errorf("missed remote %s: %v", use, p)
		}
	}
	s.LLMUses, s.LLMBackup = nil, true
	if p := s.ModelPrivacy(); p.Local || p.Text == "" {
		t.Fatal("backup can send text off-device", p)
	}
	s.LLMBackup = false
	for _, service := range []LLMService{
		{Provider: "ollama", Model: "example-cloud"},
		{Provider: "custom", Model: "example", BaseURL: "http://localhost:3765/v1"},
		{Provider: "custom", Model: "example", BaseURL: "https://example.org/v1"},
		{Provider: "claude-cli", Model: "sonnet"},
	} {
		s.LLMs = []LLMService{service}
		if p := s.ModelPrivacy(); p.Local || p.Text == "" {
			t.Errorf("unverified inference on %s: %v", service.Provider, p)
		}
	}
	s.LLMs = []LLMService{local}
	for _, audio := range []ASRSettings{
		{Provider: "omlx", BaseURL: "http://office.local:8000/v1"},
		{Provider: "custom", BaseURL: "http://127.0.0.1:8080/v1"},
		{Provider: "custom", BaseURL: "https://example.org/v1"},
	} {
		s.ASR = audio
		if p := s.ModelPrivacy(); p.Local || p.Text == "" {
			t.Errorf("audio sent to %s: %v", audio.BaseURL, p)
		}
	}
	s.ASR = ASRSettings{Provider: "custom", BaseURL: "http://localhost:4000/v1"}
	localOnly := s.ModelPrivacy()
	s.LLMs = []LLMService{remote}
	if mixed := s.ModelPrivacy(); mixed.Text == "" || mixed.Local || mixed == localOnly {
		t.Fatal("custom speech endpoint must not hide remote text processing", mixed)
	}
	s.LLMs = []LLMService{local}
	s.ASR = ASRSettings{DisableSystem: true}
	if s.ModelPrivacy().Local {
		t.Fatal("missing transcription described as active")
	}
}

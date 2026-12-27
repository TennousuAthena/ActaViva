package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeLLM answers as an OpenAI-compatible service and says what it was asked.
type fakeLLM struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	reply  string
	auth   []string
	bodies []map[string]any
}

func newFakeLLM(t *testing.T, status int, reply string) *fakeLLM {
	f := &fakeLLM{status: status, reply: reply}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		body := map[string]any{}
		_ = json.Unmarshal(raw, &body)
		f.auth, f.bodies = append(f.auth, r.Header.Get("Authorization")+r.Header.Get("x-api-key")), append(f.bodies, body)
		w.Header().Set("Content-Type", "application/json")
		if f.status != 200 {
			w.WriteHeader(f.status)
			_, _ = io.WriteString(w, `{"error":"no"}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/models") {
			if !strings.Contains(r.URL.Path, "/v1/") {
				w.WriteHeader(404)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"demo"}]}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/v1/messages") {
			_ = json.NewEncoder(w).Encode(map[string]any{"content": []any{map[string]string{"type": "text", "text": f.reply}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": f.reply}}}})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeLLM) asked() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.bodies) }

func services(vs ...LLMService) Settings {
	s := defaults()
	s.LLMs, s.LLMUses, s.Keys = vs, map[string]string{}, map[string]string{}
	return s
}

func custom(id, base, key string) LLMService {
	return LLMService{ID: id, Provider: "custom", BaseURL: base, APIKey: key, Model: id + "-model"}
}

// Settings with the one service of before keep it, as the default.
func TestGatherOldSettings(t *testing.T) {
	saved := Home
	t.Cleanup(func() { Home = saved })
	Home = t.TempDir()
	old := `{"llm": {"provider": "magpie", "backend": "openai", "base_url": "http://127.0.0.1:3425/v1", "model": "auto/x", "timeout": 300}}`
	if err := os.WriteFile(SettingsPath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := LoadSettings()
	if len(s.LLMs) != 1 || s.LLMs[0].Provider != "magpie" || s.LLMs[0].Model != "auto/x" || s.LLMs[0].Title() != "magpie" {
		t.Fatalf("%+v", s.LLMs)
	}
	if r := RouteFor(UseNotes); !r.Ready() || r.Label() != "auto/x" || r.Settings().BaseURL != "http://127.0.0.1:3425/v1" {
		t.Fatalf("%+v", r.Settings())
	}
	// Another put first is what an older version finds; none left is none.
	s, err := UpdateSettings(func(s *Settings) {
		s.PutService(custom("b", "http://b.example/v1", "kb"))
		s.SortServices([]string{"b", "main"})
	})
	if err != nil || s.LLMs[0].ID != "b" {
		t.Fatal(err, s.LLMs)
	}
	if l := LoadSettings().LLM; l.BaseURL != "http://b.example/v1" || l.APIKey != "kb" || l.Timeout != 300 {
		t.Fatalf("mirror %+v", l)
	}
	if _, err = UpdateSettings(func(s *Settings) { s.DropService("b"); s.DropService("main") }); err != nil {
		t.Fatal(err)
	}
	if s = LoadSettings(); len(s.LLMs) != 0 || RouteFor("").Ready() || s.LLM.APIKey != "" {
		t.Fatalf("still there: %+v", s.LLMs)
	}
}

// A use with its own service goes there and nowhere else, unless backup is on.
func TestRoutes(t *testing.T) {
	down, up := newFakeLLM(t, 401, ""), newFakeLLM(t, 200, "fine")
	s := services(custom("a", down.URL+"/v1", "ka"), custom("b", up.URL+"/v1", "kb"))
	ctx := context.Background()

	if _, err := Chat(ctx, s.route(UseNotes), "s", "u", ChatOptions{}); err == nil || up.asked() != 0 {
		t.Fatalf("without backup the text went on: %v, %d", err, up.asked())
	}
	s.LLMUses[UseAsk] = "b"
	r := s.route(UseAsk)
	if out, err := Chat(ctx, r, "s", "u", ChatOptions{}); err != nil || out != "fine" || r.Label() != "b-model" {
		t.Fatal(out, err)
	}
	s.LLMBackup = true
	r, before := s.route(UseNotes), down.asked()
	for range 2 { // the one that is down is asked once in a piece of work
		if out, err := Chat(ctx, r, "s", "u", ChatOptions{}); err != nil || out != "fine" {
			t.Fatal(out, err)
		}
	}
	if down.asked() != before+1 || r.Label() != "b-model" {
		t.Fatalf("asked %d more, label %s", down.asked()-before, r.Label())
	}
	// Each key goes to its own service only.
	for f, want := range map[*fakeLLM]string{down: "Bearer ka", up: "Bearer kb"} {
		for _, got := range f.auth {
			if got != want {
				t.Errorf("%q went to the service of %q", got, want)
			}
		}
	}
	// All down: the first one's reason.
	up.status = 402
	if _, err := Chat(ctx, s.route(UseNotes), "s", "u", ChatOptions{}); err == nil || err.Error() != tr("大模型的 API Key 无效") {
		t.Fatal(err)
	}
}

func TestKeyStaysWithItsAddress(t *testing.T) {
	s := services(custom("a", "https://a.example/v1", "ka"))
	s.Keys["openai"] = "ko"
	for _, c := range []struct {
		v    LLMService
		want string
	}{
		{custom("a", "https://a.example/v2", ""), "ka"},
		{custom("a", "http://a.example/v1", ""), ""},
		{custom("a", "https://a.example:9000/v1", ""), ""},
		{custom("a", "https://elsewhere.example/v1", ""), ""},
		{custom("", "https://a.example/v1", ""), ""},
		{LLMService{Provider: "openai", BaseURL: "https://api.openai.com/v1"}, "ko"},
		{LLMService{Provider: "openai", BaseURL: "https://proxy.example/v1"}, ""},
	} {
		if got := s.KeyFor(c.v); got != c.want {
			t.Errorf("%s: %q, not %q", c.v.BaseURL, got, c.want)
		}
	}
	s.LLMs = append(s.LLMs, LLMService{ID: "o", Provider: "openai", APIKey: "ko"})
	if k := s.KeyFor(LLMService{ID: "o", Provider: "deepseek"}); k != "" {
		t.Fatal("a preset key with no explicit base followed a provider change")
	}
	s.LLMUses[UseAsk] = "o"
	s.DropService("o")
	if s.Keys["openai"] != "" || s.LLMUses[UseAsk] != "" {
		t.Error("a removed service left its key or its use")
	}
}

func TestCustomServices(t *testing.T) {
	ctx, f := context.Background(), newFakeLLM(t, 200, "OK")
	// An address without /v1, or with the whole call, is found all the same.
	for _, given := range []string{f.URL, f.URL + "/v1/", f.URL + "/v1/chat/completions", strings.TrimPrefix(f.URL, "http://")} {
		if list, base, err := FindModels(ctx, ProviderOf("custom"), given, ""); err != nil || base != f.URL+"/v1" || len(list.Chat) != 1 {
			t.Errorf("%s: %s %v %v", given, base, list.Chat, err)
		}
	}
	v := custom("c", f.URL+"/anthropic", "kc")
	v.API = "anthropic"
	if _, reply, err := TestLLM(ctx, services(v).With(v)); err != nil || reply != "OK" {
		t.Fatal(reply, err)
	}
	if got := f.auth[len(f.auth)-1]; got != "kc" {
		t.Errorf("key as %q", got)
	}
	for v, want := range map[string]string{"https://api.moonshot.cn/v1": "Kimi", "https://llm.example.com/v1": "llm.example.com"} {
		if got := custom("x", v, "").Title(); got != want {
			t.Errorf("%s is called %q", v, got)
		}
	}
	if got := (LLMService{Provider: "openai"}).Title(); got != "GPT" {
		t.Errorf("OpenAI's is called %q", got)
	}
}

func TestLimitField(t *testing.T) {
	if limitField(LLMSettings{BaseURL: "https://api.openai.com/v1"}) != "max_completion_tokens" || limitField(LLMSettings{BaseURL: "http://127.0.0.1:8000/v1"}) != "max_tokens" {
		t.Error("the limit has the wrong name")
	}
	body := map[string]any{"max_tokens": 9, "reasoning_effort": "low"}
	if !dropRefused(body, "Unsupported parameter: 'max_tokens'. Use 'max_completion_tokens' instead.") || body["max_completion_tokens"] != 9 || body["reasoning_effort"] != "low" {
		t.Errorf("%v", body)
	}
}

func TestMainModels(t *testing.T) {
	list := func(id string, ids ...string) string {
		data := []map[string]any{}
		for i, m := range ids {
			data = append(data, map[string]any{"id": m, "created": float64(i)})
		}
		out := []string{}
		for _, m := range classify(ProviderOf(id), data).Chat {
			out = append(out, m.ID)
		}
		return strings.Join(out, " ")
	}
	if got := list("openai", "babbage-002", "gpt-3.5-turbo", "gpt-5", "gpt-5-2025-08-07", "gpt-6.2-sol", "gpt-7", "gpt-5-pro", "gpt-6.3-astra"); got != "gpt-6.2-sol gpt-6.3-astra gpt-7 gpt-5" {
		t.Errorf("openai: %s", got)
	}
	if got := list("gemini", "models/gemini-embedding-2", "models/gemini-4-carbon", "models/gemini-3.8-flash"); got != "gemini-3.8-flash gemini-4-carbon" {
		t.Errorf("gemini: %s", got)
	}
	main := []string{}
	for _, p := range providers {
		if p.Main {
			main = append(main, p.ChatTitle())
		}
	}
	if strings.Join(main, " ") != "GPT Claude Gemini DeepSeek" {
		t.Errorf("the four: %v", main)
	}
}

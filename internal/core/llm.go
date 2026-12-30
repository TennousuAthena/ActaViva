package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// LLMError is a failure of the AI service, worded for the user.
type LLMError struct{ Msg string }

func (e *LLMError) Error() string { return tr(e.Msg) }

// Preserve timeout information without changing the message or losing
// the service error used by ordinary chat routes.
type llmTimeout struct{ *LLMError }

func (e *llmTimeout) Unwrap() error { return e.LLMError }

// refused says in a few words why the AI service turned a request down; what it
// said goes to the log.
func refused(status int, body []byte) error {
	logf("llm: %d %s", status, truncate(string(body), 400))
	low := strings.ToLower(string(body))
	switch {
	case status == http.StatusGatewayTimeout:
		return &llmTimeout{&LLMError{tr("大模型暂时不可用")}}
	case status == http.StatusRequestTimeout:
		return &llmTimeout{&LLMError{tr("大模型拒绝了请求（%d）", status)}}
	case status == 401 || status == 403:
		return &LLMError{tr("大模型的 API Key 无效")}
	case status == 402 || strings.Contains(low, "quota") || strings.Contains(low, "balance") || strings.Contains(low, "余额"): // i18n:off
		return &LLMError{tr("大模型额度已用尽")}
	case status == 404:
		return &LLMError{tr("该服务未提供此模型")}
	case status == 413 || strings.Contains(low, "context") && (strings.Contains(low, "length") || strings.Contains(low, "too long") || strings.Contains(low, "maximum")):
		return &LLMError{tr("内容超出大模型的长度限制")}
	case status == 429:
		return &LLMError{tr("大模型繁忙，请稍后重试")}
	case status >= 500:
		return &LLMError{tr("大模型暂时不可用")}
	}
	return &LLMError{tr("大模型拒绝了请求（%d）", status)}
}

// unreachable says the AI service can't be reached; a service on this Mac is
// probably not running.
func unreachable(url string, err error) error {
	logf("llm: %s: %v", url, err)
	msg := tr("无法连接大模型，请检查网络")
	if IsLocalURL(url) {
		msg = tr("无法连接本机大模型，请确认已运行")
	}
	if os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
		return &llmTimeout{&LLMError{msg}}
	}
	return &LLMError{msg}
}

// A proxy may send headers before its model has started answering. A
// deadline while reading a live reply is not a malformed JSON response.
func readChatBody(resp *http.Response, live bool) ([]byte, error) {
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if live && resp.StatusCode < 400 && (os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded)) {
		return nil, err
	}
	return data, nil
}

// ErrNoLLM means no AI service is set up.
var ErrNoLLM = &LLMError{"未设置大模型"} // said in the language shown when it is read

var llmGate = make(chan struct{}, 4)
var thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// LLMConfigured tells whether notes and answers can be written.
func LLMConfigured(s LLMSettings) bool {
	if s.Backend == "claude-cli" {
		return hasClaude()
	}
	if s.Backend == "anthropic" && s.APIKey == "" {
		return false
	}
	return s.BaseURL != "" && s.Model != ""
}

// LLMProvider is the service the AI settings use, told from the address for
// settings saved before services had ids.
func LLMProvider(s LLMSettings) string {
	if s.Provider != "" {
		return s.Provider
	}
	if s.Backend == "claude-cli" {
		return "claude-cli"
	}
	if id := GuessURL(s.BaseURL); id != "" {
		return id
	}
	if strings.TrimSpace(s.BaseURL) == "" {
		return ""
	}
	return "custom"
}

// llmKey is the key the AI service takes; oMLX's comes from its own settings.
func llmKey(s LLMSettings) string {
	if s.APIKey == "" && (s.UseOMLXKey || LLMProvider(s) == "omlx") && ProviderOf("omlx").AtDefault(s.BaseURL) {
		return OMLXKey()
	}
	return s.APIKey
}

// LLMLabel names the model in notes and answers.
func LLMLabel(s LLMSettings) string {
	if s.Backend == "claude-cli" {
		m := s.ClaudeModel
		if m == "" {
			m = "default"
		}
		return "claude-cli/" + m
	}
	return s.Model
}

// ChatOptions tune one call.
type ChatOptions struct {
	JSON      bool
	Notes     bool // a note generation or merge, including parallel parts
	Live      bool // prefer a quick answer for the live map only
	MaxTokens int
	Effort    string
	Timeout   time.Duration
}

// roomToThink is what the four presets' models may think on top of their
// answer: their limit counts both.
const roomToThink = 8000

// chatWith asks one service.
func chatWith(ctx context.Context, s LLMSettings, system, user string, o ChatOptions) (string, error) {
	if o.MaxTokens == 0 {
		o.MaxTokens = 8000
	}
	if ProviderOf(s.Provider).Main {
		o.MaxTokens += roomToThink
	}
	if o.Timeout == 0 {
		o.Timeout = time.Duration(s.Timeout) * time.Second
		if o.Timeout <= 0 {
			o.Timeout = 300 * time.Second
		}
	}
	switch s.Backend {
	case "claude-cli":
		return chatClaude(ctx, s, system, user, o)
	case "anthropic":
		return chatAnthropic(ctx, s, system, user, o)
	}
	return chatOpenAI(ctx, s, system, user, o)
}

// optional are request fields some services refuse; a 400 drops them.
var optional = []string{"response_format", "reasoning_effort", "chat_template_kwargs", "thinking"}

// dropRefused removes the optional field a 400 names, or all of them when it
// names none. It tells whether anything is left to try.
func dropRefused(body map[string]any, reply string) bool {
	// A gateway to OpenAI's models may want the newer name.
	if n, ok := body["max_tokens"]; ok && strings.Contains(reply, "max_completion_tokens") {
		delete(body, "max_tokens")
		body["max_completion_tokens"] = n
		return true
	}
	for _, k := range optional {
		if _, ok := body[k]; ok && strings.Contains(reply, k) {
			delete(body, k)
			return true
		}
	}
	dropped := false
	for _, k := range optional {
		if _, ok := body[k]; ok {
			delete(body, k)
			dropped = true
		}
	}
	return dropped
}

// limitField is what the most a model may write is called. OpenAI's own
// models take only the newer name; other services may not know it.
func limitField(s LLMSettings) string {
	if hostOf(s.BaseURL) == "api.openai.com" {
		return "max_completion_tokens"
	}
	return "max_tokens"
}

func chatOpenAI(ctx context.Context, s LLMSettings, system, user string, o ChatOptions) (string, error) {
	body := map[string]any{
		"model":       s.Model,
		"messages":    []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}},
		limitField(s): o.MaxTokens,
	}
	if o.JSON && s.JSONMode {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	effort := o.Effort
	if effort == "" {
		effort = s.ReasoningEffort
	}
	if effort != "" {
		body["reasoning_effort"] = effort
	}
	if s.DisableThinking {
		body["chat_template_kwargs"] = map[string]bool{"enable_thinking": false}
	}
	if o.Live && (s.Provider == "deepseek" || s.Provider == "magpie" && strings.Contains(strings.ToLower(s.Model), "deepseek")) {
		body["thinking"] = map[string]string{"type": "disabled"}
		delete(body, "reasoning_effort")
	}
	key := llmKey(s)
	url := strings.TrimRight(s.BaseURL, "/") + "/chat/completions"
	var last error
	for attempt := 0; attempt < tries(ctx); attempt++ {
		raw, _ := json.Marshal(body)
		cctx, cancel := context.WithTimeout(ctx, o.Timeout)
		req, _ := http.NewRequestWithContext(cctx, http.MethodPost, url, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := serviceClient.Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			last = unreachable(url, err)
			waitRetry(ctx, attempt, 2*time.Second)
			continue
		}
		data, err := readChatBody(resp, o.Live)
		cancel()
		if err != nil {
			return "", unreachable(url, err)
		}
		switch {
		case resp.StatusCode == 429 || resp.StatusCode >= 500:
			last = refused(resp.StatusCode, data)
			waitRetry(ctx, attempt, 3*time.Second)
			continue
		case resp.StatusCode == 400 && dropRefused(body, string(data)):
			attempt-- // a refused field isn't a failed try; each one goes once
			continue
		case resp.StatusCode >= 400:
			return "", refused(resp.StatusCode, data)
		}
		var out struct {
			Choices []struct {
				Message struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(data, &out) != nil || len(out.Choices) == 0 {
			logf("llm: unreadable reply: %s", truncate(string(data), 300))
			return "", &LLMError{tr("大模型返回的内容无法解析")}
		}
		content := textOf(out.Choices[0].Message.Content)
		content = strings.TrimSpace(thinkRe.ReplaceAllString(content, ""))
		if content == "" {
			last = &LLMError{tr("大模型未返回内容")}
			continue
		}
		return content, nil
	}
	if last == nil {
		last = &LLMError{tr("大模型响应失败")}
	}
	return "", last
}

func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

var versioned = regexp.MustCompile(`/v\d+\w*$`)

// anthropicBase is the address up to the version. Services that speak
// Anthropic's way are given without it (https://api.deepseek.com/anthropic).
func anthropicBase(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if !versioned.MatchString(base) {
		base += "/v1"
	}
	return base
}

// chatAnthropic asks Claude through Anthropic's Messages API.
func chatAnthropic(ctx context.Context, s LLMSettings, system, user string, o ChatOptions) (string, error) {
	body := map[string]any{
		"model": s.Model, "max_tokens": o.MaxTokens, "system": system,
		"messages": []map[string]string{{"role": "user", "content": user}},
	}
	raw, _ := json.Marshal(body)
	url := anthropicBase(s.BaseURL) + "/messages"
	var last error
	for attempt := 0; attempt < tries(ctx); attempt++ {
		cctx, cancel := context.WithTimeout(ctx, o.Timeout)
		req, _ := http.NewRequestWithContext(cctx, http.MethodPost, url, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", s.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
		resp, err := serviceClient.Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			last = unreachable(url, err)
			waitRetry(ctx, attempt, 2*time.Second)
			continue
		}
		data, err := readChatBody(resp, o.Live)
		cancel()
		if err != nil {
			return "", unreachable(url, err)
		}
		switch {
		case resp.StatusCode == 429 || resp.StatusCode >= 500:
			last = refused(resp.StatusCode, data)
			waitRetry(ctx, attempt, 3*time.Second)
			continue
		case resp.StatusCode >= 400:
			return "", refused(resp.StatusCode, data)
		}
		var out struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(data, &out) != nil {
			logf("llm: unreadable reply: %s", truncate(string(data), 300))
			return "", &LLMError{tr("大模型返回的内容无法解析")}
		}
		var b strings.Builder
		for _, c := range out.Content {
			if c.Type == "text" {
				b.WriteString(c.Text)
			}
		}
		if text := strings.TrimSpace(b.String()); text != "" {
			return text, nil
		}
		last = &LLMError{tr("大模型未返回内容")}
	}
	if last == nil {
		last = &LLMError{tr("大模型响应失败")}
	}
	return "", last
}

func chatClaude(ctx context.Context, s LLMSettings, system, user string, o ChatOptions) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	argv := []string{"-p", "--output-format", "json", "--system-prompt", system, "--tools", ""}
	if s.ClaudeModel != "" {
		argv = append(argv, "--model", s.ClaudeModel)
	}
	cmd := exec.CommandContext(cctx, "claude", argv...)
	cmd.Stdin = strings.NewReader(user)
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CLAUDE_CODE_") && !strings.HasPrefix(kv, "CLAUDECODE=") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if cctx.Err() == context.DeadlineExceeded {
			return "", &llmTimeout{&LLMError{tr("Claude Code 超时")}}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		msg := stderr.String()
		if msg == "" {
			msg = stdout.String()
		}
		return "", &LLMError{tr("Claude Code 出错：%s", truncate(msg, 300))}
	}
	var out struct {
		Result string `json:"result"`
	}
	if json.Unmarshal(stdout.Bytes(), &out) == nil {
		return strings.TrimSpace(out.Result), nil
	}
	return strings.TrimSpace(stdout.String()), nil
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

var fenceStart = regexp.MustCompile("^```[a-zA-Z]*\n?")
var fenceEnd = regexp.MustCompile("\n?```$")

// ParseJSONObject finds the JSON object in a reply.
func ParseJSONObject(raw string) map[string]any {
	text := strings.TrimSpace(raw)
	if strings.HasPrefix(text, "```") {
		text = fenceEnd.ReplaceAllString(fenceStart.ReplaceAllString(text, ""), "")
	}
	a, b := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if a < 0 || b <= a {
		return nil
	}
	var v map[string]any
	if json.Unmarshal([]byte(text[a:b+1]), &v) != nil {
		return nil
	}
	return v
}

// ChatJSON asks for a JSON object and retries when the reply isn't one.
func ChatJSON(ctx context.Context, r *Route, system, user string, o ChatOptions) (map[string]any, error) {
	o.JSON = true
	for i := 0; i < 2; i++ {
		raw, err := Chat(ctx, r, system, user, o)
		if err != nil {
			return nil, err
		}
		if v := ParseJSONObject(raw); v != nil {
			return v, nil
		}
	}
	return nil, &LLMError{tr("大模型返回的内容无法解析")}
}

// TestLLM checks that the service answers.
func TestLLM(ctx context.Context, s LLMSettings) (float64, string, error) {
	if !LLMConfigured(s) {
		return 0, "", ErrNoLLM
	}
	start := time.Now()
	// Room enough for a model that thinks first.
	out, err := Chat(once(ctx), RouteTo(s), "Reply with exactly: OK", "ping", ChatOptions{MaxTokens: 1000, Effort: "low", Timeout: 60 * time.Second})
	if err != nil {
		return 0, "", err
	}
	return time.Since(start).Seconds(), truncate(out, 50), nil
}

// IsLLMError tells a failure of the AI service apart from others.
func IsLLMError(err error) bool {
	var e *LLMError
	return errors.As(err, &e)
}

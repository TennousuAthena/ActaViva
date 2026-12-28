package core

// Model services. The settings offer a list of them: apps on this Mac, cloud
// APIs and the Claude Code command. This file knows their addresses, finds
// the ones running here, lists a service's models, and tells which service a
// pasted key or address belongs to. Transcription and the AI share it.
//
// A key is only ever sent to the service the user picked: telling services
// apart goes by the key's shape, never by trying it on several.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Provider is a model service the settings offer.
type Provider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Where is local (an app on this Mac), cloud, cli or custom.
	Where string `json:"where"`
	// API is how to talk to it: openai (chat completions), anthropic (messages) or claude-cli.
	API     string `json:"api"`
	BaseURL string `json:"base_url"`
	KeyURL  string `json:"key_url,omitempty"`
	NeedKey bool   `json:"need_key"`
	// Relay is one on this computer that hands what it gets to others: a
	// gateway, or a command of a cloud service.
	Relay bool `json:"relay,omitempty"`
	// Main is one of the four the settings offer for notes and answers; any
	// other is set up as a custom one. The rest stay here for settings that
	// have them, for transcription, and to tell whose an address is.
	Main bool `json:"main,omitempty"`
	// ChatName is what its models are called, where that isn't the
	// company's name; Maker is the company.
	ChatName string `json:"chat_name,omitempty"`
	Maker    string `json:"maker,omitempty"`
	Chat     bool   `json:"chat"`
	ASR      bool   `json:"asr"`
	// Models and ASRModels are offered while the service's own list isn't in.
	Models    []string `json:"models,omitempty"`
	ASRModels []string `json:"asr_models,omitempty"`
	asrPath   string
	key       *regexp.Regexp
	hosts     []string
}

func keyRe(s string) *regexp.Regexp { return regexp.MustCompile(s) }

var providers = []Provider{
	{ID: "magpie", Name: "magpie", Where: "local", API: "openai", BaseURL: "http://127.0.0.1:3425/v1", Relay: true, Chat: true,
		hosts: []string{"127.0.0.1:3425", "localhost:3425"}},
	{ID: "omlx", Name: "oMLX", Where: "local", API: "openai", BaseURL: "http://127.0.0.1:8000/v1", Chat: true, ASR: true,
		ASRModels: []string{"Qwen3-ASR-1.7B-8bit"}, hosts: []string{"127.0.0.1:8000", "localhost:8000"}},
	// The speech engine in the app (modules/speech): Qwen3-ASR on this Mac,
	// for those without oMLX, its model downloaded on first use. The smaller
	// is the default: on real meetings it differs from oMLX's 1.7B by 12% of
	// the characters, the larger by 11%.
	{ID: "builtin", Name: "内置", Where: "builtin", ASR: true, ASRModels: []string{"0.6B", "1.7B-4bit"}},
	{ID: "ollama", Name: "Ollama", Where: "local", API: "openai", BaseURL: "http://127.0.0.1:11434/v1", Chat: true,
		hosts: []string{"127.0.0.1:11434", "localhost:11434"}},
	{ID: "llamacpp", Name: "llama.cpp", Where: "local", API: "openai", BaseURL: "http://127.0.0.1:8080/v1", Chat: true,
		hosts: []string{"127.0.0.1:8080", "localhost:8080"}},
	{ID: "lmstudio", Name: "LM Studio", Where: "local", API: "openai", BaseURL: "http://127.0.0.1:1234/v1", Chat: true,
		hosts: []string{"127.0.0.1:1234", "localhost:1234"}},
	{ID: "whispercpp", Name: "whisper.cpp", Where: "local", API: "openai", BaseURL: "http://127.0.0.1:8080", ASR: true,
		ASRModels: []string{"whisper-1"}, asrPath: "/inference"},
	{ID: "claude-cli", Name: "Claude Code", Where: "cli", API: "claude-cli", Relay: true, Chat: true, Models: []string{"sonnet", "opus", "haiku"}},

	{ID: "openai", Name: "OpenAI", Where: "cloud", API: "openai", BaseURL: "https://api.openai.com/v1", Main: true, ChatName: "GPT", Maker: "OpenAI",
		KeyURL: "https://platform.openai.com/api-keys", NeedKey: true, Chat: true, ASR: true,
		Models:    []string{"gpt-6.2-sol", "gpt-6.3-astra", "gpt-6.1-terra", "gpt-6-luna"},
		ASRModels: []string{"gpt-4o-transcribe", "gpt-4o-mini-transcribe", "whisper-1"},
		key:       keyRe(`^sk-(proj|svcacct|admin)-|^sk-.*T3BlbkFJ`), hosts: []string{"api.openai.com"}},
	{ID: "anthropic", Name: "Claude", Where: "cloud", API: "anthropic", BaseURL: "https://api.anthropic.com/v1", Main: true, Maker: "Anthropic",
		KeyURL: "https://console.anthropic.com/settings/keys", NeedKey: true, Chat: true,
		Models: []string{"claude-sonnet-5-6", "claude-opus-5-6", "claude-haiku-5-5", "claude-fable-5-2"},
		key:    keyRe(`^sk-ant-`), hosts: []string{"api.anthropic.com"}},
	{ID: "gemini", Name: "Gemini", Where: "cloud", API: "openai", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Main: true, Maker: "Google",
		KeyURL: "https://aistudio.google.com/apikey", NeedKey: true, Chat: true,
		Models: []string{"gemini-3.8-flash", "gemini-4-carbon", "gemini-4-neon", "gemini-helium"},
		key:    keyRe(`^AIza[0-9A-Za-z_-]{30,}$`), hosts: []string{"generativelanguage.googleapis.com"}},
	{ID: "deepseek", Name: "DeepSeek", Where: "cloud", API: "openai", BaseURL: "https://api.deepseek.com", Main: true, Maker: "DeepSeek",
		KeyURL: "https://platform.deepseek.com/api_keys", NeedKey: true, Chat: true,
		Models: []string{"deepseek-flash", "deepseek-v4-pro"},
		key:    keyRe(`^sk-[0-9a-f]{32}$`), hosts: []string{"api.deepseek.com"}},
	{ID: "ling", Name: "蚂蚁百灵", Where: "cloud", API: "openai", BaseURL: "https://api.ant-ling.com/v1",
		KeyURL: "https://chat.ant-ling.com/platform/api", NeedKey: true, ASR: true,
		ASRModels: []string{"Ming-3.0-asr-tiny"}, hosts: []string{"api.ant-ling.com"}},
	{ID: "qwen", Name: "通义千问", Where: "cloud", API: "openai", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		KeyURL: "https://bailian.console.aliyun.com/?tab=model#/api-key", NeedKey: true, Chat: true, ASR: true,
		ASRModels: []string{"qwen3-asr-flash"}, asrPath: "/chat/completions",
		Models: []string{"qwen-plus", "qwen-max", "qwen-turbo"},
		key:    keyRe(`^sk-[0-9a-f]{32}$`), hosts: []string{"dashscope.aliyuncs.com", "dashscope-intl.aliyuncs.com"}},
	{ID: "doubao", Name: "豆包", Where: "cloud", API: "openai", BaseURL: "https://ark.cn-beijing.volces.com/api/v3",
		KeyURL: "https://console.volcengine.com/ark/region:ark+cn-beijing/apiKey", NeedKey: true, Chat: true,
		key: keyRe(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`), hosts: []string{"ark.cn-beijing.volces.com"}},
	{ID: "zhipu", Name: "智谱", Where: "cloud", API: "openai", BaseURL: "https://open.bigmodel.cn/api/paas/v4",
		KeyURL: "https://bigmodel.cn/usercenter/proj-mgmt/apikeys", NeedKey: true, Chat: true, ASR: true,
		ASRModels: []string{"glm-asr-2512"},
		key:       keyRe(`^[0-9a-f]{32}\.[0-9A-Za-z]{16}$`), hosts: []string{"open.bigmodel.cn"}},
	{ID: "moonshot", Name: "Kimi", Where: "cloud", API: "openai", BaseURL: "https://api.moonshot.cn/v1",
		KeyURL: "https://platform.moonshot.cn/console/api-keys", NeedKey: true, Chat: true,
		key: keyRe(`^sk-[0-9A-Za-z]{48}$`), hosts: []string{"api.moonshot.cn", "api.moonshot.ai"}},
	{ID: "minimax", Name: "MiniMax", Where: "cloud", API: "openai", BaseURL: "https://api.minimaxi.com/v1",
		KeyURL: "https://platform.minimaxi.com/user-center/basic-information/interface-key", NeedKey: true, Chat: true,
		key: keyRe(`^eyJ|^sk-api-`), hosts: []string{"api.minimaxi.com", "api.minimax.io", "api.minimax.chat"}},
	{ID: "siliconflow", Name: "硅基流动", Where: "cloud", API: "openai", BaseURL: "https://api.siliconflow.cn/v1",
		KeyURL: "https://cloud.siliconflow.cn/account/ak", NeedKey: true, Chat: true, ASR: true,
		ASRModels: []string{"FunAudioLLM/SenseVoiceSmall", "TeleAI/TeleSpeechASR"},
		key:       keyRe(`^sk-[a-z]{48}$`), hosts: []string{"api.siliconflow.cn", "api.siliconflow.com"}},
	{ID: "hunyuan", Name: "腾讯混元", Where: "cloud", API: "openai", BaseURL: "https://api.hunyuan.cloud.tencent.com/v1",
		KeyURL: "https://console.cloud.tencent.com/hunyuan/start", NeedKey: true, Chat: true,
		Models: []string{"hunyuan-turbos-latest"}, hosts: []string{"api.hunyuan.cloud.tencent.com"}},
	{ID: "openrouter", Name: "OpenRouter", Where: "cloud", API: "openai", BaseURL: "https://openrouter.ai/api/v1",
		KeyURL: "https://openrouter.ai/keys", NeedKey: true, Chat: true,
		key: keyRe(`^sk-or-`), hosts: []string{"openrouter.ai"}},
	{ID: "groq", Name: "Groq", Where: "cloud", API: "openai", BaseURL: "https://api.groq.com/openai/v1",
		KeyURL: "https://console.groq.com/keys", NeedKey: true, Chat: true, ASR: true,
		ASRModels: []string{"whisper-large-v3-turbo", "whisper-large-v3"},
		key:       keyRe(`^gsk_`), hosts: []string{"api.groq.com"}},
	{ID: "xai", Name: "xAI", Where: "cloud", API: "openai", BaseURL: "https://api.x.ai/v1",
		KeyURL: "https://console.x.ai", NeedKey: true, Chat: true,
		key: keyRe(`^xai-`), hosts: []string{"api.x.ai"}},
	{ID: "mistral", Name: "Mistral", Where: "cloud", API: "openai", BaseURL: "https://api.mistral.ai/v1",
		KeyURL: "https://console.mistral.ai/api-keys", NeedKey: true, Chat: true, ASR: true,
		ASRModels: []string{"voxtral-mini-latest"},
		key:       keyRe(`^[0-9A-Za-z]{32}$`), hosts: []string{"api.mistral.ai"}},
	{ID: "elevenlabs", Name: "ElevenLabs", Where: "cloud", API: "elevenlabs", BaseURL: "https://api.elevenlabs.io/v1",
		KeyURL: "https://elevenlabs.io/app/developers/api-keys", NeedKey: true, ASR: true,
		ASRModels: []string{"scribe_v3", "scribe_v2"}, asrPath: "/speech-to-text", hosts: []string{"api.elevenlabs.io"}},
	{ID: "custom", Name: "自定义", Where: "custom", API: "openai", Chat: true, ASR: true},
}

// Providers are the services the settings offer, local ones first.
func Providers() []Provider {
	out := append([]Provider(nil), providers...)
	for i := range out {
		out[i].Name = tr(out[i].Name)
	}
	return out
}

// ChatTitle is what a service is called where it writes text.
func (p Provider) ChatTitle() string {
	if p.ChatName != "" {
		return p.ChatName
	}
	return p.Name
}

// ProviderOf finds a service by its id; unknown ids are the custom one.
func ProviderOf(id string) Provider {
	for _, p := range providers {
		if p.ID == id {
			return p
		}
	}
	return providers[len(providers)-1]
}

// GuessKey lists the services a pasted key may belong to, by its shape.
func GuessKey(key string) []string {
	key = strings.TrimSpace(key)
	out := []string{}
	for _, p := range providers {
		if p.key != nil && p.key.MatchString(key) {
			out = append(out, p.ID)
		}
	}
	// An OpenAI key's marker settles it.
	if len(out) > 1 && strings.Contains(key, "T3BlbkFJ") {
		return []string{"openai"}
	}
	return out
}

// GuessURL tells which service an address is, "" when it's none of them.
func GuessURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Host)
	for _, p := range providers {
		for _, h := range p.hosts {
			if host == h || (!strings.Contains(h, ":") && strings.TrimSuffix(host, ":443") == h) {
				return p.ID
			}
		}
	}
	return ""
}

// IsLocalURL tells whether an address is on this Mac.
func IsLocalURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	h := u.Hostname()
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// Reach is where what a service gets goes, for telling the user before
// their recordings do.
type Reach struct {
	// Where is "here" (it stays on this computer), "device" (another one of
	// a local network), "cloud", "relay" (a program here passes it on),
	// or "invalid" while an address is being edited.
	Where string `json:"where"`
	// Host is who gets it: an address, or a company's name. A custom service
	// on this computer has one too: it may pass on what it gets.
	Host string `json:"host"`
	// Plain is a connection that isn't encrypted.
	Plain bool `json:"plain"`
}

// ReachOf says where the content given to a service goes, by its address and
// model as the settings have them.
func ReachOf(p Provider, base, model string) Reach {
	if p.Where == "builtin" {
		return Reach{Where: "here"}
	}
	if p.API == "claude-cli" {
		return Reach{Where: "relay", Host: "Anthropic"}
	}
	if base = strings.TrimSpace(base); base == "" {
		base = p.BaseURL
	}
	if base == "" {
		return Reach{Where: "here"} // nothing is given yet
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return Reach{Where: "invalid"} // Never echo credentials or a query string.
	}
	r := Reach{Where: "cloud", Host: u.Hostname(), Plain: u.Scheme != "https"}
	ip := net.ParseIP(r.Host)
	local := IsLocalURL(base)
	switch {
	case local && (p.Relay || u.Port() == portOf(ProviderOf("magpie").BaseURL)):
		return Reach{Where: "relay", Host: "magpie"}
	case local && (p.ID == "ollama" || u.Port() == portOf(ProviderOf("ollama").BaseURL)) && strings.HasSuffix(strings.ToLower(strings.TrimSpace(model)), "cloud"):
		return Reach{Where: "relay", Host: "Ollama"} // gpt-oss:120b-cloud runs on ollama.com
	case local && (p.Where != "local" || u.Port() != portOf(p.BaseURL)):
		return Reach{Where: "here", Host: u.Host} // whatever runs there may pass it on
	case local:
		return Reach{Where: "here"}
	case ip != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast() || sharedNet.Contains(ip)),
		strings.HasSuffix(r.Host, ".local"), !strings.Contains(r.Host, ".") && ip == nil:
		r.Where = "device"
		r.Plain = r.Plain && !sharedNet.Contains(ip) // a virtual network encrypts by itself
	}
	return r
}

func portOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Port()
}

// sharedNet are the addresses of virtual networks such as Tailscale's.
var _, sharedNet, _ = net.ParseCIDR("100.64.0.0/10")

// MARK: - Models a service offers

// ModelInfo is a model a service offers.
type ModelInfo struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	made  int64  // when it came out, where the service says
}

// ModelList splits a service's models into those that chat and those that transcribe.
type ModelList struct {
	Chat []ModelInfo `json:"chat"`
	ASR  []ModelInfo `json:"asr"`
}

var asrModelRe = regexp.MustCompile(`(?i)whisper|transcri|asr|sensevoice|paraformer|parakeet|voxtral|telespeech|funaudio|speech-to-text`)

// notChatRe are models that write no text replies: pictures, voices, vectors.
var notChatRe = regexp.MustCompile(`(?i)embed|rerank|tts|dall-e|gpt-image|imagen|image-|-image|moderation|ocr|realtime|audio|speech|sora|veo|flux|stable-diffusion|kolors|seedream|seedance|wanx|cogview|cogvideo|\bwan\d|video`)

// sortModels puts the given ids first, in their order, then the rest by name.
func sortModels(ms []ModelInfo, first []string) []ModelInfo {
	rank := map[string]int{}
	for i, id := range first {
		rank[id] = i + 1
	}
	sort.SliceStable(ms, func(i, j int) bool {
		a, b := rank[ms[i].ID], rank[ms[j].ID]
		if a != b {
			if a == 0 {
				return false
			}
			if b == 0 {
				return true
			}
			return a < b
		}
		if a != 0 {
			return false
		}
		if ms[i].made != ms[j].made {
			return ms[i].made > ms[j].made
		}
		return ms[i].ID < ms[j].ID
	})
	return ms
}

// oldRe are what OpenAI lists besides its models: dated copies of them, and
// ones that only finish a text or don't take a chat.
var oldRe = regexp.MustCompile(`-\d{4}-\d{2}-\d{2}$|-\d{4}$|^(babbage|davinci|gpt-3)|instruct|-search|-pro$|codex|deep-research`)

func suggested(ids []string) []ModelInfo {
	out := []ModelInfo{}
	for _, id := range ids {
		out = append(out, ModelInfo{ID: id})
	}
	return out
}

// classify sorts a service's /models answer into chat and transcription models.
func classify(p Provider, data []map[string]any) ModelList {
	out := ModelList{Chat: []ModelInfo{}, ASR: []ModelInfo{}}
	for _, m := range data {
		id, _ := m["id"].(string)
		id = strings.TrimPrefix(id, "models/") // as Gemini lists its own
		if id == "" || p.ID == "openai" && oldRe.MatchString(id) {
			continue
		}
		label := ""
		for _, k := range []string{"magpie_label", "display_name", "name"} {
			if v, _ := m[k].(string); v != "" && v != id {
				label = v
				break
			}
		}
		info := ModelInfo{ID: id, Label: label}
		if made, ok := m["created"].(float64); ok && p.Main {
			info.made = int64(made)
		}
		kind, _ := m["model_type"].(string) // oMLX says what each model is
		switch {
		case kind == "audio_stt" || asrModelRe.MatchString(id):
			out.ASR = append(out.ASR, info)
		case kind == "embedding" || notChatRe.MatchString(id):
		default:
			out.Chat = append(out.Chat, info)
		}
	}
	out.Chat = sortModels(out.Chat, p.Models)
	out.ASR = sortModels(out.ASR, p.ASRModels)
	return out
}

// Never follow a redirect with a key, transcript or recording to a
// different service. Even two ports on localhost may have different owners.
func serviceRedirect(req *http.Request, via []*http.Request) error {
	origin := via[0].URL
	if len(via) >= 10 || !strings.EqualFold(req.URL.Host, origin.Host) || req.URL.Scheme != origin.Scheme {
		return http.ErrUseLastResponse
	}
	return nil
}

var serviceClient = &http.Client{CheckRedirect: serviceRedirect}
var probe = &http.Client{Timeout: 8 * time.Second, CheckRedirect: serviceRedirect}

func authorize(req *http.Request, p Provider, key string) {
	if key == "" {
		return
	}
	if p.API == "anthropic" {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
}

// getJSON fetches a service's JSON answer, with the user-facing reason on failure.
func getJSON(ctx context.Context, p Provider, address, key string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return i18n.Error("地址无效")
	}
	authorize(req, p, key)
	resp, err := probe.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return i18n.Error("无法连接")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return i18n.Error("API Key 无效")
	case resp.StatusCode == 404:
		return i18n.Error("未提供模型列表")
	case resp.StatusCode >= 400:
		return i18n.Error("请求失败（%d）", resp.StatusCode)
	}
	if json.Unmarshal(body, out) != nil {
		return i18n.Error("返回内容不是模型列表")
	}
	return nil
}

// These transcription APIs document specific models. The chat catalog may
// omit them or include incompatible streaming and asynchronous variants.
func ListASRModels(ctx context.Context, p Provider, base, key string) (ModelList, error) {
	switch p.ID {
	case "ling", "zhipu", "qwen", "elevenlabs":
		return ModelList{Chat: []ModelInfo{}, ASR: suggested(p.ASRModels)}, nil
	}
	return ListModels(ctx, p, base, key)
}

// ListModels asks a service for its models. Without a list of its own, the
// suggested ones come back with the reason.
func ListModels(ctx context.Context, p Provider, base, key string) (ModelList, error) {
	fallback := ModelList{Chat: suggested(p.Models), ASR: suggested(p.ASRModels)}
	if p.API == "claude-cli" || p.ID == "whispercpp" {
		return fallback, nil
	}
	if base == "" {
		base = p.BaseURL
	}
	if base == "" {
		return fallback, i18n.Error("请填写地址")
	}
	if key == "" && p.ID == "omlx" && p.AtDefault(base) {
		key = OMLXKey()
	}
	if key == "" && p.NeedKey {
		return fallback, i18n.Error("请填写 API Key")
	}
	var data struct {
		Data []map[string]any `json:"data"`
	}
	base = strings.TrimRight(base, "/")
	if p.API == "anthropic" {
		base = anthropicBase(base)
	}
	if err := getJSON(ctx, p, base+"/models", key, &data); err != nil {
		return fallback, err
	}
	got := classify(p, data.Data)
	if len(got.Chat) == 0 {
		got.Chat = fallback.Chat
	}
	if len(got.ASR) == 0 {
		got.ASR = fallback.ASR
	}
	return got, nil
}

// endpointRe is what people paste along with an address: the call itself.
var endpointRe = regexp.MustCompile(`(/chat/completions|/messages|/models|/responses)/?$`)

// FixBase is an address as requests go to it: without the call at its end,
// and with http where the scheme is missing for this computer, else https.
func FixBase(raw string) string {
	raw = strings.TrimRight(endpointRe.ReplaceAllString(strings.TrimSpace(raw), ""), "/")
	if raw != "" && !strings.Contains(raw, "://") {
		if IsLocalURL("http://" + raw) {
			return "http://" + raw
		}
		return "https://" + raw
	}
	return raw
}

// FindModels lists the models of a service the user gave the address of, and
// the address that worked: many are given without the /v1 they need.
func FindModels(ctx context.Context, p Provider, base, key string) (ModelList, string, error) {
	base = FixBase(base)
	list, err := ListModels(ctx, p, base, key)
	if err != nil && p.Where == "custom" && p.API == "openai" && base != "" && !versioned.MatchString(base) {
		if again, err2 := ListModels(ctx, p, base+"/v1", key); err2 == nil {
			return again, base + "/v1", nil
		}
	}
	return list, base, err
}

// MARK: - Finding the services on this Mac

// Found is a local service and what it answered.
type Found struct {
	Provider string    `json:"provider"`
	BaseURL  string    `json:"base_url"`
	Up       bool      `json:"up"`
	Version  string    `json:"version,omitempty"`
	Models   ModelList `json:"models"`
}

var quick = &http.Client{Timeout: 1200 * time.Millisecond, CheckRedirect: serviceRedirect}

func quickJSON(ctx context.Context, address, key string, out any) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := quick.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return out == nil || json.Unmarshal(body, out) == nil
}

func quickText(ctx context.Context, address string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return ""
	}
	resp, err := quick.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return string(body)
}

// detectOne tells whether a local service is running and lists its models.
// Each is told apart by what only it answers: magpie labels its models,
// oMLX reports its engine pool, Ollama its version, llama.cpp its props.
func detectOne(ctx context.Context, p Provider) Found {
	f := Found{Provider: p.ID, BaseURL: p.BaseURL, Models: ModelList{Chat: []ModelInfo{}, ASR: []ModelInfo{}}}
	root := strings.TrimSuffix(strings.TrimRight(p.BaseURL, "/"), "/v1")
	var list struct {
		Data []map[string]any `json:"data"`
	}
	switch p.ID {
	case "magpie":
		if quickJSON(ctx, p.BaseURL+"/models", "", &list) && len(list.Data) > 0 {
			if _, ok := list.Data[0]["magpie_label"]; ok {
				f.Up, f.Models = true, classify(p, list.Data)
			}
		}
	case "omlx":
		var h struct {
			Status     string         `json:"status"`
			EnginePool map[string]any `json:"engine_pool"`
		}
		if quickJSON(ctx, root+"/health", "", &h) && h.Status == "healthy" {
			f.Up = true
			if quickJSON(ctx, p.BaseURL+"/models", OMLXKey(), &list) {
				f.Models = classify(p, list.Data)
			}
		}
	case "ollama":
		var v struct {
			Version string `json:"version"`
		}
		var tags struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if quickJSON(ctx, root+"/api/version", "", &v) && v.Version != "" && quickJSON(ctx, root+"/api/tags", "", &tags) {
			f.Up, f.Version = true, v.Version
			data := []map[string]any{}
			for _, m := range tags.Models {
				data = append(data, map[string]any{"id": m.Name})
			}
			f.Models = classify(p, data)
		}
	case "llamacpp":
		var props map[string]any
		if quickJSON(ctx, root+"/props", "", &props) && (props["default_generation_settings"] != nil || props["model_path"] != nil) {
			f.Up = true
			if quickJSON(ctx, p.BaseURL+"/models", "", &list) {
				f.Models = classify(p, list.Data)
			}
		}
	case "lmstudio":
		if quickJSON(ctx, p.BaseURL+"/models", "", &list) {
			f.Up, f.Models = true, classify(p, list.Data)
		}
	case "whispercpp":
		var props map[string]any
		if !quickJSON(ctx, root+"/props", "", &props) && strings.Contains(strings.ToLower(quickText(ctx, root+"/")), "whisper") {
			f.Up, f.Models.ASR = true, suggested(p.ASRModels)
		}
	case "claude-cli":
		if _, err := exec.LookPath("claude"); err == nil {
			f.Up, f.Models.Chat = true, suggested(p.Models)
		}
	}
	return f
}

// DetectLocal checks built-in loopback endpoints. Native clients may limit
// discovery to the services supported on their platform.
func DetectLocal(ctx context.Context, only ...string) []Found {
	local := []Provider{}
	for _, p := range providers {
		if len(only) != 0 && !slices.Contains(only, p.ID) {
			continue
		}
		if p.Where == "local" || p.Where == "cli" {
			local = append(local, p)
		}
	}
	out := make([]Found, len(local))
	var wg sync.WaitGroup
	for i, p := range local {
		wg.Add(1)
		go func(i int, p Provider) {
			defer wg.Done()
			out[i] = detectOne(ctx, p)
		}(i, p)
	}
	wg.Wait()
	return out
}

// MARK: - Transcription settings

const defaultASRBase = "http://127.0.0.1:8000/v1"

// AtDefault is deliberately strict. A different path can be a different
// account on the same gateway. Only a preset's own base may use shared keys.
func (p Provider) AtDefault(base string) bool {
	return p.BaseURL != "" && (strings.TrimSpace(base) == "" || sameBase(base, p.BaseURL))
}

func sameBase(a, b string) bool {
	clean := func(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }
	return clean(a) != "" && clean(a) == clean(b)
}

// ASRKey returns a key only for the saved endpoint or a preset at its
// original address. Older versions also kept custom keys by provider alone.
func (s Settings) ASRKey(p Provider, base string) string {
	if base == "" {
		base = p.BaseURL
	}
	old := s.ASR
	if old.Provider == p.ID {
		if old.BaseURL == "" {
			old.BaseURL = p.BaseURL
		}
		if sameBase(old.BaseURL, base) {
			return old.APIKey
		}
		return ""
	}
	if p.AtDefault(base) {
		return s.Keys[p.ID]
	}
	return ""
}

// ASREndpoint is the address the transcription requests go to.
func ASREndpoint(a ASRSettings) string {
	p := ProviderOf(a.Provider)
	base := strings.TrimRight(a.BaseURL, "/")
	if base == "" {
		base = strings.TrimRight(p.BaseURL, "/")
	}
	if p.asrPath != "" && strings.HasSuffix(base, p.asrPath) {
		return base
	}
	if strings.HasSuffix(base, "/transcriptions") || strings.HasSuffix(base, "/inference") {
		return base
	}
	if p.asrPath != "" {
		return base + p.asrPath
	}
	return base + "/audio/transcriptions"
}

// ASRModel is the model the transcription requests name.
func ASRModel(a ASRSettings) string {
	if a.Model != "" {
		return a.Model
	}
	if p := ProviderOf(a.Provider); len(p.ASRModels) > 0 {
		return p.ASRModels[0]
	}
	return "whisper-1"
}

// ASRLocal tells whether transcribing keeps the audio on this Mac.
func ASRLocal(a ASRSettings) bool {
	return a.Provider != "" && ReachOf(ProviderOf(a.Provider), a.BaseURL, a.Model).Where == "here"
}

// ASRName names the transcription service for the page.
func ASRName(a ASRSettings) string {
	if a.Provider == "" {
		return ""
	}
	return tr(ProviderOf(a.Provider).Name)
}

//go:build harmony

package main

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

type service struct {
	Consent      string             `json:"consent,omitempty"`
	ID           string             `json:"id,omitempty"`
	Provider     string             `json:"provider,omitempty"`
	Maker        string             `json:"maker,omitempty"`
	Title        string             `json:"title,omitempty"`
	Name         string             `json:"name,omitempty"`
	API          string             `json:"api,omitempty"`
	Choices      []string           `json:"choices,omitempty"`
	Destinations string             `json:"destinations,omitempty"`
	URL          string             `json:"url"`
	Model        string             `json:"model"`
	Key          string             `json:"key,omitempty"`
	Saved        bool               `json:"saved"`
	Clear        bool               `json:"clear,omitempty"`
	Reach        core.Reach         `json:"reach"`
	Privacy      *core.ModelPrivacy `json:"privacy,omitempty"`
}

func viewService(base, model, key string) service {
	return service{URL: base, Model: model, Saved: key != "", Reach: core.ReachOf(core.ProviderOf("custom"), base, model)}
}

// Live AI on HarmonyOS is still local only. Its disclosure must not grant
// the desktop permission to upload live text if settings are copied over.
func textNotice(v core.LLMService) core.ModelNotice {
	n := v.Notice()
	if n.Scope != "" {
		n.Scope = "harmony-text:" + n.Scope
	}
	return n
}

func draftNotice(r request) core.ModelNotice {
	if r.Value == "asr" {
		a := r.ASR
		return (core.ASRSettings{Provider: a.Provider, BaseURL: a.URL, Model: a.Model}).Notice()
	}
	m := r.LLM
	return textNotice(core.LLMService{Provider: m.Provider, API: m.API, BaseURL: strings.TrimRight(strings.TrimSpace(m.URL), "/"), Model: strings.TrimSpace(m.Model)})
}

func config() core.F {
	s := core.LoadSettings()
	asr := viewService("", "", "")
	audioPresets := []service{}
	for _, p := range core.Providers() {
		if p.ASR && p.Where == "cloud" && len(p.ASRModels) > 0 {
			audioPresets = append(audioPresets, service{Provider: p.ID, Title: p.Name, URL: p.BaseURL, Model: p.ASRModels[0], Choices: p.ASRModels})
		}
	}
	if p := core.ProviderOf(s.ASR.Provider); s.ASR.Provider == "custom" || (p.Where == "cloud" && p.ASR) {
		base := s.ASR.BaseURL
		if base == "" {
			base = p.BaseURL
		}
		asr = viewService(base, s.ASR.Model, s.ASR.APIKey)
		asr.Provider, asr.Title, asr.Choices = p.ID, core.ASRName(s.ASR), p.ASRModels
		n := s.ASR.Notice()
		asr.Reach, asr.Consent = n.Reach, n.Accepted(s.ASR.Consent)
	}
	list := []service{}
	hosts := []string{}
	for _, v := range s.LLMs {
		m := s.With(v)
		item := viewService(m.BaseURL, m.Model, m.APIKey)
		item.ID, item.Provider, item.Name, item.Title, item.API = v.ID, v.Provider, v.Name, v.Title(), v.API
		n := textNotice(v)
		item.Reach, item.Consent = n.Reach, n.Accepted(v.Consent)
		list = append(list, item)
		host := item.Reach.Host
		if host == "" {
			host = item.Title
		}
		if !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	forUse := func(use string) service {
		if len(list) == 0 {
			return viewService("", "", "")
		}
		v := list[0]
		for _, item := range list {
			if item.ID == s.LLMUses[use] {
				v = item
			}
		}
		if s.LLMBackup {
			v.Destinations = strings.Join(hosts, " · ")
			if slices.ContainsFunc(list, func(m service) bool { return m.Consent == "" }) {
				v.Consent = ""
			}
		}
		privacy := s.TextPrivacy(use)
		v.Privacy = &privacy
		return v
	}
	presets := []service{}
	for _, id := range []string{"openai", "gemini", "anthropic", "deepseek"} {
		p := core.ProviderOf(id)
		presets = append(presets, service{Provider: id, Title: p.ChatTitle(), Maker: p.Maker, URL: p.BaseURL, Model: p.Models[0], Choices: p.Models})
	}
	return core.F{
		"asrPresets":    audioPresets,
		"asr":           asr,
		"privacy":       s.ModelPrivacy(),
		"disableSystem": s.ASR.DisableSystem,
		"llm":           forUse(core.UseNotes),
		"ask":           forUse(core.UseAsk),
		"insight":       forUse(core.UseInsight),
		"services":      list,
		"presets":       presets,
		"uses":          s.LLMUses,
		"backup":        s.LLMBackup,
		"liveModel":     core.LiveModel(),
		"owner":         s.OwnerName,
		"aliases":       s.OwnerAliases,
		"autofix":       s.Autofix(),
	}
}

func modelAction(ctx context.Context, method string, r request) (any, error) {
	s := core.LoadSettings()
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	switch method {
	case "llmLocal":
		// No API keys, saved addresses, user text or microphone data are used
		// for discovery. Picking a result opens the ordinary custom editor.
		found := core.DetectLocal(ctx, "ollama", "llamacpp", "lmstudio")
		return nearbyModels(found), nil
	case "llmMove":
		i := slices.IndexFunc(s.LLMs, func(v core.LLMService) bool { return v.ID == r.ID })
		if i < 1 || (r.Index != 1 && r.Index != -1) || i+r.Index < 1 || i+r.Index >= len(s.LLMs) {
			return nil, os.ErrInvalid
		}
		j := i + r.Index
		s.LLMs[i], s.LLMs[j] = s.LLMs[j], s.LLMs[i]
	case "llmSave", "llmTest", "llmList":
		m := r.LLM
		if m.Provider == "" {
			m.Provider = "custom"
		}
		p := core.ProviderOf(m.Provider)
		local := p.Where == "local" && p.Chat && !p.Relay && p.AtDefault(m.URL)
		if p.ID != m.Provider || (!p.Main && p.ID != "custom" && !local) {
			return nil, os.ErrInvalid
		}
		if p.Main || local {
			m.URL = p.BaseURL
			m.API = ""
		}
		if method == "llmList" && m.Model == "" {
			m.Model = "list"
		}
		if err := m.validate(); err != nil {
			return nil, err
		}
		if m.URL == "" {
			return nil, i18n.Error("地址无效")
		}
		v := core.LLMService{ID: m.ID, Provider: m.Provider, Model: m.Model, BaseURL: m.URL, Name: strings.TrimSpace(m.Name), APIKey: m.Key, API: m.API}
		if v.ID == "" {
			v.ID = core.NewServiceID()
		} else if !slices.ContainsFunc(s.LLMs, func(old core.LLMService) bool { return old.ID == v.ID }) {
			return nil, os.ErrInvalid
		}
		if !m.Clear && v.APIKey == "" && m.Saved {
			v.APIKey = s.KeyFor(v)
		}
		if method == "llmTest" {
			_, _, err := core.TestLLM(ctx, s.With(v))
			return true, err
		}
		if method == "llmList" {
			models, err := core.ListModels(ctx, v.Service(), v.BaseURL, v.APIKey)
			return append([]core.ModelInfo{}, models.Chat...), err
		}
		v.Consent = textNotice(v).Accepted(m.Consent)
		if v.Consent == "" {
			return nil, i18n.Error("请确认大模型的使用范围")
		}
		s.PutService(v)
	case "asrSave", "asrTest", "asrList":
		a := r.ASR
		if a.Provider == "" {
			a.Provider = "custom"
		}
		p := core.ProviderOf(a.Provider)
		if p.ID != a.Provider || !p.ASR || (p.ID != "custom" && p.Where != "cloud") {
			return nil, os.ErrInvalid
		}
		if p.Where == "cloud" && a.URL == "" {
			return nil, i18n.Error("地址无效")
		}
		if method == "asrList" && a.Model == "" {
			a.Model = "list"
		}
		if err := a.validate(); err != nil {
			return nil, err
		}
		if !a.Clear && a.Key == "" && a.Saved {
			a.Key = s.ASRKey(p, a.URL)
		}
		s.ASR = core.ASRSettings{Provider: "builtin", DisableSystem: r.DisableSystem}
		if a.URL != "" {
			s.ASR = core.ASRSettings{Provider: p.ID, BaseURL: a.URL, Model: a.Model, APIKey: a.Key, DisableSystem: r.DisableSystem}
			if method == "asrSave" {
				n := s.ASR.Notice()
				if n.Scope == "" || n.Scope != a.Consent {
					return nil, i18n.Error("请确认录音的发送范围")
				}
				s.ASR.Consent = n.Scope
			}
			if p.NeedKey && a.Key == "" && method != "asrList" {
				return nil, i18n.Error("请填写 API Key")
			}
		} else if method != "asrSave" {
			return nil, i18n.Error("地址无效")
		}
		if method == "asrList" {
			models, err := core.ListASRModels(ctx, p, a.URL, a.Key)
			return append([]core.ModelInfo{}, models.ASR...), err
		}
		if method == "asrTest" {
			_, _, err := core.TestASR(ctx, s.ASR)
			return true, err
		}
	case "llmDrop":
		if !s.DropService(r.ID) {
			return nil, os.ErrInvalid
		}
	case "llmDefault":
		s.SortServices([]string{r.ID})
	case "llmBackup":
		s.LLMBackup = r.Enabled
	case "llmUse":
		if !slices.Contains([]string{core.UseAsk, core.UseNotes, core.UseInsight}, r.Value) {
			return nil, os.ErrInvalid
		}
		if r.ID == "" {
			delete(s.LLMUses, r.Value)
		} else if slices.ContainsFunc(s.LLMs, func(v core.LLMService) bool { return v.ID == r.ID }) {
			s.LLMUses[r.Value] = r.ID
		} else {
			return nil, os.ErrInvalid
		}
	default:
		return nil, os.ErrInvalid
	}
	if err := core.SaveSettings(s); err != nil {
		return nil, err
	}
	return config(), nil
}

func nearbyModels(found []core.Found) []service {
	out := []service{}
	for _, f := range found {
		if !f.Up || !core.IsLocalURL(f.BaseURL) {
			continue
		}
		p := core.ProviderOf(f.Provider)
		if p.Where != "local" || p.Relay || !p.Chat || !p.AtDefault(f.BaseURL) {
			continue
		}
		m := service{Provider: p.ID, URL: f.BaseURL, Title: p.Name}
		for _, choice := range f.Models.Chat {
			if core.ReachOf(p, f.BaseURL, choice.ID).Where == "here" {
				m.Choices = append(m.Choices, choice.ID)
			}
		}
		if len(m.Choices) > 0 {
			m.Model = m.Choices[0]
			m.Reach = core.ReachOf(p, m.URL, m.Model)
			out = append(out, m)
		}
	}
	return out
}

func (v *service) validate() error {
	v.URL = strings.TrimRight(strings.TrimSpace(v.URL), "/")
	v.Model = strings.TrimSpace(v.Model)
	v.Key = strings.TrimSpace(v.Key)
	if v.URL == "" && v.Model == "" && v.Key == "" {
		return nil
	}
	u, err := url.Parse(v.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return i18n.Error("地址无效")
	}
	if v.Model == "" {
		return i18n.Error("输入模型名")
	}
	return nil
}

func saveConfig(r request) (any, error) {
	if err := r.ASR.validate(); err != nil {
		return nil, err
	}
	if err := r.LLM.validate(); err != nil {
		return nil, err
	}
	_, err := core.UpdateSettings(func(s *core.Settings) {
		a, m := r.ASR, r.LLM
		if a.URL != "" && !a.Clear && a.Key == "" {
			a.Key = s.ASRKey(core.ProviderOf("custom"), a.URL)
		}
		s.ASR = core.ASRSettings{Provider: "builtin"}
		if a.URL != "" {
			s.ASR = core.ASRSettings{Provider: "custom", BaseURL: a.URL, Model: a.Model, APIKey: a.Key}
		}
		s.ASR.DisableSystem = r.DisableSystem
		if m.URL == "" {
			s.DropService("main")
			return
		}
		v := core.LLMService{ID: "main", Provider: "custom", BaseURL: m.URL, Model: m.Model, APIKey: m.Key}
		if !m.Clear && m.Key == "" && len(s.LLMs) > 0 && s.LLMs[0].BaseURL == m.URL {
			v.APIKey = s.KeyFor(v)
		}
		s.PutService(v)
	})
	if err != nil {
		return nil, err
	}
	return config(), nil
}

// The service was explicitly confirmed in the UI. Only a recognition
// failure can delegate to ArkUI's offline engine, never a failed write.
func transcribe(ctx context.Context, rec *core.Recording, canFallback bool) (any, error) {
	a := core.LoadSettings().ASR
	p := core.ProviderOf(a.Provider)
	if (a.Provider != "custom" && !(p.Where == "cloud" && p.ASR)) || a.BaseURL == "" {
		return nil, i18n.Error("未设置转写服务")
	}
	wav := filepath.Join(core.RecDir(rec.ID), "audio.wav")
	if fi, err := os.Stat(wav); rec.AudioFile != "audio.wav" || err != nil || !fi.Mode().IsRegular() {
		return nil, i18n.Error("无法读取此音频")
	}
	result, err := core.RecognizeService(ctx, a, wav, "auto", false, nil)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var lines []core.Line
	for _, s := range result.Segments {
		lines = append(lines, core.Line{Start: s.Start, End: s.End, Speaker: -1, Text: s.Text})
	}
	lines = validLines(lines, rec.Duration)
	if err != nil || len(lines) == 0 {
		if canFallback && !a.DisableSystem {
			return core.F{"system": true}, nil
		}
		if err != nil {
			return nil, i18n.Error("转写失败")
		}
		return nil, i18n.Error("录音中未识别到语音")
	}
	if len(core.GetLines(rec.ID)) != 0 {
		return nil, i18n.Error("原文已变化，请重试")
	}
	if err := core.WriteTranscript(filepath.Join(core.RecDir(rec.ID), "asr"), "audio", result); err != nil {
		return nil, err
	}
	return core.F{"system": false}, saveLines(rec.ID, lines)
}

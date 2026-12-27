//go:build harmony

package main

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

type service struct {
	URL   string     `json:"url"`
	Model string     `json:"model"`
	Key   string     `json:"key,omitempty"`
	Saved bool       `json:"saved"`
	Clear bool       `json:"clear,omitempty"`
	Reach core.Reach `json:"reach"`
}

func viewService(base, model, key string) service {
	return service{URL: base, Model: model, Saved: key != "", Reach: core.ReachOf(core.ProviderOf("custom"), base, model)}
}

func config() core.F {
	s := core.LoadSettings()
	asr := viewService("", "", "")
	if s.ASR.Provider == "custom" {
		asr = viewService(s.ASR.BaseURL, s.ASR.Model, s.ASR.APIKey)
	}
	llm := viewService("", "", "")
	if len(s.LLMs) > 0 {
		m := s.LLMs[0]
		llm = viewService(m.BaseURL, m.Model, m.APIKey)
	}
	return core.F{"asr": asr, "llm": llm, "disableSystem": s.ASR.DisableSystem}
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
	if a.Provider != "custom" || a.BaseURL == "" {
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
	return core.F{"system": false}, core.ReplaceLines(rec.ID, lines)
}

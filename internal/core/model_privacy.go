package core

import "strings"

// ModelPrivacy describes current choices, not past recordings. Keep transport
// warnings separate from the informational description of normal uploads.
type ModelPrivacy struct {
	Local   bool   `json:"local"`
	Text    string `json:"text"`
	Warning string `json:"warning,omitempty"`
}

// TextPrivacy is the short line next to a specific action. The primary can
// differ for each use, and any enabled backup can also receive the text.
func (s Settings) TextPrivacy(use string) ModelPrivacy {
	if len(s.LLMs) == 0 {
		return ModelPrivacy{}
	}
	first := max(0, s.service(s.LLMUses[use]))
	var result ModelPrivacy
	for i, v := range s.LLMs {
		if i != first && !s.LLMBackup {
			continue
		}
		r := ReachOf(v.Service(), v.BaseURL, v.Model)
		if r.Where == "invalid" || (v.Provider == "custom" && strings.TrimSpace(v.BaseURL) == "") {
			return ModelPrivacy{Warning: tr("地址无效")}
		}
		if r.Plain {
			result.Warning = tr("连接未加密")
		}
		if r.Where == "here" && r.Host == "" {
			continue
		}
		switch {
		case s.LLMBackup && len(s.LLMs) > 1:
			result.Text = tr("自动切换已开启，文字可能发送至多个服务。")
		case r.Where == "here":
			result.Text = tr("本机接口 · %s", r.Host)
		case r.Where == "relay":
			result.Text = tr("文字经 %s 上传", r.Host)
		default:
			result.Text = tr("文字将发送至 %s", r.Host)
		}
	}
	if result.Text == "" {
		result.Local, result.Text = true, tr("本机处理")
	}
	return result
}

// Include every selected use and any enabled backup. A loopback address
// alone does not guarantee that a custom service runs inference locally.
func (s Settings) ModelPrivacy() ModelPrivacy {
	if len(s.LLMs) == 0 || (s.ASR.Provider == "" && s.ASR.DisableSystem) {
		return ModelPrivacy{}
	}
	p := ProviderOf(s.ASR.Provider)
	audio := ReachOf(p, s.ASR.BaseURL, s.ASR.Model)
	if audio.Where == "invalid" || (p.NeedKey && s.ASR.APIKey == "") ||
		(s.ASR.Provider != "" && p.Where == "custom" && strings.TrimSpace(s.ASR.BaseURL) == "") {
		return ModelPrivacy{}
	}
	active := make(map[int]bool)
	for _, use := range LLMUses {
		active[max(0, s.service(s.LLMUses[use]))] = true
	}
	var outside, backup, gateway bool
	for i, v := range s.LLMs {
		if !active[i] && !s.LLMBackup {
			continue
		}
		n := v.Notice()
		if n.Scope == "" || (v.Service().NeedKey && v.APIKey == "") {
			return ModelPrivacy{}
		}
		switch {
		case n.Reach.Where == "here":
			gateway = gateway || n.Reach.Host != ""
		case active[i]:
			outside = true
		default:
			backup = true
		}
	}
	switch {
	case audio.Where != "here" && (outside || backup || gateway):
		return ModelPrivacy{Text: tr("录音会上传至转写服务，原文和纪要可能发送至其他服务。")}
	case audio.Where != "here":
		return ModelPrivacy{Text: tr("录音会上传至转写服务，纪要在本机生成。")}
	case audio.Host != "" && (outside || backup || gateway):
		return ModelPrivacy{Text: tr("本机转写服务可能转发录音，原文和纪要也可能上传。")}
	case audio.Host != "":
		return ModelPrivacy{Text: tr("录音交给本机服务转写，请确认该服务是否转发音频。")}
	case outside:
		return ModelPrivacy{Text: tr("录音在本机转写，使用远程模型时会上传原文和纪要。")}
	case backup:
		return ModelPrivacy{Text: tr("录音在本机转写，自动切换时原文和纪要可能会上传。")}
	case gateway:
		return ModelPrivacy{Text: tr("录音在本机转写，请确认本机服务是否转发原文和纪要。")}
	default:
		return ModelPrivacy{Local: true, Text: tr("录音和纪要仅在本机处理。")}
	}
}

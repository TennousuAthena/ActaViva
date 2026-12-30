//go:build harmony || mobile

package mobile

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

var (
	transcribeMu     sync.Mutex
	activeTranscribe = map[string]struct{}{}
)

func claimTranscribe(id string) (func(), error) {
	transcribeMu.Lock()
	defer transcribeMu.Unlock()
	if _, busy := activeTranscribe[id]; busy {
		return nil, i18n.Error("此录音正在处理。")
	}
	activeTranscribe[id] = struct{}{}
	return func() {
		transcribeMu.Lock()
		delete(activeTranscribe, id)
		transcribeMu.Unlock()
	}, nil
}

type service struct {
	Effort       string             `json:"effort,omitempty"`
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

// A new key for a preset is checked locally, before even a model-list request.
// An explicitly custom endpoint may use keys issued by another service.
func otherProviders(m service) []string {
	if !core.ProviderOf(m.Provider).Main || m.Key == "" {
		return nil
	}
	guesses := core.GuessKey(m.Key)
	if slices.Contains(guesses, m.Provider) {
		return nil
	}
	var names []string
	for _, id := range guesses {
		if p := core.ProviderOf(id); p.Main {
			names = append(names, p.ChatTitle())
		}
	}
	return names
}

func draftNotice(r request) core.ModelNotice {
	if r.Value == "asr" {
		a := r.ASR
		return (core.ASRSettings{Provider: a.Provider, BaseURL: a.URL, Model: a.Model}).Notice()
	}
	m := r.LLM
	return textNotice(core.LLMService{Provider: m.Provider, API: m.API, BaseURL: strings.TrimRight(strings.TrimSpace(m.URL), "/"), Model: strings.TrimSpace(m.Model)})
}

// Compare only the shape of a pasted key and the host typed into the editor.
// This never contacts any service or exposes a saved key.
func modelHints(r request) core.F {
	v := r.LLM
	if r.Value == "asr" {
		v = r.ASR
	}
	host := core.GuessURL(v.URL)
	recipient := v.Provider
	if recipient == "custom" {
		recipient = host
	}
	guesses := core.GuessKey(v.Key)
	if recipient == "" || slices.Contains(guesses, recipient) {
		guesses = nil
	}
	p := core.ProviderOf(v.Provider)
	info := core.F{"guesses": append([]string{}, guesses...), "host": host, "keyPage": core.ProviderOf(recipient).KeyURL, "needKey": p.NeedKey}
	if r.Value == "asr" {
		a := core.ASRSettings{Provider: v.Provider, BaseURL: v.URL, Model: strings.TrimSpace(v.Model)}
		info["languageSupport"] = core.ASRLanguageSupport(a, core.LoadSettings().Language)
		info["manualASR"] = p.ManualASR != "" && p.AtDefault(v.URL)
	}
	return info
}

func config() core.F {
	s := core.LoadSettings()
	asr := viewService("", "", "")
	audioPresets := []service{}
	for _, p := range core.Providers() {
		if p.ASR && p.Where == "cloud" {
			audioPresets = append(audioPresets, service{Provider: p.ID, Title: p.Name, URL: p.BaseURL, Model: p.ManualASR, Reach: core.ReachOf(p, p.BaseURL, "")})
		}
	}
	if p := core.ProviderOf(s.ASR.Provider); s.ASR.Provider == "custom" || (p.Where == "cloud" && p.ASR) {
		base := s.ASR.BaseURL
		if base == "" {
			base = p.BaseURL
		}
		asr = viewService(base, s.ASR.Model, s.ASR.APIKey)
		asr.Provider, asr.Title = p.ID, core.ASRName(s.ASR)
		n := s.ASR.Notice()
		asr.Reach, asr.Consent = n.Reach, n.Accepted(s.ASR.Consent)
	}
	list := []service{}
	hosts := []string{}
	for _, v := range s.LLMs {
		m := s.With(v)
		item := viewService(m.BaseURL, m.Model, m.APIKey)
		item.Effort = v.ReasoningEffort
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
		presets = append(presets, service{Provider: id, Title: p.ChatTitle(), Maker: p.Maker, URL: p.BaseURL, Reach: core.ReachOf(p, p.BaseURL, "")})
	}
	if core.TinySelected(s.ASR) {
		asr.Provider, asr.Model = "builtin", core.TinyModel
	}
	return core.F{
		"tinyAvailable": core.NewTiny != nil, "tinySelected": core.TinySelected(s.ASR), "tinyReady": core.TinySelected(s.ASR) && core.TinyReady(s.Language), "tinyHasPacks": core.TinyHasPacks(), "hub": s.ModelHub,
		"asrPresets":      audioPresets,
		"language":        core.CanonicalLanguage(s.Language),
		"languages":       core.RecognitionLanguages(),
		"languageSupport": core.ASRLanguageSupport(s.ASR, s.Language),
		"systemLocale":    core.SystemLocale(s.Language),
		"asr":             asr,
		"privacy":         s.ModelPrivacy(),
		"disableSystem":   s.ASR.DisableSystem,
		"llm":             forUse(core.UseNotes),
		"ask":             forUse(core.UseAsk),
		"insight":         forUse(core.UseInsight),
		"services":        list,
		"presets":         presets,
		"uses":            s.LLMUses,
		"backup":          s.LLMBackup,
		"liveNotesModel":  core.LiveNotesModel(s),
		"liveModel":       core.LiveModel(),
		"owner":           s.OwnerName,
		"aliases":         s.OwnerAliases,
		"autofix":         s.Autofix(),
	}
}

func modelAction(ctx context.Context, method string, r request) (any, error) {
	s := core.LoadSettings()
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	switch method {
	case "tinySelect":
		if core.NewTiny == nil {
			return nil, os.ErrInvalid
		}
		disableSystem := r.DisableSystem
		if core.WaveQueue {
			disableSystem = true
		}
		s.ASR = core.ASRSettings{Provider: "builtin", Model: core.TinyModel, DisableSystem: disableSystem}
	case "modelHub":
		if (core.NewTiny == nil && !core.WaveQueue) || !slices.Contains([]string{"", "mirror", "huggingface"}, r.Value) {
			return nil, os.ErrInvalid
		}
		s.ModelHub = r.Value
	case "llmLocal":
		// No API keys, saved addresses, user text or microphone data are used
		// for discovery. Picking a result opens the ordinary custom editor.
		found := core.DetectLocal(ctx, "ollama", "llamacpp", "lmstudio")
		return nearbyModels(found), nil
	case "recordingLanguage":
		if !slices.ContainsFunc(core.RecognitionLanguages(), func(l core.RecognitionLanguage) bool { return l.ID == r.Value }) {
			return nil, os.ErrInvalid
		}
		s.Language = r.Value
	case "llmMove":
		i := slices.IndexFunc(s.LLMs, func(v core.LLMService) bool { return v.ID == r.ID })
		if i < 1 || (r.Index != 1 && r.Index != -1) || i+r.Index < 1 || i+r.Index >= len(s.LLMs) {
			return nil, os.ErrInvalid
		}
		j := i + r.Index
		s.LLMs[i], s.LLMs[j] = s.LLMs[j], s.LLMs[i]
	case "llmSave", "llmTest", "llmList":
		m := r.LLM
		if len(otherProviders(m)) > 0 {
			return nil, i18n.Error("API Key 无效")
		}
		if !slices.Contains([]string{"", "low", "high", "max"}, m.Effort) {
			return nil, os.ErrInvalid
		}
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
		v := core.LLMService{ReasoningEffort: m.Effort, ID: m.ID, Provider: m.Provider, Model: m.Model, BaseURL: m.URL, Name: strings.TrimSpace(m.Name), APIKey: m.Key, API: m.API}
		if v.ID == "" {
			v.ID = core.NewServiceID()
		} else if !slices.ContainsFunc(s.LLMs, func(old core.LLMService) bool { return old.ID == v.ID }) {
			return nil, os.ErrInvalid
		}
		if !m.Clear && v.APIKey == "" && m.Saved {
			// A changed path can be another tenant on the same host.
			for _, previous := range s.LLMs {
				if previous.ID == v.ID && previous.Provider == v.Provider && strings.TrimRight(s.With(previous).BaseURL, "/") == v.BaseURL {
					v.APIKey = previous.APIKey
				}
			}
		}
		if method == "llmTest" {
			_, _, err := core.TestLLM(ctx, s.With(v))
			return true, err
		}
		if method == "llmList" {
			models, err := core.ListModels(ctx, v.Service(), v.BaseURL, v.APIKey)
			if err != nil {
				return nil, err
			}
			if len(models.Chat) == 0 {
				return nil, i18n.Error("未找到对话模型")
			}
			choices := make([]core.F, 0, len(models.Chat))
			for _, model := range models.Chat {
				choices = append(choices, core.F{"id": model.ID, "label": model.Label, "reach": core.ReachOf(v.Service(), v.BaseURL, model.ID)})
			}
			return choices, nil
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
			m.Reach = core.ReachOf(p, m.URL, "")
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
	if core.WaveQueue && (!core.AllowedWaveURL(v.URL) || u.Scheme == "http" && v.Provider != "custom") {
		return i18n.Error("公网地址须使用 HTTPS")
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
			// A changed path can be another tenant on the same host.
			for _, previous := range s.LLMs {
				if previous.ID == v.ID && previous.Provider == v.Provider && strings.TrimRight(s.With(previous).BaseURL, "/") == v.BaseURL {
					v.APIKey = previous.APIKey
				}
			}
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
func transcribe(ctx context.Context, rec *core.Recording, r request) (any, error) {
	if rec.IsSilentSample() {
		return nil, core.ErrSilentSample
	}
	release, err := claimTranscribe(rec.ID)
	if err != nil {
		return nil, err
	}
	defer release()
	s := core.LoadSettings()
	a := s.ASR
	tiny := core.TinySelected(a)
	p := core.ProviderOf(a.Provider)
	if !tiny && ((a.Provider != "custom" && !(p.Where == "cloud" && p.ASR)) || a.BaseURL == "") {
		return nil, i18n.Error("未设置转写服务")
	}
	wav := filepath.Join(core.RecDir(rec.ID), "audio.wav")
	if fi, err := os.Stat(wav); rec.AudioFile != "audio.wav" || err != nil || !fi.Mode().IsRegular() {
		return nil, i18n.Error("无法读取此音频")
	}
	var result core.Transcript
	if tiny {
		result, err = core.TinyTranscribe(ctx, wav, s.Language, r.report)
	} else {
		result, err = core.RecognizeService(ctx, a, wav, s.Language, false, func(done, total int) { r.report(float64(done) / float64(max(1, total))) })
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var lines []core.Line
	for _, seg := range result.Segments {
		lines = append(lines, core.Line{Start: seg.Start, End: seg.End, Speaker: -1, Text: seg.Text})
	}
	lines = validLines(lines, rec.Duration)
	if err != nil || len(lines) == 0 {
		// This direct path delegates retries to ArkUI's Mandarin-only engine.
		// Never fall back to Mandarin when a specific non-Mandarin pack is missing.
		lang := core.CanonicalLanguage(s.Language)
		code, isMissing := core.TinyMissingCode(err)
		specificForeignMissing := tiny && isMissing && code != "" && !(code == "zh" && !core.TinyHasPacks())
		if !r.Enabled && r.CanFallback && !a.DisableSystem && !specificForeignMissing && (lang == core.AutoLanguage || lang == "Chinese") {
			return core.F{"system": true}, nil
		}
		if tiny && len(result.Gaps) > 0 && core.GetRec(rec.ID) != nil {
			_ = core.SaveASRGaps(rec.ID, result.Gaps)
		}
		if err != nil {
			if tiny {
				return nil, err
			}
			return nil, i18n.Error("转写失败")
		}
		return nil, i18n.Error("录音中未识别到语音")
	}
	firstLines.Lock()
	defer firstLines.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if core.GetRec(rec.ID) == nil {
		return nil, i18n.Error("录音不存在")
	}
	if !r.Enabled && len(core.GetLines(rec.ID)) != 0 {
		return nil, i18n.Error("原文已变化，请重试")
	}
	if err := core.WriteTranscript(filepath.Join(core.RecDir(rec.ID), "asr"), "audio", result); err != nil {
		return nil, err
	}
	if err := saveLines(rec.ID, lines); err != nil {
		return nil, err
	}
	if err := core.SaveASRGaps(rec.ID, result.Gaps); err != nil {
		return nil, err
	}
	return core.F{"system": false, "gapNotice": core.ASRGapNotice(rec.ID)}, nil
}

func waitingForASR(rec *core.Recording) bool {
	return !rec.IsSilentSample() && rec.AudioFile != "" && ((rec.Status == "ready" && rec.Stages["transcribe"] == "skipped") ||
		(rec.Status == "failed" && rec.Stage == "transcribe" && len(core.GetLines(rec.ID)) == 0))
}

// Only enqueue the list that was shown, and only under its confirmed recipient.
// A newly imported transcript or a later recording is never included implicitly.
func processAudio(ctx context.Context, r request) (int, error) {
	s := core.LoadSettings()
	n := s.ASR.Notice()
	if _, offline := core.Speech.(core.OfflineSpeech); offline || core.WaveQueue {
		llm := config()["llm"].(service)
		if llm.Consent != r.LLM.Consent || llm.Destinations != r.LLM.Destinations {
			return 0, i18n.Error("设置已变化，请重试")
		}
	}
	if s.ASR.Provider == "builtin" && r.Value == "offline" {
		if !(core.TinySelected(s.ASR) && core.TinyReady(s.Language)) && !core.HasOfflineASR(ctx, s.Language) {
			return 0, i18n.Error("系统转写不可用")
		}
	} else if n.Scope == "" || s.ASR.Consent != n.Scope || r.Value != n.Scope {
		return 0, i18n.Error("请确认录音的发送范围")
	}
	for _, id := range r.Values {
		rec := core.GetRec(id)
		if rec == nil || !waitingForASR(rec) || len(core.GetLines(id)) != 0 {
			return 0, i18n.Error("原文已变化，请重试")
		}
	}
	for i, id := range r.Values {
		if err := core.Requeue(id, "transcribe"); err != nil {
			return i, err
		}
	}
	return len(r.Values), nil
}

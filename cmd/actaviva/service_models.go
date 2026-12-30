package main

// The model settings: which service writes notes and answers, which one
// transcribes, the services found on this Mac, and their models, the
// built-in transcription's downloaded from here. Keys never come back to the
// page; a saved one is named by its last four characters.

import (
	"actaviva/internal/i18n"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
	"actaviva/modules/speech"
)

// LLMInput is an AI service in the form: a new one, or a change to the one
// with its ID. An empty key keeps the saved one, as long as the address does.
type LLMInput struct {
	ID              string `json:"id"`
	Provider        string `json:"provider"`
	Name            string `json:"name"`
	API             string `json:"api"`
	BaseURL         string `json:"base_url"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
	APIKey          string `json:"api_key"`
	Consent         string `json:"consent"`
}

// ASRInput keeps a saved key only if the transcription address still matches.
type ASRInput struct {
	Consent  string `json:"consent"`
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
	ClearKey bool   `json:"clear_key"`
}

// Only a preset at its original address can share a key between services.
// Remove legacy copies of keys saved for custom or overridden addresses.
func remember(s *core.Settings) {
	if s.Keys == nil {
		s.Keys = map[string]string{}
	}
	delete(s.Keys, "custom")
	keep := func(id, base, key string) {
		if key == "" {
			return
		}
		if !core.ProviderOf(id).AtDefault(base) {
			if s.Keys[id] == key {
				delete(s.Keys, id)
			}
		} else if s.Keys[id] == "" {
			s.Keys[id] = key
		}
	}
	for _, v := range s.LLMs {
		keep(v.Provider, v.BaseURL, v.APIKey)
	}
	keep(s.ASR.Provider, s.ASR.BaseURL, s.ASR.APIKey)
}

// The notice and the saved service must use exactly the same destination.
func destinationOf(in LLMInput) core.LLMService {
	p := core.ProviderOf(in.Provider)
	v := core.LLMService{ID: in.ID, Provider: p.ID, Name: strings.TrimSpace(in.Name), BaseURL: core.FixBase(in.BaseURL),
		Model: strings.TrimSpace(in.Model), ReasoningEffort: in.ReasoningEffort}
	if p.Where == "custom" && in.API == "anthropic" {
		v.API = "anthropic"
	}
	if v.BaseURL == "" {
		v.BaseURL = p.BaseURL
	}
	return v
}

func (Library) LLMNotice(provider, api, base, model string) core.ModelNotice {
	return destinationOf(LLMInput{Provider: provider, API: api, BaseURL: base, Model: model}).Notice()
}

// serviceOf is the service in the form, with the key it is used with.
func serviceOf(s *core.Settings, in LLMInput) core.LLMService {
	remember(s)
	v := destinationOf(in)
	v.APIKey = strings.TrimSpace(in.APIKey)
	if v.APIKey == "" || strings.HasPrefix(v.APIKey, "•") {
		v.APIKey = s.KeyFor(v)
	}
	return v
}

func applyASR(s *core.Settings, in ASRInput) {
	remember(s)
	p := core.ProviderOf(in.Provider)
	if !p.ASR {
		p = core.ProviderOf("omlx")
	}
	a := core.ASRSettings{Provider: p.ID, DisableSystem: s.ASR.DisableSystem, Consent: in.Consent}
	a.BaseURL = strings.TrimSpace(in.BaseURL)
	if a.BaseURL == "" {
		a.BaseURL = p.BaseURL
	}
	a.Model = strings.TrimSpace(in.Model)
	a.APIKey = strings.TrimSpace(in.APIKey)
	switch {
	case in.ClearKey:
		a.APIKey = ""
		if p.AtDefault(a.BaseURL) {
			delete(s.Keys, p.ID)
		}
	case a.APIKey == "" || strings.HasPrefix(a.APIKey, "•"):
		a.APIKey = s.ASRKey(p, a.BaseURL)
	case p.AtDefault(a.BaseURL):
		s.Keys[p.ID] = a.APIKey
	}
	s.ASR = a
}

// SaveLLM adds an AI service, or changes the one with its ID.
//
// The first one writes the notes of what was transcribed without one.
func (Library) SaveLLM(in LLMInput) (PublicSettings, error) {
	if in.Consent == "" || in.Consent != destinationOf(in).Notice().Scope {
		return PublicSettings{}, i18n.Error("请确认大模型的使用范围")
	}
	return changeLLMs(func(s *core.Settings) error {
		v := serviceOf(s, in)
		v.Consent = in.Consent
		if v.ID == "" {
			v.ID = core.NewServiceID()
		}
		if v.Service().AtDefault(v.BaseURL) && v.APIKey != "" && in.APIKey != "" {
			s.Keys[v.Provider] = v.APIKey // transcription may use it too
		}
		s.PutService(v)
		return nil
	})
}

// RemoveLLM removes an AI service with its key; what went to it goes to the
// default.
func (Library) RemoveLLM(id string) (PublicSettings, error) {
	return changeLLMs(func(s *core.Settings) error {
		if !s.DropService(id) {
			return errNoService
		}
		return nil
	})
}

// SortLLMs puts the AI services in order; the first is the default.
func (Library) SortLLMs(ids []string) (PublicSettings, error) {
	return changeLLMs(func(s *core.Settings) error { s.SortServices(ids); return nil })
}

// SetLLMUse gives a use ("notes", "ask" or "insight") a service of its own,
// or, with "", the default.
func (Library) SetLLMUse(use, id string) (PublicSettings, error) {
	return changeLLMs(func(s *core.Settings) error {
		if !slices.Contains(core.LLMUses, use) {
			return i18n.Error("未知的用途")
		}
		if id == "" {
			delete(s.LLMUses, use)
			return nil
		}
		if !slices.ContainsFunc(s.LLMs, func(v core.LLMService) bool { return v.ID == id }) {
			return errNoService
		}
		s.LLMUses[use] = id
		return nil
	})
}

// SetLLMBackup says whether the next service is asked when one can't answer.
func (Library) SetLLMBackup(on bool) (PublicSettings, error) {
	return changeLLMs(func(s *core.Settings) error { s.LLMBackup = on; return nil })
}

var errNoService = i18n.Error("大模型服务不存在")

// changeLLMs saves a change to the AI services.
func changeLLMs(fn func(*core.Settings) error) (PublicSettings, error) {
	had := core.RouteFor(core.UseNotes).Ready()
	saved, err := core.UpdateSettingsChecked(fn)
	if err != nil {
		return PublicSettings{}, err
	}
	liveSummaryChanged(saved.LiveSummary().Selection)
	if !had && core.RouteFor(core.UseNotes).Ready() {
		core.WriteMissingNotes()
	}
	return publicSettings(), nil
}

// SaveASR saves which service transcribes. Where the app has no speech
// engine, the built-in transcription can't be chosen.
func (l Library) SaveASR(in ASRInput) (PublicSettings, error) {
	n := l.ASRNotice(in.Provider, in.BaseURL, in.Model)
	if n.Reach.Where == "invalid" {
		return PublicSettings{}, i18n.Error("地址无效")
	}
	if in.Consent != n.Scope {
		return PublicSettings{}, i18n.Error("请确认录音的发送范围")
	}
	if in.Provider == "builtin" {
		model := strings.TrimSpace(in.Model)
		current := core.LoadSettings().ASR
		available := engine != nil
		if model == core.TinyModel {
			available = core.NewTiny != nil
		}
		if !available && (current.Provider != "builtin" || current.Model != model) {
			return PublicSettings{}, errNoEngine
		}
	}
	saved, err := core.UpdateSettings(func(s *core.Settings) { applyASR(s, in) })
	if err != nil {
		return PublicSettings{}, err
	}
	previewSettingsChanged(saved.ASR)
	return publicSettings(), nil
}

// SetSystemASR changes only the offline backup, never the primary service.
func (Library) SetSystemASR(enabled bool) (PublicSettings, error) {
	s, err := core.UpdateSettings(func(s *core.Settings) { s.ASR.DisableSystem = !enabled })
	if err != nil {
		return PublicSettings{}, err
	}
	previewSettingsChanged(s.ASR)
	return publicSettings(), nil
}

// The sidebar polls frequently. When there is no selected service, remember
// the check instead of starting Windows PowerShell for every refresh. Actual
// transcription and the settings page always check the current installation.
var offlineStatus struct {
	sync.Mutex
	locale string
	ready  bool
	at     time.Time
}

func systemReady(language string) bool {
	if core.SystemASR == nil {
		return false
	}
	offlineStatus.Lock()
	defer offlineStatus.Unlock()
	locale := core.SystemLocale(language)
	if offlineStatus.locale != locale || time.Since(offlineStatus.at) > 5*time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		state, err := core.SystemASR.Status(ctx, locale, false)
		offlineStatus.locale, offlineStatus.ready, offlineStatus.at = locale, err == nil && state == "ready", time.Now()
	}
	return offlineStatus.ready
}

// SystemASRStatus only checks for installed offline support unless the user
// explicitly selects Download or Allow. A probe never reads a recording.
func (Library) SystemASRStatus(ctx context.Context, language string, prepare bool) string {
	if core.SystemASR == nil {
		return "unavailable"
	}
	timeout := 12 * time.Second
	if prepare {
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	locale := core.SystemLocale(language)
	state, err := core.SystemASR.Status(ctx, locale, prepare)
	offlineStatus.Lock()
	offlineStatus.locale, offlineStatus.ready, offlineStatus.at = locale, err == nil && state == "ready", time.Now()
	offlineStatus.Unlock()
	if err != nil {
		return "failed"
	}
	return state
}

// TestResult says whether a service answered.
type TestResult struct {
	OK      bool    `json:"ok"`
	Seconds float64 `json:"seconds"`
	Reply   string  `json:"reply"`
	Error   string  `json:"error"`
}

func tenths(s float64) float64 { return float64(int(s*10+0.5)) / 10 }

// TestLLM tries the AI settings in the form without saving them.
func (Library) TestLLM(ctx context.Context, in LLMInput) TestResult {
	s := core.LoadSettings()
	secs, reply, err := core.TestLLM(ctx, s.With(serviceOf(&s, in)))
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	return TestResult{OK: true, Seconds: tenths(secs), Reply: reply}
}

// TestASR transcribes a short audio clip with the transcription settings in
// the form. The built-in one first downloads its model, as a recording's
// first use of it would, without the test's time limit.
func (Library) TestASR(ctx context.Context, in ASRInput) TestResult {
	s := core.LoadSettings()
	applyASR(&s, in)
	if s.ASR.Provider == "builtin" && engine != nil {
		if m, ok := speechModel(s.ASR.Model); ok && !m.Present {
			if err := fetch(ctx, m.ID, nil); err != nil {
				return TestResult{Error: speechError(err).Error()}
			}
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	secs, text, err := core.TestASR(cctx, s.ASR)
	if err != nil {
		return TestResult{Error: firstLine(err.Error())}
	}
	return TestResult{OK: true, Seconds: tenths(secs), Reply: text}
}

func firstLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.Contains(l, "error") || strings.Contains(l, "HTTP") {
			return cut(l, 160)
		}
	}
	return cut(lines[len(lines)-1], 160)
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Providers are the services the settings offer.
func (Library) Providers() []core.Provider { return core.Providers() }

// RecognitionLanguages are the recognition language choices in display order.
func (Library) RecognitionLanguages() []core.RecognitionLanguage { return core.RecognitionLanguages() }

// ASRLanguageNote previews an unsaved model without querying the service or changing consent.
func (Library) ASRLanguageNote(provider, model, language string) string {
	a := core.ASRSettings{Provider: provider, Model: strings.TrimSpace(model)}
	return core.ASRLanguageSupport(a, language).Note
}

// DetectServices finds the model services running on this Mac.
func (Library) DetectServices(ctx context.Context) []core.Found {
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	return core.DetectLocal(cctx)
}

// ModelsResult is a service's models, or why it gave none.
type ModelsResult struct {
	core.ModelList
	Error string `json:"error"`
	// BaseURL is the address that answered, for a service of the user's own.
	BaseURL string `json:"base_url"`
}

// ListModels asks a service for its models; without a key typed in, the saved one is used.
func (Library) ListModels(ctx context.Context, provider, baseURL, key string) ModelsResult {
	s := core.LoadSettings()
	remember(&s)
	key = strings.TrimSpace(key)
	if key == "" || strings.HasPrefix(key, "•") {
		key = s.ASRKey(core.ProviderOf(provider), strings.TrimSpace(baseURL))
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	list, err := core.ListASRModels(cctx, core.ProviderOf(provider), strings.TrimSpace(baseURL), key)
	out := ModelsResult{ModelList: list}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// LLMModels asks the AI service in the form for its models. BaseURL is the
// address that answered, which may be the one given with /v1 at its end.
func (Library) LLMModels(ctx context.Context, in LLMInput) ModelsResult {
	s := core.LoadSettings()
	v := serviceOf(&s, in)
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	list, base, err := core.FindModels(cctx, v.Service(), v.BaseURL, v.APIKey)
	out := ModelsResult{ModelList: list, BaseURL: base}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// ASRNotice previews the exact destination used by SaveASR.
func (Library) ASRNotice(provider, baseURL, model string) core.ModelNotice {
	return (core.ASRSettings{Provider: provider, BaseURL: baseURL, Model: model}).Notice()
}

// GuessKey names the services a pasted key may belong to.
func (Library) GuessKey(key string) []string { return core.GuessKey(key) }

// GuessURL names the service an address belongs to, "" for none.
func (Library) GuessURL(address string) string { return core.GuessURL(address) }

// OpenKeyPage opens, in the browser, the page where a service hands out keys.
func (Library) OpenKeyPage(provider string) error {
	p := core.ProviderOf(provider)
	if p.KeyURL == "" {
		return i18n.Error("该服务未提供 API Key 页面")
	}
	return mygo.Shell.OpenExternal(p.KeyURL)
}

// MARK: - The built-in transcription's models

// SpeechModels are the models of the built-in transcription.
type SpeechModels struct {
	// Packs lists shared physical downloads once. Suggested is the pack ID for the selected language or system locale.
	Packs     []SpeechModel `json:"packs"`
	Suggested string        `json:"suggested"`
	// Available only describes recognition. Voice features require the separate Apple engine.
	Available bool `json:"available"`
	// Default is the model a recording uses when the settings name none.
	Default string        `json:"default"`
	Models  []SpeechModel `json:"models"`
}

// SpeechModel is a model of the built-in transcription: the room it takes,
// whether it is on this Mac, and how its download goes.
type SpeechModel struct {
	// Name is what the settings call it ("0.6B"), ID its repository, Label
	// what the page does ("标准"), "" for a model only the settings name.
	Name  string `json:"name"`
	ID    string `json:"id"`
	Label string `json:"label"`
	// Size is what it takes on this Mac, or about what it will once there.
	Size     int64         `json:"size"`
	Present  bool          `json:"present"`
	Download ModelDownload `json:"download"`
}

// ModelDownload is how the download of a model of the speech engine goes.
// State is "downloading" (Fraction of it done), "done" or "failed"; "" is
// none, or one stopped.
type ModelDownload struct {
	ID       string  `json:"id"`
	State    string  `json:"state"`
	Fraction float64 `json:"fraction"`
	// Stoppable is a download the settings started, which they can stop.
	Stoppable bool `json:"stoppable"`
}

// SpeechDownload is sent as a model of the speech engine downloads, from the
// settings or on a recording's first use of it: as it starts, goes and ends.
var SpeechDownload = mygo.NewEvent[ModelDownload]("speech:download")

var errNoEngine = i18n.Error("此电脑不支持内置转写")

// fetches are the downloads going on and the last ones that failed, by
// model ID, and the downloads the settings started, to stop them.
var fetches = struct {
	sync.Mutex
	state map[string]ModelDownload
	stop  map[string]*context.CancelFunc
}{state: map[string]ModelDownload{}, stop: map[string]*context.CancelFunc{}}

// tell keeps how a model's download goes and sends it to the page.
func tell(d ModelDownload) {
	fetches.Lock()
	_, d.Stoppable = fetches.stop[d.ID]
	if d.State == "downloading" || d.State == "failed" {
		fetches.state[d.ID] = d
	} else {
		delete(fetches.state, d.ID)
	}
	fetches.Unlock()
	_ = SpeechDownload.Broadcast(d)
}

// downloaded follows the engine's downloads (Engine.OnDownload). One
// canceled, or stopped by the call it was for, is none.
func downloaded(d speech.Downloading) {
	m := ModelDownload{ID: d.Model, Fraction: d.Fraction}
	switch {
	case d.Error == "" && d.Done:
		m.State = "done"
	case d.Error == "":
		m.State = "downloading"
	case d.Error != "canceled" && d.Error != "stopped":
		m.State = "failed"
	}
	tell(m)
}

// speechModel is the engine's transcription model the settings name, by its
// name or its repository; "" is the default one.
func speechModel(name string) (speech.Model, bool) {
	if name = strings.TrimSpace(name); name == "" {
		name = speech.DefaultModel
	}
	for _, m := range engine.Models() {
		if m.Use == speech.Recognition && (strings.EqualFold(m.Name, name) || m.ID == name) {
			return m, true
		}
	}
	return speech.Model{}, false
}

// fetch downloads a model of the engine and tells the page from the start,
// while the voice activity model a transcription model needs comes first,
// or a download a recording started is waited for. The engine's own news of
// it arrives after Download returns, ending as this ends it.
func fetch(ctx context.Context, id string, stop *context.CancelFunc) error {
	fetches.Lock()
	d := fetches.state[id]
	fetches.Unlock()
	if d.State != "downloading" {
		d = ModelDownload{ID: id, State: "downloading"}
	}
	tell(d)
	var err error
	if core.IsTinyPack(id) {
		err = core.DownloadTinyPack(ctx, id, core.LoadSettings().ModelHub, func(f float64) { tell(ModelDownload{ID: id, State: "downloading", Fraction: f}) })
	} else {
		err = engine.Download(ctx, id)
	}
	fetches.Lock()
	if stop != nil && fetches.stop[id] == stop {
		delete(fetches.stop, id)
	}
	fetches.Unlock()
	end := ModelDownload{ID: id, State: "done", Fraction: 1}
	switch {
	case ctx.Err() != nil:
		end = ModelDownload{ID: id}
	case err != nil:
		end = ModelDownload{ID: id, State: "failed"}
	}
	tell(end)
	return err
}

// speechLabels are the models the settings offer: one that is quick to
// download and one that hears better. Others work when the settings name them.
var speechLabels = map[string]string{"0.6B": "标准", "1.7B-4bit": "高精度"}

func speechLabel(name string) string {
	if speechLabels[name] == "" {
		return ""
	}
	return tr(speechLabels[name])
}

// SaveModelHub saves where the built-in transcription's models download from.
func (Library) SaveModelHub(hub string) (PublicSettings, error) {
	if hub != "" && hub != "huggingface" && hub != "mirror" {
		return PublicSettings{}, i18n.Error("下载源不存在")
	}
	if _, err := core.UpdateSettings(func(s *core.Settings) { s.ModelHub = hub }); err != nil {
		return PublicSettings{}, err
	}
	if engine != nil {
		engine.SetHub(hubOf(hub))
	}
	return publicSettings(), nil
}

// SpeechModels lists the built-in transcription's models.
func (Library) SpeechModels() SpeechModels {
	out := SpeechModels{Available: engine != nil || core.NewTiny != nil, Default: speech.DefaultModel, Models: []SpeechModel{}, Packs: []SpeechModel{}}
	if core.NewTiny != nil {
		if engine == nil {
			out.Default = core.TinyModel
		}
		locale := i18n.Lang()
		if tags := mygo.App.PreferredLanguages(); len(tags) > 0 {
			locale = tags[0]
		}
		lang := core.LoadSettings().Language
		light := SpeechModel{Name: core.TinyModel, ID: core.TinyModel, Label: tr("轻量")}
		for _, pack := range core.TinyPacks(lang, locale) {
			fetches.Lock()
			d := fetches.state[pack.File]
			d.ID = pack.File
			_, d.Stoppable = fetches.stop[pack.File]
			fetches.Unlock()
			m := SpeechModel{Name: pack.File, ID: pack.File, Label: pack.Label, Size: pack.Size, Present: pack.Present, Download: d}
			out.Packs = append(out.Packs, m)
			if pack.Recommended {
				out.Suggested = m.ID
				light.Size = m.Size
				light.Download = d
			}
			if pack.Present && (pack.Recommended || core.NormalizeLanguage(lang) == "") {
				light.Present = true
			}
		}
		out.Models = append(out.Models, light)
	}
	if engine == nil {
		return out
	}
	ms := engine.Models()
	named := ""
	if a := core.LoadSettings().ASR; a.Provider == "builtin" {
		if m, ok := speechModel(a.Model); ok {
			named = m.ID
		}
	}
	fetches.Lock()
	defer fetches.Unlock()
	for _, m := range ms {
		if m.Use != speech.Recognition || speechLabels[m.Name] == "" && m.ID != named {
			continue
		}
		size := m.Size
		if m.Present && m.Bytes > 0 {
			size = m.Bytes
		}
		d := fetches.state[m.ID]
		d.ID = m.ID
		_, d.Stoppable = fetches.stop[m.ID]
		out.Models = append(out.Models, SpeechModel{Name: m.Name, ID: m.ID, Label: speechLabel(m.Name), Size: size, Present: m.Present, Download: d})
	}
	return out
}

// DownloadSpeechModel starts downloading a model of the built-in
// transcription, by its name, unless it is on this Mac or on its way.
// SpeechDownload tells how it goes; StopSpeechDownload stops it.
func (Library) DownloadSpeechModel(name string) error {
	id := name
	if !core.IsTinyPack(name) {
		if engine == nil {
			return errNoEngine
		}
		m, ok := speechModel(name)
		if !ok {
			return i18n.Error("模型不存在")
		}
		if m.Present {
			return nil
		}
		id = m.ID
	} else if core.NewTiny == nil {
		return errNoEngine
	}
	ctx, cancel := context.WithCancel(context.Background())
	stop := &cancel
	fetches.Lock()
	if _, going := fetches.stop[id]; going {
		fetches.Unlock()
		cancel()
		return nil
	}
	fetches.stop[id] = stop
	fetches.Unlock()
	go func() {
		defer cancel()
		_ = fetch(ctx, id, stop)
	}()
	return nil
}

// StopSpeechDownload stops a download DownloadSpeechModel started.
func (Library) StopSpeechDownload(name string) {
	id := name
	if !core.IsTinyPack(name) {
		if engine == nil {
			return
		}
		m, ok := speechModel(name)
		if !ok {
			return
		}
		id = m.ID
	}
	fetches.Lock()
	stop := fetches.stop[id]
	fetches.Unlock()
	if stop != nil {
		(*stop)()
	}
}

// DeleteTinyPack removes only the named language pack. A recording that
// already holds its model in memory may finish without a second download.
func (Library) DeleteTinyPack(file string) error {
	if core.NewTiny == nil {
		return errNoEngine
	}
	fetches.Lock()
	defer fetches.Unlock()
	if fetches.stop[file] != nil {
		return i18n.Error("正在下载")
	}
	if err := core.DeleteTinyPack(file); err != nil {
		return err
	}
	delete(fetches.state, file)
	return nil
}

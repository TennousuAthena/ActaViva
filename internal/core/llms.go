package core

// The AI services: several can be set up at once, the first of them the
// default. Notes, answers and insights may each go to one of their own, and,
// where the user turned that on, to the next one when theirs can't answer.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// LLMService is one AI service the user set up. A service can be there more
// than once, with other models.
type LLMService struct {
	ID string `json:"id"`
	// Provider is one of Providers(); "custom" is one of the user's own.
	Provider string `json:"provider"`
	// Name is what the user calls it, "" for what it is called anyway.
	Name string `json:"name,omitempty"`
	// API is how to talk to a custom one: "anthropic", or "" for OpenAI's way.
	API             string `json:"api,omitempty"`
	BaseURL         string `json:"base_url,omitempty"`
	APIKey          string `json:"api_key,omitempty"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// Consent binds the disclosure accepted in the model editor to its
	// destination. A pre-existing service has no consent for live text.
	Consent string `json:"consent,omitempty"`
}

// ModelNotice is the disclosure displayed next to the save action. Scope
// excludes credentials and display names. Changing a URL, protocol, model or
// forwarding classification invalidates the old notice, even after a restart.
type ModelNotice struct {
	Reach Reach  `json:"reach"`
	Scope string `json:"scope"`
}

func (n ModelNotice) Accepted(consent string) string {
	if consent == n.Scope {
		return consent
	}
	return ""
}

// ASR approval is independent of text sharing. Remember only the service
// actually saved, never a test, an unrelated address or a previous model.
func (a ASRSettings) Notice() ModelNotice {
	p := ProviderOf(a.Provider)
	a.BaseURL, a.Model = strings.TrimSpace(a.BaseURL), strings.TrimSpace(a.Model)
	r := ReachOf(p, a.BaseURL, a.Model)
	if !p.ASR || p.ID != a.Provider || (p.Where == "custom" && a.BaseURL == "") {
		return ModelNotice{Reach: Reach{Where: "invalid"}}
	}
	if r.Where == "invalid" || (r.Where == "here" && r.Host == "") {
		return ModelNotice{Reach: r}
	}
	data, _ := json.Marshal([]any{"audio-v1", p.ID, ASREndpoint(a), ASRModel(a), r})
	sum := sha256.Sum256(data)
	return ModelNotice{Reach: r, Scope: hex.EncodeToString(sum[:])}
}

func (v LLMService) Notice() ModelNotice {
	p := v.Service()
	base := v.BaseURL
	if base == "" {
		base = p.BaseURL
	}
	r := ReachOf(p, base, v.Model)
	if !p.Chat {
		return ModelNotice{Reach: r}
	}
	if p.API != "claude-cli" {
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || strings.TrimSpace(v.Model) == "" {
			return ModelNotice{Reach: r}
		}
	}
	data, _ := json.Marshal([]any{"live-text-v1", p.ID, p.API, base, v.Model, r})
	sum := sha256.Sum256(data)
	return ModelNotice{Reach: r, Scope: hex.EncodeToString(sum[:])}
}

// What the AI is used for; each may have a service of its own (Settings.LLMUses).
const (
	UseNotes   = "notes"
	UseAsk     = "ask" // answers, and finding recordings by a description
	UseInsight = "insight"
)

// LLMUses are the uses, as the settings list them.
var LLMUses = []string{UseNotes, UseAsk, UseInsight}

// NewServiceID is an id for a service that is added.
func NewServiceID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Service is what the service is, with the way to talk to it that was
// picked for a custom one.
func (v LLMService) Service() Provider {
	p := ProviderOf(v.Provider)
	if p.Where == "custom" && v.API == "anthropic" {
		p.API = "anthropic"
	}
	return p
}

// Title is what the service is called: by the user, else by its brand or,
// for a custom one, by whose address it is.
func (v LLMService) Title() string {
	if v.Name != "" {
		return v.Name
	}
	p := ProviderOf(v.Provider)
	if p.Where != "custom" {
		return tr(p.ChatTitle())
	}
	if id := GuessURL(v.BaseURL); id != "" {
		return tr(ProviderOf(id).ChatTitle())
	}
	if h := hostOf(v.BaseURL); h != "" {
		return h
	}
	return tr(p.Name)
}

// hostOf is an address's host with its port, "" when it has none.
func hostOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func schemeOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Scheme
}

// KeyFor is the saved key that may go to an address: a preset service's to
// that service, a service's own to where it already goes. Another address
// needs its key typed in again, so none ends up with someone else.
func (s Settings) KeyFor(v LLMService) string {
	p := ProviderOf(v.Provider)
	base := v.BaseURL
	if base == "" {
		base = p.BaseURL
	}
	host := hostOf(base)
	for _, old := range s.LLMs {
		if old.ID == v.ID && old.APIKey != "" {
			was := old.BaseURL
			if was == "" {
				was = old.Service().BaseURL
			}
			if host != "" && hostOf(was) == host && schemeOf(was) == schemeOf(base) {
				return old.APIKey
			}
		}
	}
	if p.AtDefault(base) {
		return s.Keys[p.ID]
	}
	return ""
}

// With is how to ask a service: its address, key and model, with how
// requests are made from the settings.
func (s Settings) With(v LLMService) LLMSettings {
	p := v.Service()
	l := s.LLM
	l.Provider, l.Backend = p.ID, p.API
	l.BaseURL = v.BaseURL
	if l.BaseURL == "" {
		l.BaseURL = p.BaseURL
	}
	l.APIKey, l.Model, l.ReasoningEffort = v.APIKey, v.Model, v.ReasoningEffort
	l.UseOMLXKey = p.ID == "omlx" && v.APIKey == ""
	if p.API == "claude-cli" {
		l.ClaudeModel = v.Model
		if l.ClaudeModel == "" {
			l.ClaudeModel = "sonnet"
		}
	}
	return l
}

// gather has settings from before there could be several services say theirs
// as the first of them.
func (s *Settings) gather() {
	if s.LLMs != nil {
		return
	}
	l := s.LLM
	id := LLMProvider(l)
	if id == "" || l.Backend != "claude-cli" && strings.TrimSpace(l.BaseURL) == "" {
		return
	}
	if id == "custom" && l.UseOMLXKey {
		id = "omlx" // at another address
	}
	v := LLMService{ID: "main", Provider: id, BaseURL: l.BaseURL, APIKey: l.APIKey, Model: l.Model, ReasoningEffort: l.ReasoningEffort}
	if l.Backend == "claude-cli" {
		v.BaseURL, v.Model = "", l.ClaudeModel
	}
	if id == "custom" && l.Backend == "anthropic" {
		v.API = "anthropic"
	}
	s.LLMs = []LLMService{v}
}

// mirror keeps the default service where versions before 0.6 read the only one.
func (s *Settings) mirror() {
	switch {
	case s.LLMs == nil:
	case len(s.LLMs) == 0:
		s.LLM.Provider, s.LLM.Backend, s.LLM.BaseURL, s.LLM.APIKey, s.LLM.Model = "", "openai", "", "", ""
		s.LLM.UseOMLXKey = false
	default:
		s.LLM = s.With(s.LLMs[0])
	}
}

// PutService saves a service: in place of the one with its id, else last.
func (s *Settings) PutService(v LLMService) {
	if i := s.service(v.ID); i >= 0 {
		s.LLMs[i] = v
	} else {
		s.LLMs = append(s.LLMs, v)
	}
}

// DropService removes a service, with its key unless something else uses
// that, and gives what went to it to the default.
func (s *Settings) DropService(id string) bool {
	i := s.service(id)
	if i < 0 {
		return false
	}
	gone := s.LLMs[i]
	s.LLMs = slices.Delete(slices.Clone(s.LLMs), i, i+1)
	for use, to := range s.LLMUses {
		if to == id {
			delete(s.LLMUses, use)
		}
	}
	if s.ASR.Provider != gone.Provider && !slices.ContainsFunc(s.LLMs, func(v LLMService) bool { return v.Provider == gone.Provider }) {
		delete(s.Keys, gone.Provider)
	}
	return true
}

// SortServices puts the services in the order of ids; the first is the default.
func (s *Settings) SortServices(ids []string) {
	at := func(v LLMService) int {
		if i := slices.Index(ids, v.ID); i >= 0 {
			return i
		}
		return len(ids)
	}
	s.LLMs = slices.Clone(s.LLMs)
	slices.SortStableFunc(s.LLMs, func(a, b LLMService) int { return at(a) - at(b) })
}

func (s Settings) service(id string) int {
	return slices.IndexFunc(s.LLMs, func(v LLMService) bool { return v.ID == id })
}

// Route is the services a use goes through: its own first, then, with
// LLMBackup, the others in their order. One that couldn't answer isn't asked
// again by the same route, which lives as long as one piece of work.
type Route struct {
	mu   sync.Mutex
	list []LLMSettings
	at   int
}

// RouteFor is the route of a use, "" for the default service's.
func RouteFor(use string) *Route { return LoadSettings().route(use) }

func (s Settings) route(use string) *Route {
	r := &Route{}
	if len(s.LLMs) == 0 {
		return r
	}
	first := max(0, s.service(s.LLMUses[use]))
	order := []int{first}
	if s.LLMBackup {
		for i := range s.LLMs {
			if i != first {
				order = append(order, i)
			}
		}
	}
	for _, i := range order {
		if WaveQueue && !approvedWaveText(s.LLMs[i]) {
			return &Route{}
		}
		if l := s.With(s.LLMs[i]); LLMConfigured(l) {
			r.list = append(r.list, l)
		}
	}
	return r
}

// RouteTo is a route to one service only.
func RouteTo(l LLMSettings) *Route { return &Route{list: []LLMSettings{l}} }

// Ready tells whether there is a service to ask.
func (r *Route) Ready() bool { return len(r.list) > 0 }

func (r *Route) now() (int, LLMSettings) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.list) == 0 {
		return 0, LLMSettings{}
	}
	return r.at, r.list[r.at]
}

// past goes on to the service after the one at i, unless another request of
// the same work did already.
func (r *Route) past(i int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.at == i && i+1 < len(r.list) {
		r.at = i + 1
	}
}

// Settings are those of the service in use.
func (r *Route) Settings() LLMSettings {
	_, l := r.now()
	return l
}

// Label names the model in use, the one that answered last.
func (r *Route) Label() string { return LLMLabel(r.Settings()) }

type triesKey struct{}

// once has a request go out one time, without trying again: someone is
// waiting for a test's answer.
func once(ctx context.Context) context.Context { return context.WithValue(ctx, triesKey{}, 1) }

func tries(ctx context.Context) int {
	if n, ok := ctx.Value(triesKey{}).(int); ok {
		return n
	}
	return 3
}

// waitRetry waits before the next try, if there is one, longer each time.
func waitRetry(ctx context.Context, attempt int, step time.Duration) {
	if attempt+1 < tries(ctx) {
		sleepCtx(ctx, time.Duration(attempt+1)*step)
	}
}

// A live summary may have to wait behind a long note on a serial model.
// Keep the wait outside its response deadline and never serialize unrelated
// services. The notification carries neither settings nor recording data.
type modelAddress struct{ backend, url, model string }

func addressOf(l LLMSettings) modelAddress {
	return modelAddress{l.Backend, strings.TrimRight(l.BaseURL, "/"), l.Model}
}

var chats = struct {
	sync.Mutex
	notes   map[modelAddress]int
	changed chan struct{}
}{notes: make(map[modelAddress]int), changed: make(chan struct{})}

func chatRequest(ctx context.Context, l LLMSettings, system, user string, o ChatOptions) (string, error) {
	key := addressOf(l)
	if o.Notes {
		chats.Lock()
		chats.notes[key]++
		chats.Unlock()
		defer func() {
			chats.Lock()
			chats.notes[key]--
			if chats.notes[key] == 0 {
				delete(chats.notes, key)
			}
			notifyChatWaiters()
			chats.Unlock()
		}()
	}
	return chatWith(ctx, l, system, user, o)
}

// Caller holds chats.Mutex.
func notifyChatWaiters() { close(chats.changed); chats.changed = make(chan struct{}) }

func writingNotes(m LLMSettings) bool {
	chats.Lock()
	defer chats.Unlock()
	return chats.notes[addressOf(m)] > 0
}

// LiveSummaryWait returns nil when a batch can start. After a wake-up the
// caller rechecks the recipient and snapshots the latest confirmed turns.
// Only local models wait up front. A relay or cloud model may run both
// requests in parallel, so wait for notes only on a retry after a timeout.
func LiveSummaryWait(selection string, retry bool) <-chan struct{} {
	target, m := LoadSettings().liveSummary()
	if selection == "" || selection != target.Selection {
		return nil
	}
	chats.Lock()
	defer chats.Unlock()
	waitForNotes := target.Reach.Where == "here" || retry
	if len(llmGate) == cap(llmGate) || waitForNotes && chats.notes[addressOf(m)] > 0 {
		return chats.changed
	}
	return nil
}

// Chat asks a route's service; system carries the material, user the
// instruction. When that one can't answer, the next of the route is asked.
func Chat(ctx context.Context, r *Route, system, user string, o ChatOptions) (string, error) {
	if !r.Ready() {
		return "", ErrNoLLM
	}
	select {
	case llmGate <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() {
		chats.Lock()
		<-llmGate
		notifyChatWaiters()
		chats.Unlock()
	}()
	var first error
	for {
		i, l := r.now()
		more := i+1 < len(r.list)
		cctx := ctx
		if more && ctx.Value(triesKey{}) == nil {
			cctx = context.WithValue(ctx, triesKey{}, 2)
		}
		out, err := chatRequest(cctx, l, system, user, o)
		if err == nil {
			return out, nil
		}
		if first == nil {
			first = err
		}
		if !more || ctx.Err() != nil || !IsLLMError(err) {
			return "", first
		}
		logf("llm: %s couldn't answer (%v); asking the next service", LLMLabel(l), err)
		r.past(i)
	}
}

func hasClaude() bool {
	_, err := lookPath("claude")
	return err == nil
}

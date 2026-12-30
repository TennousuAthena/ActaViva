package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLiveOutlineHasEvidence(t *testing.T) {
	input := []LiveLine{{Index: 0, Text: "今天讨论产品发布计划，我们准备周五上线。", End: 4}, {Index: 1, Start: 4, End: 5, Text: "嗯。"}, {Index: 2, Start: 5, End: 11, Text: "好，那我们接着讨论设计。请修改图标。"}, {Index: 3, Start: 11, End: 20, Text: "关于用户访谈，明天发送邀请。"}}
	out := LiveOutline(input)
	if len(out) != 3 || out[0].Title != "产品发布计划" || out[1].Title != "设计" || out[2].Title != "用户访谈" || len(out[1].Points) != 2 {
		t.Fatalf("topics: %+v", out)
	}
	for _, b := range out {
		for _, p := range b.Points {
			if p.Index == 1 || p.Start != input[p.Index].Start || !strings.Contains(input[p.Index].Text, p.Text) {
				t.Errorf("bad evidence: %+v", p)
			}
		}
	}
}
func TestSummaryNoticeMatchesRecipient(t *testing.T) {
	for _, tc := range []struct{ provider, base, model, where string }{
		{"magpie", "", "auto/chat", "relay"},
		{"custom", "http://127.0.0.1:3425/v1", "auto/chat", "relay"},
		{"custom", "https://library.example/v1", "self-hosted", "cloud"},
		{"custom", "http://192.168.1.2:8000/v1", "on-lan", "device"},
		{"custom", "http://localhost:8080/v1", "local", "here"},
		{"ollama", "http://localhost:11434/v1", "example-cloud", "relay"},
	} {
		v := LLMService{ID: "one", Provider: tc.provider, BaseURL: tc.base, Model: tc.model}
		if target := services(v).LiveSummary(); target.Selection != "" {
			t.Fatal("existing service treated as approved")
		}
		v.Consent = v.Notice().Scope
		target := services(v).LiveSummary()
		if target.Selection == "" || target.Reach.Where != tc.where || target.Label != tc.model {
			t.Fatalf("unexpected target for %s: %+v", tc.provider, target)
		}
		v.APIKey, v.Name = "changed-key", "changed title"
		if services(v).LiveSummary() != target {
			t.Error("cosmetic change or key rotation lost consent")
		}
		for _, change := range []func(*LLMService){
			func(m *LLMService) { m.BaseURL = "https://another.example/v1" },
			func(m *LLMService) { m.BaseURL += "/another" },
			func(m *LLMService) { m.Model += "-other" },
			func(m *LLMService) { m.Provider = "openai" },
		} {
			altered := v
			change(&altered)
			if services(altered).LiveSummary().Selection != "" {
				t.Fatal("consent followed a changed destination")
			}
		}
	}
}

func TestSummaryUsesOnlyApprovedNotesModel(t *testing.T) {
	library(t)
	const reply = `{"topics":[{"title":"Books","points":[{"index":2,"text":"Friday"}]}]}`
	other, chosen := newFakeLLM(t, 200, reply), newFakeLLM(t, 200, reply)
	v := LLMService{Provider: "magpie", ID: "relay", BaseURL: chosen.URL + "/v1", Model: "auto/test"}
	fallback := custom("backup", other.URL+"/v1", "")
	fallback.Consent = fallback.Notice().Scope
	s := services(fallback, v)
	s.LLMUses[UseNotes], s.LLMBackup = v.ID, true
	lines := []LiveLine{{Index: 2, Text: "Books due Friday", Start: 3.25, Name: "PRIVATE-NAME"}}
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if _, err := SummarizeLive(t.Context(), fallback.ID+":"+fallback.Consent, lines); err == nil || chosen.asked()+other.asked() != 0 {
		t.Fatal("an unapproved route sent live text")
	}
	v.Consent = v.Notice().Scope
	s.PutService(v)
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	target := LoadSettings().LiveSummary()
	out, err := SummarizeLive(t.Context(), target.Selection, lines)
	if err != nil || len(out) != 1 || out[0].Points[0].Start != 3.25 || chosen.asked() != 1 || other.asked() != 0 {
		t.Fatalf("approved route failed: %v %v", out, err)
	}
	body, _ := json.Marshal(chosen.bodies[0])
	if strings.Contains(string(body), "PRIVATE-NAME") || !strings.Contains(string(body), "Books due Friday") {
		t.Fatal("wrong data in live request")
	}
	chosen.mu.Lock()
	chosen.status = 503
	chosen.mu.Unlock()
	if _, err = SummarizeLive(t.Context(), target.Selection, lines); err == nil || chosen.asked() != 2 || other.asked() != 0 {
		t.Fatal("live text went to a backup")
	}
	delete(s.LLMUses, UseNotes)
	if err = SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if _, err = SummarizeLive(t.Context(), target.Selection, lines); err == nil || chosen.asked() != 2 || other.asked() != 0 {
		t.Fatal("recording followed changed notes service")
	}
}

func TestLiveSummaryErrorsDuringNotes(t *testing.T) {
	library(t)
	server := newFakeLLM(t, http.StatusRequestTimeout, "")
	v := LLMService{Provider: "magpie", ID: "relay", BaseURL: server.URL, Model: "selected"}
	v.Consent = v.Notice().Scope
	s := services(v)
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	summarize := func() error {
		_, err := SummarizeLive(t.Context(), s.LiveSummary().Selection, []LiveLine{{Text: "Open Friday"}})
		return err
	}
	if err := summarize(); !IsLLMError(err) {
		t.Fatalf("timeout without notes hidden: %v", err)
	}
	// Keep a note in flight on the same endpoint but a different model.
	other := s.With(v)
	other.Model = "other"
	key := addressOf(other)
	chats.Lock()
	chats.notes[key]++
	chats.Unlock()
	defer func() {
		chats.Lock()
		delete(chats.notes, key)
		notifyChatWaiters()
		chats.Unlock()
	}()
	if err := summarize(); !IsLLMError(err) {
		t.Fatalf("another model hid a timeout: %v", err)
	}
	v.Model = other.Model
	v.Consent = v.Notice().Scope
	s = services(v)
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if err := summarize(); err != ErrLiveSummaryQueued {
		t.Fatalf("expected queue for a concurrent timeout: %v", err)
	}
	server.mu.Lock()
	server.status = http.StatusServiceUnavailable
	server.mu.Unlock()
	if err := summarize(); !IsLLMError(err) {
		t.Fatalf("service failure hidden: %v", err)
	}
}

func TestLiveSummaryResponseDeadline(t *testing.T) {
	for _, backend := range []string{"openai", "anthropic"} {
		t.Run(backend, func(t *testing.T) {
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if backend == "anthropic" {
					w.(http.Flusher).Flush() // deadline after headers
				}
				<-release
			}))
			defer server.Close()
			defer close(release)
			m := LLMSettings{BaseURL: server.URL, Model: "selected", Backend: backend}
			_, err := chatWith(once(t.Context()), m, "summary", "test", ChatOptions{Live: true, Timeout: 100 * time.Millisecond})
			var timeout *llmTimeout
			if !errors.As(err, &timeout) || !IsLLMError(err) {
				t.Fatalf("lost timeout or service error: %v", err)
			}
		})
	}
}

func TestLiveSummaryEvidenceRanges(t *testing.T) {
	evidence := map[int]LiveLine{0: {Start: 1.5}, 1: {Index: 1, Start: 4}, 3: {Index: 3, Start: 7}}
	const raw = `{"topics":[{"title":"Opening [0]","points":[{"index":[0,1],"text":"Weekends. [0][1]"}]}]}`
	out, err := validatedTopics(raw, evidence)
	if err != nil || out[0].Title != "Opening" || out[0].Points[0].Text != "Weekends." || out[0].Points[0].Start != 1.5 || out[0].Points[0].Through != 1 {
		t.Fatalf("bad range %v: %v", out, err)
	}
	for _, invalid := range []string{"null", "[null]", "[0,2]", "[1,3]", "[1,0]", "[0,0]", "[]", "9"} {
		if _, err := validatedTopics(strings.Replace(raw, "[0,1]", invalid, 1), evidence); err == nil {
			t.Errorf("accepted reference %s", invalid)
		}
	}
}

func TestLiveMapLocalOnly(t *testing.T) {
	library(t)
	for _, v := range []LLMService{custom("gateway", "http://127.0.0.1:3425/v1", ""), custom("network", "http://192.168.1.2:8000/v1", ""), custom("web", "https://localhost.example.org", ""), custom("user", "http://user@localhost:8000/v1", ""), {ID: "relay", Provider: "magpie", BaseURL: "http://localhost:8001/v1", Model: "relay"}, {ID: "cloud", Provider: "ollama", BaseURL: "http://localhost:11434/v1", Model: "example-cloud"}} {
		if name, _ := liveModel(services(v)); name != "" {
			t.Errorf("nonlocal route offered: %s", name)
		}
	}
	const valid = `{"topics":[{"title":"Delivery","points":[{"index":17,"text":"Friday","start":99}]}]}`
	first := newFakeLLM(t, 200, valid)
	second := newFakeLLM(t, 200, valid)
	s := services(custom("other", second.URL+"/v1", ""), custom("chosen", first.URL+"/v1", ""))
	s.LLMBackup = true
	s.LLMUses[UseInsight] = "chosen"
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	selected := LiveModel()
	lines := []LiveLine{{Index: 17, Start: 3.25, Text: "Deliver Friday", Name: "PRIVATE-NAME"}}
	out, err := RefineLiveMap(t.Context(), selected, lines)
	if err != nil || len(out) != 1 || out[0].Points[0].Start != 3.25 || first.asked() != 1 || second.asked() != 0 {
		t.Fatalf("bad routing or citation: %v %v", out, err)
	}
	body, _ := json.Marshal(first.bodies[0])
	if strings.Contains(string(body), "PRIVATE-NAME") || !strings.Contains(string(body), "Deliver Friday") {
		t.Fatal("model should receive only indexed text")
	}
	first.mu.Lock()
	first.status = 503
	first.mu.Unlock()
	if _, err = RefineLiveMap(t.Context(), selected, lines); err == nil || second.asked() != 0 {
		t.Fatal("live request fell through to a backup")
	}
	s.LLMUses[UseInsight] = "other"
	if err := SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if _, err = RefineLiveMap(t.Context(), selected, lines); err == nil || second.asked() != 0 {
		t.Fatal("changed endpoint must need new consent")
	}
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, second.URL+"/capture", 307) }))
	defer redir.Close()
	if err = SaveSettings(services(custom("redirect", redir.URL+"/v1", ""))); err != nil {
		t.Fatal(err)
	}
	if _, err = RefineLiveMap(t.Context(), LiveModel(), lines); err == nil || second.asked() != 0 {
		t.Fatal("cross-port redirect received meeting text")
	}
	for _, invalid := range []string{"", `{"topics":[]}`, strings.Replace(valid, "17", "18", 1), strings.Replace(valid, `"index":17,`, "", 1)} {
		if _, err = validatedTopics(invalid, map[int]LiveLine{17: lines[0]}); err == nil {
			t.Fatalf("unchecked reference: %s", invalid)
		}
	}
}
func TestLiveMapStorage(t *testing.T) {
	library(t)
	id := NewID()
	if err := os.MkdirAll(RecDir(id), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := InsertRec(F{"id": id, "title": "Fixture", "recorded_at": NowISO(), "status": "ready"}); err != nil {
		t.Fatal(err)
	}
	topics := LiveOutline([]LiveLine{{Index: 6, Start: 15, Text: "Review the design tomorrow"}})
	if err := SaveLiveOutline(id, topics); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(RecDir(id), "live-map.json"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal("missing or shared map")
	}
	if got := SavedLiveOutline(id); len(got) != 1 || got[0].Points[0].Index != 6 || len(GetLines(id)) != 0 {
		t.Fatal("map altered transcript or lost citation")
	}
	if err := SaveLiveOutline("../other", topics); err == nil {
		t.Fatal("invalid recording path accepted")
	}
}
func TestLiveVoiceStability(t *testing.T) {
	makeSpeech := func(hz float64) []byte {
		p := make([]byte, 64000)
		for i := 0; i < len(p)/2; i++ {
			x := float64(i) * 2 * math.Pi * hz / 16000
			binary.LittleEndian.PutUint16(p[2*i:], uint16(int16(8000*math.Sin(x)+4200*math.Sin(2*x))))
		}
		return p
	}
	a, b := makeSpeech(112), makeSpeech(238)
	var voices LiveVoices
	for _, p := range [][]byte{nil, make([]byte, 32000), a[:300]} {
		if id, _ := voices.Identify(t.Context(), p, false, nil); id >= 0 {
			t.Error("silent or short frame named")
		}
	}
	for i, pcm := range [][]byte{a, b, a, b} {
		n, name := voices.Identify(t.Context(), pcm, false, nil)
		if n != i%2 || name != "" {
			t.Fatalf("unstable voice %d for turn %d", n, i)
		}
	}
	known := LiveVoice{Vector: LiveSignature(a), Name: "Example"}
	if id, name := voices.Identify(t.Context(), a, false, []LiveVoice{known}); id != 0 || name != "Example" {
		t.Error("consented sample not matched")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if n, _ := voices.Identify(ctx, a, false, nil); n >= 0 {
		t.Error("recognition after stop")
	}
}

func TestLiveKindsAndTopics(t *testing.T) {
	for phrase, want := range map[string]string{"我们决定周五发布。": "decision", "我来改设计稿。": "action", "我負責更新文件。": "action", "下周能否上线？": "question", "如果我来做，合适吗？": "question", "如果我来做，需要三天。": "", "We decided to ship on Friday.": "decision", "I'll share the slides.": "action", "Who is taking notes?": "question", "We might do that.": ""} {
		if got := pointKind(phrase); got != want {
			t.Errorf("%s: got %q, want %q", phrase, got, want)
		}
	}
	input := []LiveLine{{Text: "关于发布计划。"}, {Index: 1, Start: 3, Text: "我们决定周五上线。"}, {Index: 2, Start: 7, Text: "关于发布预算，我负责核算费用。"}}
	out := LiveOutline(input)
	if len(out) != 2 || len(out[0].Points) != 2 || out[0].Points[0].Kind != "subject" || out[0].Points[1].Text != "周五上线" || out[1].Points[0].Start != 7 || out[1].Points[0].Text != "我负责核算费用" {
		t.Fatalf("explicit topic with an overlapping name: %+v", out)
	}
	ai, err := validatedTopics(`{"topics":[{"title":"Plan","points":[{"text":"Friday","kind":"decision","index":1},{"text":"Tests","kind":"arbitrary","index":2}]}]}`, map[int]LiveLine{1: input[1], 2: input[2]})
	if err != nil || ai[0].Points[0].Kind != "decision" || ai[0].Points[1].Kind != "" {
		t.Fatalf("unchecked map label: %+v, %v", ai, err)
	}
}

func TestLiveDeadlineEvidence(t *testing.T) {
	for _, tc := range []struct {
		first, second int
		gap           float64
		joined        bool
	}{
		{0, 0, 0.2, true}, {1, 0, 0.2, false}, {-1, -1, 0.2, false}, {0, 0, 3, false},
	} {
		out := LiveOutline([]LiveLine{
			{Index: 7, Start: 12, End: 13, Text: "周四之前。", Speaker: tc.first},
			{Index: 8, Start: 13 + tc.gap, End: 18, Text: "我负责准备测试报告。", Speaker: tc.second},
		})
		if len(out) != 1 || (len(out[0].Points) == 1) != tc.joined {
			t.Fatalf("%+v: %+v", tc, out)
		}
		if p := out[0].Points[0]; tc.joined && (p.Kind != "action" || p.Index != 7 || p.Through != 8 || p.Start != 12 || p.Text != "周四之前，我负责准备测试报告") {
			t.Fatalf("wrong range for commitment: %+v", p)
		}
	}
}

func TestLiveReturnToSubject(t *testing.T) {
	out := LiveOutline([]LiveLine{
		{Index: 0, Text: "关于发布计划。", End: 2},
		{Index: 1, Text: "关于界面设计。", Start: 3, End: 4},
		{Index: 2, Text: "关于发布计划。我们决定周五上线。", Start: 5, End: 8},
	})
	if len(out) != 3 || out[2].Title != out[0].Title || len(out[2].Points) != 2 || out[2].Points[0].Kind != "subject" || out[2].Points[1].Index != 2 {
		t.Fatalf("lost the new position or repeated a heading: %+v", out)
	}
}

func TestLiveConversationalTopics(t *testing.T) {
	lines := []LiveLine{
		{Index: 0, Text: "嗯，咱们先聊一下交货日期，还是周五吗？", End: 2},
		{Index: 1, Text: "我负责确认。", Start: 3, End: 5, Speaker: 1},
		{Index: 2, Text: "我负责确认。", Start: 5, End: 7, Speaker: 1},
		{Index: 3, Text: "我负责确认。", Start: 7, End: 9, Speaker: 0},
		{Index: 4, Text: "接下來，先看一下備用方案。", Start: 10, End: 12},
		{Index: 5, Text: "Let's move on to packaging. We agreed to use cardboard.", Start: 13, End: 16},
	}
	got := LiveOutline(lines)
	if len(got) != 3 || got[0].Title != "交货日期" || len(got[0].Points) != 3 || got[0].Points[0].Kind != "question" || got[0].Points[2].Index != 3 || got[1].Title != "備用方案" || got[2].Title != "packaging" || got[2].Points[1].Text != "use cardboard" {
		t.Fatalf("conversation: %+v", got)
	}
}

func TestEnglishLiveSubject(t *testing.T) {
	if _, ok := subject("We'll discuss it next week"); ok {
		t.Fatal("a future commitment was turned into a heading")
	}
	action := LiveOutline([]LiveLine{{Text: "Today we'll discuss shipping, I'll check the dates."}})
	if len(action) != 1 || len(action[0].Points) != 1 || action[0].Points[0].Kind != "action" || action[0].Points[0].Text != "I'll check the dates" {
		t.Fatalf("lost a commitment after the heading: %+v", action)
	}
	for _, lead := range []string{"Today we are discussing", "We're discussing", "Today, we'll discuss", "Let’s discuss"} {
		out := LiveOutline([]LiveLine{{Index: 7, Start: 9, End: 16,
			Text: lead + " the launch date. We agreed to launch on Friday. Who will check the website?"}})
		if len(out) != 1 || out[0].Title != "the launch date" || len(out[0].Points) != 3 {
			t.Fatalf("%s: %+v", lead, out)
		}
		for i, kind := range []string{"subject", "decision", "question"} {
			if p := out[0].Points[i]; p.Kind != kind || p.Index != 7 || p.Start != 9 {
				t.Fatalf("wrong kind or source: %+v", p)
			}
		}
	}
}

func TestLiveTitleSurvivesRecovery(t *testing.T) {
	library(t)
	dir, err := NewLive(LiveMeta{Microphone: true, Folder: "Design"})
	if err != nil {
		t.Fatal(err)
	}
	if err = NameLive(dir, "Review / 1"); err != nil {
		t.Fatal(err)
	}
	var got LiveMeta
	data, err := os.ReadFile(filepath.Join(dir, "live.json"))
	if err != nil || json.Unmarshal(data, &got) != nil || !got.Microphone || got.Started == "" || got.Folder != "Design" || got.Title != "Review / 1" {
		t.Fatal("the title or recovery information was lost")
	}
}

type shortVoiceStub struct{ SpeechEngine }

func (shortVoiceStub) Embed(context.Context, string, string) ([]float64, error) {
	return []float64{1, 0}, nil
}
func TestShortReplyOnlyMatchesKnownCluster(t *testing.T) {
	old := Speech
	Speech = shortVoiceStub{}
	t.Cleanup(func() { Speech = old })
	clip := make([]byte, 32000)
	var voices LiveVoices
	if i, _ := voices.Identify(t.Context(), clip, true, nil); i != -1 || len(voices) > 0 {
		t.Fatal("created a voice from a brief reply")
	}
	voices = LiveVoices{{Vector: []float64{0, 1}, Count: 1}, {Vector: []float64{1, 0}, Count: 3}}
	if i, _ := voices.Identify(t.Context(), clip, true, nil); i != 1 || len(voices) != 2 || voices[1].Count != 3 {
		t.Fatal("failed to match without altering the voice")
	}
	voices[0].Vector = []float64{1, 0}
	if i, _ := voices.Identify(t.Context(), clip, true, nil); i != -1 {
		t.Fatal("guessed between two similar voices")
	}
}

func TestMergeLiveWindow(t *testing.T) {
	previous := []LiveBranch{{Title: "First", Points: []LivePoint{{Index: 1}, {Index: 3}}}, {Title: "Last", Points: []LivePoint{{Index: 4}}}}
	next := []LiveBranch{{Title: "Next", Points: []LivePoint{{Index: 3, Text: "Revised"}}}}
	got := MergeLiveWindow(previous, next, 3)
	if len(got) != 2 || len(got[0].Points) != 1 || got[0].Points[0].Index != 1 || got[1].Points[0].Text != "Revised" || len(previous[0].Points) != 2 {
		t.Fatalf("overlap: %+v", got)
	}
}

package core

// AI on top of the library.
//
//   - Recall finds recordings from a vague description (people, event, outcome,
//     roughly when) by letting the model read a catalog of the whole library.
//   - AskRecording and AskLibrary answer with citations of transcript lines.
//   - MakeInsight runs the four actions on one recording: 发芽 (connect it to
//     earlier recordings and grow new ideas), 点评 (an honest review), 拷问 (the
//     hardest questions), 润色 (a polished write-up).
//
// Citations come back from the model as [L12] or [R2 L15] and are rewritten to
// [[cite:L12]] / [[cite:R2:L15]] so the page can turn them into chips that play
// the line.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Insights are the actions on one recording.
var Insights = map[string]string{"sprout": "发芽", "critique": "点评", "interrogate": "拷问", "polish": "润色"}

const libraryChars = 400_000

func owner() string { return LoadSettings().OwnerName }

func today() string {
	d := time.Now()
	return fmt.Sprintf("%s (%s)", d.Format("2006-01-02"), weekday(d))
}

// Names are the named voices of a recording.
func Names(rec *Recording) []string {
	o := owner()
	keys := make([]string, 0, len(rec.Speakers))
	for k := range rec.Speakers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []string{}
	for _, k := range keys {
		v := rec.Speakers[k]
		if v == "用户" { // i18n:off
			v = o
		}
		// 说话人2 and the like are voices without a name, not people.
		if isNobody(v) || slices.Contains(out, v) {
			continue
		}
		out = append(out, v)
	}
	return out
}

func head(rec *Recording) string {
	kind := KindName(rec.Kind)
	if kind == "" {
		kind = "recording"
	}
	on := RecordedOn(rec)
	if on == "" {
		on = "no date"
	}
	return fmt.Sprintf("%s | %s | %s | %d min", rec.Title, on, kind, int(rec.Duration)/60)
}

func notesText(rec *Recording, full bool) string {
	n := rec.Notes
	if n == nil {
		return ""
	}
	out := []string{}
	if n.Summary != "" {
		out = append(out, "Summary: "+n.Summary)
	}
	if len(n.Topics) > 0 {
		ts := make([]string, len(n.Topics))
		for i, t := range n.Topics {
			ts[i] = fmt.Sprintf("[%s] %s", Clock(t.Start), t.Title)
			if full {
				ts[i] += ": " + t.Summary
			}
		}
		out = append(out, "Topics: "+strings.Join(ts, "; "))
	}
	for _, g := range []struct {
		items []Item
		label string
	}{{n.Conclusions, "Conclusions"}, {n.Todos, "To-dos"}, {n.Questions, "Questions"}} {
		if len(g.items) == 0 {
			continue
		}
		xs := make([]string, len(g.items))
		for i, it := range g.items {
			xs[i] = it.Text
			if it.Owner != "" {
				xs[i] += " (" + it.Owner + ")"
			}
		}
		out = append(out, g.label+": "+strings.Join(xs, "; "))
	}
	if full && len(n.Terms) > 0 {
		ts := make([]string, len(n.Terms))
		for i, t := range n.Terms {
			ts[i] = t.Name
		}
		out = append(out, "Terms: "+strings.Join(ts, ", "))
	}
	return strings.Join(out, "\n")
}

func transcriptText(rec *Recording, lines []Line, alias string) string {
	o := owner()
	voices := hasVoices(lines)
	pre := ""
	if alias != "" {
		pre = alias + " "
	}
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "[%sL%d %s", pre, i+1, Clock(l.Start))
		if voices {
			b.WriteString(" " + SpeakerLabel(l.Speaker, rec.Speakers, o))
		}
		b.WriteString("] " + l.Text)
	}
	return b.String()
}

// MARK: - Citations

// Ref is what a citation points at.
type Ref struct {
	RecID      string   `json:"rec_id,omitempty"`
	Title      string   `json:"title,omitempty"`
	RecordedAt string   `json:"recorded_at,omitempty"`
	Idx        *int     `json:"idx,omitempty"`
	T          *float64 `json:"t,omitempty"`
	Text       string   `json:"text,omitempty"`
}

var bracketRe = regexp.MustCompile(`[\[【［〔]([^\[\]【】［］〔〕\n]{1,80})[\]】］〕]`)
var tokenRe = regexp.MustCompile(`(?i)(R\d+)?\s*[:：\-]?\s*L(\d+)(?:\s*[-–~]\s*L?(\d+))?|(R\d+)`)
var anyRefRe = regexp.MustCompile(`(?i)[RL]\d`)

// Cite rewrites citations to [[cite:…]] and resolves them. With aliases nil,
// [L#] point into the one recording linesOf("") returns.
func Cite(answer string, aliases map[string]*Recording, linesOf func(id string) []Line) (string, map[string]Ref) {
	refs := map[string]Ref{}
	resolve := func(alias string, n int) string {
		if aliases == nil && alias != "" {
			return ""
		}
		if aliases != nil {
			rec := aliases[alias]
			if alias == "" || rec == nil {
				return ""
			}
			key := alias
			if n > 0 {
				key = fmt.Sprintf("%s:L%d", alias, n)
			}
			if _, ok := refs[key]; !ok {
				ref := Ref{RecID: rec.ID, Title: rec.Title, RecordedAt: rec.RecordedAt}
				if n > 0 {
					lines := linesOf(rec.ID)
					if n < 1 || n > len(lines) {
						return ""
					}
					l := lines[n-1]
					idx, t := n-1, l.Start
					ref.Idx, ref.T, ref.Text = &idx, &t, truncate(l.Text, 120)
				}
				refs[key] = ref
			}
			return key
		}
		lines := linesOf("")
		if n < 1 || n > len(lines) {
			return ""
		}
		key := fmt.Sprintf("L%d", n)
		if _, ok := refs[key]; !ok {
			idx, t := n-1, lines[n-1].Start
			refs[key] = Ref{Idx: &idx, T: &t, Text: truncate(lines[n-1].Text, 120)}
		}
		return key
	}
	out := bracketRe.ReplaceAllStringFunc(answer, func(m string) string {
		sub := bracketRe.FindStringSubmatch(m)
		inner := sub[1]
		if strings.HasPrefix(inner, "cite:") || !anyRefRe.MatchString(inner) {
			return m
		}
		keys := []string{}
		current := ""
		for _, t := range tokenRe.FindAllStringSubmatch(inner, -1) {
			k := ""
			if t[4] != "" {
				current = strings.ToUpper(t[4])
				k = resolve(current, 0)
			} else {
				if t[1] != "" {
					current = strings.ToUpper(t[1])
				}
				n, _ := strconv.Atoi(t[2])
				k = resolve(current, n)
			}
			if k != "" && !contains(keys, k) {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			return m
		}
		if aliases != nil {
			lineRecs := map[string]bool{}
			for _, k := range keys {
				if i := strings.Index(k, ":"); i > 0 {
					lineRecs[k[:i]] = true
				}
			}
			kept := []string{}
			for _, k := range keys {
				if strings.Contains(k, ":") || !lineRecs[k] {
					kept = append(kept, k)
				}
			}
			keys = kept
		}
		return "[[cite:" + strings.Join(keys, ",") + "]]"
	})
	return out, refs
}

var citeRe = regexp.MustCompile(`\[\[cite:[^\]]+\]\]`)
var parenAliasRe = regexp.MustCompile(`[（(]\s*(R\d+(?:\s*[、,，/]\s*R\d+)*)\s*[)）]`)
var bareAliasRe = regexp.MustCompile(`R\d+`)
var aliasSplitRe = regexp.MustCompile(`[、,，/]`)

// LinkBareAliases brackets （R5） and R5 when they name a known recording:
// models sometimes write them instead of [R5].
func LinkBareAliases(text string, aliases map[string]*Recording) string {
	fix := func(seg string) string {
		seg = parenAliasRe.ReplaceAllStringFunc(seg, func(m string) string {
			group := parenAliasRe.FindStringSubmatch(m)[1]
			keys := aliasSplitRe.Split(group, -1)
			out := ""
			for _, k := range keys {
				k = strings.ToUpper(strings.TrimSpace(k))
				if aliases[k] == nil {
					return m
				}
				out += "[" + k + "]"
			}
			return out
		})
		locs := bareAliasRe.FindAllStringIndex(seg, -1)
		if len(locs) == 0 {
			return seg
		}
		var b strings.Builder
		last := 0
		for _, loc := range locs {
			a, z := loc[0], loc[1]
			prev, next := rune(0), rune(0)
			if a > 0 {
				prev = lastRuneOf(seg[:a])
			}
			if z < len(seg) {
				next = firstRuneOf(seg[z:])
			}
			ok := aliases[seg[a:z]] != nil && !wordish(prev, true) && !wordish(next, false)
			b.WriteString(seg[last:a])
			if ok {
				b.WriteString("[" + seg[a:z] + "]")
			} else {
				b.WriteString(seg[a:z])
			}
			last = z
		}
		b.WriteString(seg[last:])
		return b.String()
	}
	var b strings.Builder
	last := 0
	for _, loc := range citeRe.FindAllStringIndex(text, -1) {
		b.WriteString(fix(text[last:loc[0]]))
		b.WriteString(text[loc[0]:loc[1]])
		last = loc[1]
	}
	b.WriteString(fix(text[last:]))
	return b.String()
}

func wordish(r rune, before bool) bool {
	if r == 0 {
		return false
	}
	if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
		return true
	}
	if before {
		return r == '[' || r == ':'
	}
	return r == ']'
}

func lastRuneOf(s string) rune {
	rs := []rune(s)
	return rs[len(rs)-1]
}

func firstRuneOf(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

// MARK: - Recall

// Recalled is a recording found from a description.
type Recalled struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	RecordedAt string    `json:"recorded_at"`
	Kind       string    `json:"kind"`
	Duration   float64   `json:"duration"`
	Summary    string    `json:"summary"`
	Why        string    `json:"why"`
	Lines      []HitLine `json:"lines"`
}

// FindResult is what 一句话找回来 found.
type FindResult struct {
	Recordings []Recalled `json:"recordings"`
	Keywords   []string   `json:"keywords"`
}

func catalog(exclude string) (string, map[string]*Recording) {
	recs := AllRecs("WHERE status<>'failed' OR notes<>'' ORDER BY recorded_at DESC")
	aliases := map[string]*Recording{}
	rows := []string{}
	for _, r := range recs {
		if r.ID == exclude {
			continue
		}
		a := fmt.Sprintf("R%d", len(aliases)+1)
		aliases[a] = r
		entry := []string{a + " | " + head(r)}
		if ns := Names(r); len(ns) > 0 {
			entry = append(entry, "People: "+strings.Join(ns, ", "))
		}
		if text := notesText(r, false); text != "" {
			entry = append(entry, text)
		} else {
			peek := ""
			ls, _ := DB.Q("SELECT text FROM lines WHERE rec_id=? ORDER BY idx LIMIT 12", r.ID)
			for _, l := range ls {
				peek += l.S("text")
			}
			if peek != "" {
				entry = append(entry, "It starts: "+truncate(peek, 300))
			}
		}
		rows = append(rows, strings.Join(entry, "\n   "))
	}
	return strings.Join(rows, "\n"), aliases
}

// Recall asks the model which recordings match a description.
func Recall(ctx context.Context, query, exclude string, limit int) (FindResult, error) {
	return recall(ctx, RouteFor(UseAsk), query, exclude, limit)
}

// recall is Recall by the service of the work it is part of.
func recall(ctx context.Context, route *Route, query, exclude string, limit int) (FindResult, error) {
	res := FindResult{Recordings: []Recalled{}, Keywords: []string{}}
	text, aliases := catalog(exclude)
	if len(aliases) == 0 {
		return res, nil
	}
	system := fmt.Sprintf("You help the user find recordings in their personal library from a vague description: the people, "+
		"the event, what was concluded, roughly when. Today is %s. %s.\n\nLibrary catalog (newest first):\n%s\n\n"+
		`Return JSON only: {"recordings": [{"id": "R3", "why": "one short line in `+writeIn()+`"}], "keywords": ["..."]}`+"\n"+
		"- recordings: the ones that match, best first, at most %d; [] when none really matches.\n"+
		"- keywords: 2-6 short words or names likely said in the transcripts (synonyms included) "+
		"to find the exact moments.\n"+SystemTail, today(), OwnerLine(owner()), text, limit)
	data, err := ChatJSON(ctx, route, system, "The user is looking for: "+query, ChatOptions{Effort: "low", MaxTokens: 3000})
	if err != nil {
		return res, err
	}
	seen := map[string]bool{}
	for _, raw := range list(data["recordings"]) {
		m := obj(raw)
		if m == nil {
			continue
		}
		a := strings.ToUpper(strings.TrimSpace(fmt.Sprint(m["id"])))
		rec := aliases[a]
		if rec == nil || seen[rec.ID] {
			continue
		}
		seen[rec.ID] = true
		res.Recordings = append(res.Recordings, Recalled{ID: rec.ID, Title: rec.Title, RecordedAt: rec.RecordedAt,
			Kind: rec.Kind, Duration: rec.Duration, Summary: rec.Summary, Why: str(m["why"]), Lines: []HitLine{}})
	}
	if len(res.Recordings) > limit {
		res.Recordings = res.Recordings[:limit]
	}
	for _, k := range list(data["keywords"]) {
		if s := strings.TrimSpace(fmt.Sprint(k)); s != "" && len(res.Keywords) < 6 {
			res.Keywords = append(res.Keywords, s)
		}
	}
	return res, nil
}

// Find is 一句话找回来: recordings from Recall, with the moments that match its keywords.
func Find(ctx context.Context, query string) (FindResult, error) {
	r, err := Recall(ctx, query, "", 8)
	if err != nil {
		return r, err
	}
	ids := []string{}
	for _, x := range r.Recordings {
		ids = append(ids, x.ID)
	}
	if len(ids) > 0 && len(r.Keywords) > 0 {
		res := Search(strings.Join(r.Keywords, " "), ids, 6)
		moments := map[string][]HitLine{}
		for _, x := range res.Recordings {
			moments[x.ID] = x.Lines
		}
		for i := range r.Recordings {
			if m := moments[r.Recordings[i].ID]; m != nil {
				r.Recordings[i].Lines = m
			}
		}
	}
	return r, nil
}

// MARK: - Ask

// Turn is one message of a conversation.
type Turn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Answer is a reply with what it cites.
type Answer struct {
	Answer     string         `json:"answer"`
	Refs       map[string]Ref `json:"refs"`
	Recordings []Recalled     `json:"recordings"`
	Keywords   []string       `json:"keywords"`
	Model      string         `json:"model"`
}

func withHistory(question string, history []Turn) string {
	if len(history) == 0 {
		return question
	}
	if len(history) > 6 {
		history = history[len(history)-6:]
	}
	turns := make([]string, len(history))
	for i, h := range history {
		who := "Assistant"
		if h.Role == "user" {
			who = "User"
		}
		turns[i] = who + ": " + truncate(h.Text, 2000)
	}
	return "Earlier in this conversation:\n" + strings.Join(turns, "\n") + "\n\nNow the user asks: " + question
}

// AskRecording answers a question from one recording.
func AskRecording(ctx context.Context, id, question string, history []Turn) (Answer, error) {
	rec := GetRec(id)
	lines := GetLines(id)
	if rec == nil || len(lines) == 0 {
		return Answer{}, i18n.Error("此录音暂无原文")
	}
	system := fmt.Sprintf("You answer the user's questions about one of their recordings. Answer in %s, concisely, "+
		"in Markdown. Use only this recording; when it doesn't say, say so plainly. After each claim cite the "+
		"line ids in square brackets, like [L12] or [L12-L14].\n\nRecording: %s\n"+
		"%s. Speakers are told apart by voice and may be wrong.\n\n%s\n\nTranscript (id, mm:ss, speaker, text):\n%s\n\n%s",
		writeIn(), head(rec), OwnerLine(owner()), notesText(rec, true), transcriptText(rec, lines, ""), SystemTail)
	route := RouteFor(UseAsk)
	answer, err := Chat(ctx, route, system, withHistory(question, history), ChatOptions{MaxTokens: 4000, Effort: "low"})
	if err != nil {
		return Answer{}, err
	}
	text, refs := Cite(answer, nil, func(string) []Line { return lines })
	return Answer{Answer: text, Refs: refs, Recordings: []Recalled{}, Keywords: []string{}, Model: route.Label()}, nil
}

// AskLibrary answers from the recordings Recall picks.
func AskLibrary(ctx context.Context, question string, history []Turn) (Answer, error) {
	q := question
	if len(history) > 0 {
		q = withHistory(question, history)
	}
	route := RouteFor(UseAsk)
	r, err := recall(ctx, route, q, "", 6)
	if err != nil {
		return Answer{}, err
	}
	picked := r.Recordings
	if len(picked) == 0 {
		res := Search(question, nil, 0)
		for i, x := range res.Recordings {
			if i >= 4 {
				break
			}
			picked = append(picked, Recalled{ID: x.ID, Title: x.Title, RecordedAt: x.RecordedAt, Why: tr("含关键词"), Lines: []HitLine{}})
		}
	}
	aliases := map[string]*Recording{}
	cache := map[string][]Line{}
	linesOf := func(id string) []Line {
		if l, ok := cache[id]; ok {
			return l
		}
		cache[id] = GetLines(id)
		return cache[id]
	}
	parts := []string{}
	used := 0
	o := owner()
	for i, p := range picked {
		rec := GetRec(p.ID)
		if rec == nil {
			continue
		}
		lines := linesOf(p.ID)
		a := fmt.Sprintf("R%d", i+1)
		aliases[a] = rec
		body := transcriptText(rec, lines, a)
		if used+len(body) > libraryChars {
			kw := strings.Join(r.Keywords, " ")
			if kw == "" {
				kw = question
			}
			hits := Search(kw, []string{p.ID}, 30)
			keep := map[int]bool{}
			if len(hits.Recordings) > 0 {
				for _, h := range hits.Recordings[0].Lines {
					for j := max(0, h.Idx-2); j < min(len(lines), h.Idx+3); j++ {
						keep[j] = true
					}
				}
			}
			idxs := make([]int, 0, len(keep))
			for j := range keep {
				idxs = append(idxs, j)
			}
			sort.Ints(idxs)
			xs := make([]string, len(idxs))
			for k, j := range idxs {
				xs[k] = fmt.Sprintf("[%s L%d %s %s] %s", a, j+1, Clock(lines[j].Start), SpeakerLabel(lines[j].Speaker, rec.Speakers, o), lines[j].Text)
			}
			body = "(no matching excerpts)"
			if len(xs) > 0 {
				body = "(excerpts)\n" + strings.Join(xs, "\n")
			}
		}
		used += len(body)
		who := strings.Join(Names(rec), ", ")
		if who == "" {
			who = "unknown"
		}
		parts = append(parts, fmt.Sprintf("## %s | %s\nPeople: %s\n%s\n\nTranscript:\n%s", a, head(rec), who, notesText(rec, true), body))
	}
	if len(parts) == 0 {
		return Answer{Answer: tr("录音库中未找到与此问题相关的录音。"), Refs: map[string]Ref{}, Recordings: []Recalled{}, Keywords: r.Keywords, Model: route.Label()}, nil
	}
	system := fmt.Sprintf("You answer the user's questions from their own recordings. Today is %s. %s. "+
		"Answer in %s, concisely, in Markdown. Use only the material below; when it doesn't say, "+
		"say so. After each claim cite the recording and line ids in square brackets, like [R1 L12] or "+
		"[R2 L3-L5]; cite a recording as a whole like [R1].\n\n%s\n\n%s", today(), OwnerLine(o), writeIn(), strings.Join(parts, "\n\n"), SystemTail)
	answer, err := Chat(ctx, route, system, withHistory(question, history), ChatOptions{MaxTokens: 5000, Effort: "low"})
	if err != nil {
		return Answer{}, err
	}
	text, refs := Cite(answer, aliases, linesOf)
	return Answer{Answer: text, Refs: refs, Recordings: picked, Keywords: r.Keywords, Model: route.Label()}, nil
}

// MARK: - Insights

// insightHeadings are what goes into insightRules, in order: what the result
// says in the language it is written in.
var insightHeadings = map[string][]string{
	"sprout":      {"与以往录音的关联", "延伸的新想法", "后续行动", "（推测）"},
	"critique":    {"优点", "不足与风险", "建议"},
	"interrogate": {"首要问题"},
}

var insightRules = map[string]string{
	"sprout": `Grow this recording into new ideas, the way a thoughtful friend who has heard all of the user's recordings would. Write Markdown with these sections:
## %s
2-4 bullets: how this recording connects to the earlier ones [R#]: what came up again, what changed, what is still unresolved. Skip the section when no earlier recording is related.
## %s
3-5 ideas this recording suggests that nobody said outright, each with one line on why, citing the lines it grows from [L#].
## %s
2-4 concrete next steps.
Mark anything that is your inference rather than what was said with %s.`,
	"critique": `Review this recording as a sharp, fair advisor would. Write Markdown with these sections:
## %s
2-3 bullets.
## %s
3-5 bullets: gaps in reasoning, unclear decisions, missing owners or dates, risks nobody raised.
## %s
3-5 concrete suggestions.
Cite the lines each point is about [L#].`,
	"interrogate": `Ask the hardest questions about this recording, like a demanding reviewer, investor or advisor would: challenge its assumptions, claims, plans and logic. Write Markdown: 6-8 numbered questions; each is one bold question, then one line on why it matters, citing the claim it targets [L#]. End with:
## %s
the one question to answer first, and why.`,
}

var polishRules = map[string]string{
	"memo":    "Rewrite this voice memo as a polished article in the speaker's own voice: a title (#), then well-organised paragraphs and lists. Keep every idea and detail, drop fillers and repetition, fix recognition errors. Do not add ideas.",
	"lecture": "Write study notes for this class: a title (#), the outline, key concepts with short explanations, the important examples or formulas, and 3-5 review questions with answers. Cite lines [L#] for key claims.",
	"media":   "Write a clear article-style digest of this talk or video: a title (#), the core argument, the key points with examples, and the takeaways. Cite lines [L#] for key claims.",
	"default": "Write a shareable brief for people who missed this: a title (#), one-paragraph background, the decisions, action items with owners and dates, and open questions. Clear and concise, ready to paste into Feishu or WeChat. Cite lines [L#] for decisions and action items.",
}

// Insight is a saved result of one of the actions.
type Insight struct {
	ID        int64          `json:"id"`
	RecID     string         `json:"rec_id"`
	Kind      string         `json:"kind"`
	Content   string         `json:"content"`
	Refs      map[string]Ref `json:"refs"`
	Model     string         `json:"model"`
	CreatedAt string         `json:"created_at"`
}

// MakeInsight runs 发芽, 点评, 拷问 or 润色 on a recording and saves the result.
func MakeInsight(ctx context.Context, id, kind string) (Insight, error) {
	if Insights[kind] == "" {
		return Insight{}, i18n.Error("未知的操作")
	}
	rec := GetRec(id)
	lines := GetLines(id)
	if rec == nil || len(lines) == 0 {
		return Insight{}, i18n.Error("此录音暂无原文")
	}
	rule := insightRules[kind]
	for _, h := range insightHeadings[kind] {
		rule = strings.Replace(rule, "%s", tr(h), 1)
	}
	if kind == "polish" {
		rule = polishRules[BaseKind(rec.Kind)]
		if rule == "" {
			rule = polishRules["default"]
		}
	}
	route := RouteFor(UseInsight)
	aliases := map[string]*Recording{}
	related := ""
	if kind == "sprout" {
		r, err := recall(ctx, route, "Other recordings related to this one: "+rec.Title+". "+rec.Summary, id, 5)
		if err != nil {
			return Insight{}, err
		}
		blocks := []string{}
		for i, x := range r.Recordings {
			other := GetRec(x.ID)
			if other == nil {
				continue
			}
			a := fmt.Sprintf("R%d", i+1)
			aliases[a] = other
			who := strings.Join(Names(other), ", ")
			if who == "" {
				who = "unknown"
			}
			blocks = append(blocks, fmt.Sprintf("### %s | %s\nPeople: %s\n%s", a, head(other), who, notesText(other, true)))
		}
		related = "\n\n(No earlier related recordings in the library.)"
		if len(blocks) > 0 {
			related = "\n\nEarlier related recordings (notes only, ids R#):\n" + strings.Join(blocks, "\n\n")
		}
	}
	who := strings.Join(Names(rec), ", ")
	if who == "" {
		who = "unknown"
	}
	system := fmt.Sprintf("You help the user think with one of their recordings. Write in %s. Today is %s. "+
		"%s.\n\nRecording: %s\nPeople: %s\n%s\n\nTranscript (id, mm:ss, speaker, text):\n%s%s\n\n%s",
		writeIn(), today(), OwnerLine(owner()), head(rec), who, notesText(rec, true), transcriptText(rec, lines, ""), related, SystemTail)
	instruction := rule + "\nCite lines of this recording as [L#]"
	if len(aliases) > 0 {
		instruction += " and earlier recordings as [R#], always in square brackets."
	} else {
		instruction += "."
	}
	content, err := Chat(ctx, route, system, instruction, ChatOptions{MaxTokens: 6000, Effort: "high"})
	if err != nil {
		return Insight{}, err
	}
	linesOf := func(x string) []Line {
		if x == "" || x == id {
			return lines
		}
		return GetLines(x)
	}
	text, refs := Cite(content, nil, func(string) []Line { return lines })
	if len(aliases) > 0 {
		var more map[string]Ref
		text, more = Cite(LinkBareAliases(text, aliases), aliases, linesOf)
		for k, v := range more {
			refs[k] = v
		}
	}
	raw, _ := json.Marshal(refs)
	now := NowISO()
	res, err := DB.X("INSERT INTO insights(rec_id, kind, content, refs, model, created_at) VALUES(?,?,?,?,?,?)",
		id, kind, text, string(raw), route.Label(), now)
	if err != nil {
		return Insight{}, err
	}
	changed(id)
	return Insight{ID: res.LastInsertID, RecID: id, Kind: kind, Content: text, Refs: refs, Model: route.Label(), CreatedAt: now}, nil
}

// InsightsOf are a recording's saved insights, newest first.
func InsightsOf(id string) []Insight {
	rows, _ := DB.Q("SELECT * FROM insights WHERE rec_id=? ORDER BY id DESC", id)
	out := []Insight{}
	for _, r := range rows {
		in := Insight{ID: r.I("id"), RecID: r.S("rec_id"), Kind: r.S("kind"), Content: r.S("content"), Model: r.S("model"),
			CreatedAt: r.S("created_at"), Refs: map[string]Ref{}}
		_ = json.Unmarshal([]byte(r.S("refs")), &in.Refs)
		out = append(out, in)
	}
	return out
}

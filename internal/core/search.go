package core

// Search lines and notes: as said, by misheard forms the library has learned,
// and by sound. "嘉慧" finds lines that say 嘉慧, lines that say a form the word
// list or the notes recorded as misheard (见伟), and lines that sound the same
// (剑伟, Jianwei).

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const (
	maxLinesPerRec = 40
	maxRecs        = 60
)

// Span is a highlighted range in characters.
type Span [2]int

// HitLine is a matching line.
type HitLine struct {
	Idx   int     `json:"idx"`
	Start float64 `json:"start"`
	Who   string  `json:"who"`
	Text  string  `json:"text"`
	Match string  `json:"match"`
	Spans []Span  `json:"spans"`
}

// HitNote is a matching part of the notes.
type HitNote struct {
	Field string   `json:"field"`
	T     *float64 `json:"t"`
	Text  string   `json:"text"`
	Spans []Span   `json:"spans"`
	Match string   `json:"match"`
}

// HitRec is one recording in the results.
type HitRec struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Kind       string    `json:"kind"`
	RecordedAt string    `json:"recorded_at"`
	Duration   float64   `json:"duration"`
	Summary    string    `json:"summary"`
	Score      int       `json:"score"`
	NoteTotal  int       `json:"note_total"`
	Total      int       `json:"total"`
	Lines      []HitLine `json:"lines"`
	Notes      []HitNote `json:"notes"`
}

// SearchResult lists recordings, best first, and the forms that were looked for.
type SearchResult struct {
	Total      int      `json:"total"`
	Offset     int      `json:"offset"`
	Query      string   `json:"query"`
	Forms      []string `json:"forms"`
	Recordings []HitRec `json:"recordings"`
}

// HomophoneSpans finds where text sounds like key.
func HomophoneSpans(text, key string) []Span {
	rs := []rune(text)
	spans := []Span{}
	for i := 0; i < len(rs); {
		p := charKey(rs[i])
		if p == "" || !strings.HasPrefix(key, p) {
			i++
			continue
		}
		acc, j := "", i
		for j < len(rs) && len(acc) < len(key) {
			pj := charKey(rs[j])
			if pj == "" {
				if acc != "" {
					break
				}
				j++
				continue
			}
			acc += pj
			j++
			if !strings.HasPrefix(key, acc) {
				break
			}
		}
		if acc == key {
			spans = append(spans, Span{i, j})
			i = j
		} else {
			i++
		}
	}
	return spans
}

// TextSpans finds form in text, ignoring case, in characters.
func TextSpans(text, form string) []Span {
	spans := []Span{}
	if form == "" {
		return spans
	}
	low, f := []rune(text), []rune(form)
	for i := 0; i+len(f) <= len(low); {
		if strings.EqualFold(string(low[i:i+len(f)]), form) {
			spans = append(spans, Span{i, i + len(f)})
			i += len(f)
		} else {
			i++
		}
	}
	return spans
}

func mergeSpans(spans []Span) []Span {
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	out := []Span{}
	for _, s := range spans {
		if n := len(out); n > 0 && s[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], s[1])
		} else {
			out = append(out, s)
		}
	}
	return out
}

// KnownForms are groups of spellings of the same thing: the word list, and
// terms the notes recorded as misheard.
func KnownForms() [][]string {
	groups := [][]string{}
	for _, v := range Vocab() {
		groups = append(groups, append([]string{v.Word}, v.Heard...))
	}
	rows, _ := DB.Q("SELECT notes FROM recordings WHERE notes<>''")
	for _, r := range rows {
		var n Notes
		if json.Unmarshal([]byte(r.S("notes")), &n) != nil {
			continue
		}
		for _, t := range n.Terms {
			if len(t.Heard) > 0 {
				groups = append(groups, append([]string{t.Name}, t.Heard...))
			}
		}
	}
	return groups
}

var digitNames = strings.NewReplacer("0", "零", "1", "一", "2", "二", "3", "三", "4", "四", "5", "五", "6", "六", "7", "七", "8", "八", "9", "九") // i18n:off

// Expand is a word with every spelling the library knows for it.
func Expand(word string, groups [][]string) []string {
	forms := []string{word}
	if cn := digitNames.Replace(word); cn != word {
		forms = append(forms, cn)
	}
	w := Norm(word)
	for _, g := range groups {
		hit := false
		for _, f := range g {
			nf := Norm(f)
			if runeLen(nf) >= 2 && (strings.Contains(nf, w) || strings.Contains(w, nf)) {
				hit = true
				break
			}
		}
		if hit {
			for _, f := range g {
				if f != "" && !contains(forms, f) {
					forms = append(forms, f)
				}
			}
		}
	}
	return forms
}

var splitter = regexp.MustCompile(`[\s,，、;；]+`)
var asciiPhrase = regexp.MustCompile(`^[A-Za-z0-9 .\-]+$`)

// Keywords splits a query, keeping an English phrase whole when the library knows it.
func Keywords(query string, groups [][]string) []string {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	parts := []string{}
	for _, p := range splitter.Split(q, -1) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) > 1 && asciiPhrase.MatchString(q) {
		if len(Expand(q, groups)) > 1 {
			return []string{q}
		}
		if r, _ := DB.Q1(`SELECT 1 AS x FROM lines_fts WHERE text LIKE ? ESCAPE '\' LIMIT 1`, like(q)); r != nil {
			return []string{q}
		}
	}
	if len(parts) > 6 {
		parts = parts[:6]
	}
	return parts
}

func like(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "%", `\%`)
	s = strings.ReplaceAll(s, "_", `\_`)
	return "%" + s + "%"
}

type hitAcc struct {
	rec   string
	idx   int
	text  string
	match string
	words map[int]bool
	spans []Span
}

// Search looks for a query in every recording, or only in recIDs when given.
func Search(query string, recIDs []string, perRec int) SearchResult {
	return SearchPage(query, recIDs, perRec, 0, maxRecs, 0)
}

// SearchPage limits recordings only after grouping and scoring. No single
// long transcript can use up the page on behalf of other recordings.
func SearchPage(query string, recIDs []string, perRec, offset, limit, lineOffset int) SearchResult {
	offset = max(0, offset)
	lineOffset = max(0, lineOffset)
	if limit <= 0 {
		limit = maxRecs
	}
	if perRec <= 0 {
		perRec = maxLinesPerRec
	}
	groups := KnownForms()
	words := Keywords(query, groups)
	res := SearchResult{Offset: offset, Query: query, Forms: []string{}, Recordings: []HitRec{}}
	if len(words) == 0 || (recIDs != nil && len(recIDs) == 0) {
		return res
	}
	scope, scopeArgs := "", []any{}
	if recIDs != nil {
		scope = " AND rec_id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(recIDs)), ",") + ")"
		for _, id := range recIDs {
			scopeArgs = append(scopeArgs, id)
		}
	}
	hits := map[string]*hitAcc{}
	order := []string{}
	notes := map[string][]HitNote{}
	titles, _ := DB.Q("SELECT id AS rec_id,title AS text FROM recordings WHERE 1"+strings.Replace(scope, "rec_id", "id", 1), scopeArgs...)
	rank := map[string]int{"exact": 3, "alias": 2, "sound": 1}
	for wi, word := range words {
		forms := Expand(word, groups)
		for _, f := range forms {
			if !contains(res.Forms, f) {
				res.Forms = append(res.Forms, f)
			}
		}
		type check struct{ col, value, how string }
		checks := []check{}
		for _, f := range forms {
			how := "alias"
			if f == word {
				how = "exact"
			}
			checks = append(checks, check{"text", f, how})
		}
		keys := map[string]bool{}
		for _, f := range forms {
			if HasCJK(f) || isASCII(f) {
				if k := PinyinKey(f); len(k) >= 4 {
					keys[k] = true
				}
			}
		}
		sounds := make([]string, 0, len(keys))
		for k := range keys {
			sounds = append(sounds, k)
		}
		sort.Strings(sounds)
		for _, k := range sounds {
			checks = append(checks, check{"py", k, "sound"})
		}
		for _, c := range checks {
			// SQLite LIKE folds ASCII only. For non-ASCII text let Go do
			// Unicode case folding and measure highlights in the original runes.
			predicate := c.col + ` LIKE ? ESCAPE '\'`
			if c.col == "text" && strings.IndexFunc(c.value, func(r rune) bool { return r > unicode.MaxASCII && unicode.SimpleFold(r) != r }) >= 0 {
				predicate = "(" + predicate + " OR text GLOB '*[^ -~]*')"
			}
			params := append([]any{like(c.value)}, scopeArgs...)
			rows, _ := DB.Q("SELECT rec_id,idx,text FROM lines_fts WHERE "+predicate+scope, params...)
			for _, r := range rows {
				var spans []Span
				if c.col == "text" {
					spans = TextSpans(r.S("text"), c.value)
					if len(spans) == 0 {
						continue
					}
				} else {
					spans = HomophoneSpans(r.S("text"), c.value)
				}
				key := r.S("rec_id") + "#" + r.S("idx")
				h := hits[key]
				if h == nil {
					h = &hitAcc{rec: r.S("rec_id"), idx: int(r.I("idx")), text: r.S("text"), match: c.how, words: map[int]bool{}}
					hits[key] = h
					order = append(order, key)
				}
				h.words[wi] = true
				if rank[c.how] > rank[h.match] {
					h.match = c.how
				}
				h.spans = append(h.spans, spans...)
			}
			nrows, _ := DB.Q("SELECT rec_id,field,t,text FROM notes_fts WHERE "+predicate+scope+" ORDER BY rowid", params...)
			if c.col == "text" {
				for _, r := range titles {
					if len(TextSpans(r.S("text"), c.value)) > 0 {
						r["field"] = "title"
						nrows = append(nrows, r)
					}
				}
			}
			for _, r := range nrows {
				rid := r.S("rec_id")
				dup := false
				for _, x := range notes[rid] {
					if x.Text == r.S("text") {
						dup = true
						break
					}
				}
				if dup {
					continue
				}
				var spans []Span
				if c.col == "text" {
					spans = TextSpans(r.S("text"), c.value)
					if len(spans) == 0 {
						continue
					}
				} else {
					spans = HomophoneSpans(r.S("text"), c.value)
				}
				notes[rid] = append(notes[rid], HitNote{Field: r.S("field"), T: r.FPtr("t"), Text: r.S("text"), Spans: spans, Match: c.how})
			}
		}
	}
	byRec := map[string][]*hitAcc{}
	for _, k := range order {
		h := hits[k]
		byRec[h.rec] = append(byRec[h.rec], h)
	}
	ids := map[string]bool{}
	for id := range byRec {
		ids[id] = true
	}
	for id := range notes {
		ids[id] = true
	}
	owner := LoadSettings().OwnerName
	for id := range ids {
		rec := GetRec(id)
		if rec == nil {
			continue
		}
		lines := byRec[id]
		sort.Slice(lines, func(i, j int) bool { return lines[i].idx < lines[j].idx })
		shown := lines[min(len(lines), lineOffset):]
		if len(shown) > perRec {
			shown = shown[:perRec]
		}
		meta := map[int]Row{}
		for rest := shown; len(rest) > 0; {
			shown := rest[:min(len(rest), 900)]
			rest = rest[len(shown):]
			ph := strings.TrimSuffix(strings.Repeat("?,", len(shown)), ",")
			a := []any{id}
			for _, h := range shown {
				a = append(a, h.idx)
			}
			rows, _ := DB.Q("SELECT idx, start, speaker FROM lines WHERE rec_id=? AND idx IN ("+ph+")", a...)
			for _, r := range rows {
				meta[int(r.I("idx"))] = r
			}
		}
		out := HitRec{ID: id, Title: rec.Title, Kind: rec.Kind, RecordedAt: rec.RecordedAt, Duration: rec.Duration,
			Summary: rec.Summary, Total: len(lines), Lines: []HitLine{}, Notes: []HitNote{}}
		covered := map[int]bool{}
		score := 0
		for _, h := range lines {
			for w := range h.words {
				covered[w] = true
			}
			score += rank[h.match]
		}
		for _, h := range shown {
			m := meta[h.idx]
			who := ""
			if m != nil && m.I("speaker") >= 0 {
				who = SpeakerLabel(int(m.I("speaker")), rec.Speakers, owner)
			}
			start := 0.0
			if m != nil {
				start = m.F("start")
			}
			out.Lines = append(out.Lines, HitLine{Idx: h.idx, Start: start, Who: who, Text: h.text, Match: h.match, Spans: mergeSpans(h.spans)})
		}
		out.NoteTotal = len(notes[id])
		ns := notes[id][min(len(notes[id]), lineOffset):]
		if len(ns) > perRec {
			ns = ns[:perRec]
		}
		out.Notes = append(out.Notes, ns...)
		out.Score = len(covered)*100 + score + 5*len(notes[id])
		res.Recordings = append(res.Recordings, out)
	}
	sort.SliceStable(res.Recordings, func(i, j int) bool {
		a, b := res.Recordings[i], res.Recordings[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.RecordedAt == b.RecordedAt {
			return a.ID < b.ID
		}
		return a.RecordedAt > b.RecordedAt
	})
	res.Total = len(res.Recordings)
	res.Recordings = res.Recordings[min(res.Total, offset):]
	if len(res.Recordings) > limit {
		res.Recordings = res.Recordings[:limit]
	}
	return res
}

// FindIn is every matching line of one recording.
func FindIn(id, query string) []HitLine {
	res := Search(query, []string{id}, int(^uint(0)>>1))
	if len(res.Recordings) == 0 {
		return []HitLine{}
	}
	return res.Recordings[0].Lines
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

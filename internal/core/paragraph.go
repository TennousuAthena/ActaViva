package core

// Editing a stretch of a transcript: its words, where it is cut, and who
// says each part. The lines keep their times: the new words are laid over
// the old ones, so each line keeps the piece of text that was its own, and a
// cut inside a line falls at the quietest moment near where the words are.
// What counts lines (the notes' evidence, fixes that can be undone) follows
// when their numbers change, and the diarization follows when a voice does,
// so voiceprints made later don't take in someone else.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"actaviva/internal/sqlite"
)

// EditPart is one part of an edited stretch.
type EditPart struct {
	// Speaker is a voice of the recording, or -1 for none.
	Speaker int `json:"speaker"`
	// Name, when given, says who speaks instead: a voice of the recording
	// that has this name, or else a new one that gets it.
	Name string `json:"name"`
	Text string `json:"text"`
}

// EditResult is an edit made: its id (for Undo), the lines that now stand
// where the edited ones did, and whether a voice changed.
type EditResult struct {
	ID       int64 `json:"id"`
	From     int   `json:"from"`
	Count    int   `json:"count"`
	Speakers bool  `json:"speakers"`
}

var (
	errStale     = i18n.Error("原文已变化，请重试")
	errNoRec     = i18n.Error("录音不存在")
	errLastLine  = i18n.Error("原文不能为空")
	errLaterEdit = i18n.Error("请先撤销之后的修改")
	errBusy      = i18n.Error("正在处理，完成后可修改原文")
)

// piece is a line of the new text: where it lies in the new text and in the
// old, and the old line it comes from.
type piece struct {
	part, src  int
	text       string
	start, end float64
}

// EditLines gives the count lines from line from new words and voices. was
// is the text they had when the user began, joined; when it isn't any more
// the edit is refused. Parts without words are dropped.
func EditLines(id string, from, count int, was string, parts []EditPart) (EditResult, error) {
	rec := GetRec(id)
	if rec == nil {
		return EditResult{}, errNoRec
	}
	if rec.Status == "processing" { // notes being written cite the lines as they are
		return EditResult{}, errBusy
	}
	all := GetLines(id)
	if from = findLines(all, from, count, was); from < 0 {
		return EditResult{}, errStale
	}
	old := all[from : from+count]
	speakers := map[string]string{}
	for k, v := range rec.Speakers {
		speakers[k] = v
	}
	// Someone who says nothing isn't a voice of the recording.
	parts = slices.DeleteFunc(slices.Clone(parts), func(p EditPart) bool { return strings.TrimSpace(p.Text) == "" })
	resolveParts(all, speakers, parts)
	ps := layOver(old, parts, clockOf(id))
	fresh := make([]Line, len(ps))
	for i, p := range ps {
		o := old[p.src]
		l := Line{Start: p.start, End: p.end, Speaker: parts[p.part].Speaker, Conf: o.Conf, Text: p.text}
		if l.Speaker != o.Speaker {
			l.Conf = 1 // the user says so
		}
		fresh[i] = l
	}
	if len(fresh) == 0 && len(all) == count {
		return EditResult{}, errLastLine
	}
	if slices.EqualFunc(old, fresh, sameLine) {
		return EditResult{From: from, Count: count}, nil
	}
	res := EditResult{From: from, Count: len(fresh)}
	moved := make([][]int, count) // old line → new ones
	for i, p := range ps {
		moved[p.src] = append(moved[p.src], i)
		res.Speakers = res.Speakers || fresh[i].Speaker != old[p.src].Speaker
	}
	e := lineEdit{From: from, Old: old, New: fresh, Moved: moved, Speakers: rec.Speakers, EditedAt: rec.EditedAt}
	var err error
	if res.ID, err = swapLines(rec, all, from, count, fresh, moved, speakers, NowISO(), &e, 0); err != nil {
		return EditResult{}, err
	}
	if res.Speakers {
		relabel(id, fresh, func(i int) bool { return fresh[i].Speaker != old[ps[i].src].Speaker })
	}
	Refresh(id)
	return res, nil
}

// findLines is where the count lines that say was are: at from, or, when an
// edit elsewhere has moved them since, the one other place; -1 for none.
func findLines(all []Line, from, count int, was string) int {
	at := func(i int) bool { return i >= 0 && count > 0 && i+count <= len(all) && joinText(all[i:i+count]) == was }
	if at(from) {
		return from
	}
	found := -1
	for i := range all {
		if at(i) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func sameLine(a, b Line) bool {
	return a.Text == b.Text && a.Speaker == b.Speaker && a.Start == b.Start && a.End == b.End
}

func joinText(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text)
	}
	return b.String()
}

// resolveParts turns names into voices, new ones numbered after all others.
func resolveParts(all []Line, speakers map[string]string, parts []EditPart) {
	next := 0
	for _, l := range all {
		next = max(next, l.Speaker+1)
	}
	for k := range speakers {
		if n, err := strconv.Atoi(k); err == nil {
			next = max(next, n+1)
		}
	}
	o := LoadSettings().OwnerName
	voices := map[int]bool{}
	for _, l := range all {
		if l.Speaker >= 0 {
			voices[l.Speaker] = true
		}
	}
	made := map[string]int{}
	for i := range parts {
		name := strings.TrimSpace(parts[i].Name)
		if name == "" {
			if !voices[parts[i].Speaker] {
				parts[i].Speaker = -1
			}
			continue
		}
		found, ok := made[name]
		if ok {
			parts[i].Speaker = found
			continue
		}
		found = -1
		for n := range voices {
			if isCalled(name, n, speakers, o) && (found < 0 || n < found) {
				found = n
			}
		}
		if found < 0 {
			found = next
			next++
			voices[found], made[name] = true, found
			if !isNobody(name) { // 说话人3 is a voice without a name yet
				speakers[strconv.Itoa(found)] = name
			}
		}
		parts[i].Speaker = found
	}
}

// lineEdit is what Undo needs of an edit.
type lineEdit struct {
	From  int    `json:"from"`
	Old   []Line `json:"old"`
	New   []Line `json:"new"`
	Moved [][]int
	// Speakers and EditedAt are the recording's before the edit.
	Speakers map[string]string `json:"speakers"`
	EditedAt string            `json:"edited_at"`
}

// swapLines puts fresh in place of count lines, and moves with them what
// refers to lines by number. e, when given, is kept to undo it by; undone is
// the edit this undoes.
func swapLines(rec *Recording, all []Line, from, count int, fresh []Line, moved [][]int, speakers map[string]string, editedAt string, e *lineEdit, undone int64) (int64, error) {
	next := slices.Concat(all[:from], fresh, all[from+count:])
	spoken := map[string]bool{}
	for _, l := range next {
		spoken[strconv.Itoa(l.Speaker)] = true
	}
	before := map[string]bool{}
	for _, l := range all {
		before[strconv.Itoa(l.Speaker)] = true
	}
	// A voice this edit left without a line is no one in the recording.
	for k := range speakers {
		if before[k] && !spoken[k] {
			delete(speakers, k)
		}
	}
	follow := func(ev []int) []int {
		out := []int{}
		add := func(i int) {
			if i >= 0 && i < len(next) && !slices.Contains(out, i) {
				out = append(out, i)
			}
		}
		for _, i := range ev {
			switch {
			case i < from:
				add(i)
			case i >= from+count:
				add(i + len(fresh) - count)
			case len(moved[i-from]) == 0: // gone: the line where it was
				add(min(from+nearest(moved, i-from), len(next)-1))
			default:
				for _, k := range moved[i-from] {
					add(from + k)
				}
			}
		}
		sort.Ints(out)
		return out
	}
	notes := followNotes(rec.Notes, follow)
	encode := func(k string, v any) any { return encodeField(k, v) }
	var id int64
	err := DB.Tx(func(tx *sqlite.Tx) error {
		// Someone else, an agent say, may have edited since all was read.
		now, err := TxQ(tx, "SELECT speaker, text FROM lines WHERE rec_id=? ORDER BY idx", rec.ID)
		if err != nil {
			return err
		}
		if !slices.EqualFunc(now, all, func(r Row, l Line) bool { return r.S("text") == l.Text && int(r.I("speaker")) == l.Speaker }) {
			return errStale
		}
		if err := replaceLines(tx, rec.ID, next); err != nil {
			return err
		}
		if _, err := TxX(tx, "UPDATE recordings SET notes=?, speakers=?, edited_at=?, updated_at=? WHERE id=?",
			encode("notes", notes), encode("speakers", speakers), editedAt, NowISO(), rec.ID); err != nil {
			return err
		}
		rows, err := TxQ(tx, "SELECT id, changes FROM corrections WHERE rec_id=? AND undone=0 AND source!='edit'", rec.ID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			var c correction
			if json.Unmarshal([]byte(r.S("changes")), &c) != nil {
				continue
			}
			kept := [][2]any{}
			for _, ch := range c.Lines {
				f, _ := ch[0].(float64)
				i := int(f)
				if i >= from && i < from+count {
					// Undoing a fix writes a whole line back: only one that is
					// still as it was.
					if m := moved[i-from]; len(m) != 1 || fresh[m[0]].Text != all[i].Text {
						continue
					}
				}
				if to := follow([]int{i}); len(to) == 1 {
					kept = append(kept, [2]any{to[0], ch[1]})
				}
			}
			c.Lines, c.Notes = kept, followNotes(c.Notes, follow)
			c.After = followNotes(c.After, follow)
			raw, _ := json.Marshal(c)
			if _, err := TxX(tx, "UPDATE corrections SET changes=? WHERE id=?", string(raw), r.I("id")); err != nil {
				return err
			}
		}
		// A finished to-do the notes no longer have still cites its lines.
		if rows, err = TxQ(tx, "SELECT id, evidence FROM todos WHERE rec_id=?", rec.ID); err != nil {
			return err
		}
		for _, r := range rows {
			var ev []int
			if json.Unmarshal([]byte(r.S("evidence")), &ev) != nil || len(ev) == 0 {
				continue
			}
			raw, _ := json.Marshal(follow(ev))
			if _, err := TxX(tx, "UPDATE todos SET evidence=? WHERE id=?", string(raw), r.I("id")); err != nil {
				return err
			}
		}
		if undone > 0 {
			_, err := TxX(tx, "UPDATE corrections SET undone=1 WHERE id=?", undone)
			return err
		}
		raw, _ := json.Marshal(e)
		res, err := TxX(tx, "INSERT INTO corrections(rec_id, heard, word, changes, created_at, source) VALUES(?,'','',?,?,'edit')",
			rec.ID, string(raw), NowISO())
		id = res.LastInsertID
		return err
	})
	return id, err
}

// nearest is the new line closest to where an old line without one was.
func nearest(moved [][]int, i int) int {
	for k := i - 1; k >= 0; k-- {
		if n := len(moved[k]); n > 0 {
			return moved[k][n-1]
		}
	}
	return 0
}

// followNotes is n with its evidence's line numbers carried over.
func followNotes(n *Notes, follow func([]int) []int) *Notes {
	if n == nil {
		return nil
	}
	raw, _ := json.Marshal(n)
	var m Notes
	if json.Unmarshal(raw, &m) != nil {
		return n
	}
	for i := range m.Topics {
		t := &m.Topics[i]
		t.Ev = follow(t.Ev)
		for k := range t.Points {
			t.Points[k].Ev = follow(t.Points[k].Ev)
		}
		if t.Fishbone != nil {
			for k := range t.Fishbone.Branches {
				t.Fishbone.Branches[k].Ev = follow(t.Fishbone.Branches[k].Ev)
			}
		}
	}
	for _, xs := range [][]Item{m.Conclusions, m.Todos, m.Questions} {
		for i := range xs {
			xs[i].Ev = follow(xs[i].Ev)
		}
	}
	return &m
}

// undoEdit puts back the lines an edit changed, when nothing changed the
// transcript since.
func undoEdit(rec *Recording, id int64, changes, at string) (int, error) {
	var e lineEdit
	if err := json.Unmarshal([]byte(changes), &e); err != nil {
		return 0, err
	}
	if rec.Status == "processing" {
		return 0, errBusy
	}
	if rec.NotesAt > at { // the notes are of the edited words
		e.EditedAt = NowISO()
	}
	if row, _ := DB.Q1("SELECT 1 AS x FROM corrections WHERE rec_id=? AND undone=0 AND id>?", rec.ID, id); row != nil {
		return 0, errLaterEdit
	}
	all := GetLines(rec.ID)
	if e.From+len(e.New) > len(all) || !slices.EqualFunc(all[e.From:e.From+len(e.New)], e.New, func(a, b Line) bool { return a.Text == b.Text }) {
		return 0, errStale
	}
	back := make([][]int, len(e.New))
	for i, to := range e.Moved {
		for _, k := range to {
			back[k] = append(back[k], i)
		}
	}
	// Names given since stay; the voices the edit took away or brought come
	// back or go.
	speakers := map[string]string{}
	for k, v := range rec.Speakers {
		speakers[k] = v
	}
	for k, v := range e.Speakers {
		if _, ok := speakers[k]; !ok {
			speakers[k] = v
		}
	}
	now := all[e.From : e.From+len(e.New)]
	if _, err := swapLines(rec, all, e.From, len(e.New), e.Old, back, speakers, e.EditedAt, nil, id); err != nil {
		return 0, err
	}
	relabel(rec.ID, e.Old, func(i int) bool {
		return len(e.Moved[i]) == 0 || slices.ContainsFunc(e.Moved[i], func(k int) bool { return now[k].Speaker != e.Old[i].Speaker })
	})
	Refresh(rec.ID)
	return len(e.Old), nil
}

// UndoLast undoes a recording's last edit or fix.
func UndoLast(id string) (int, error) {
	last := LastEdit(id)
	if last == 0 {
		return 0, i18n.Error("没有可撤销的修改")
	}
	return Undo(id, last)
}

// LastEdit is a recording's last edit or fix that can be undone, 0 for none.
func LastEdit(id string) int64 {
	row, _ := DB.Q1("SELECT id FROM corrections WHERE rec_id=? AND undone=0 AND source!='auto' ORDER BY id DESC LIMIT 1", id)
	if row == nil {
		return 0
	}
	return row.I("id")
}

// MARK: - Laying new words over old lines

// layOver cuts the parts' text into lines: where a part ends, and where the
// old lines did. clock tells when a cut inside a line is, from how far into
// its characters it falls.
func layOver(old []Line, parts []EditPart, clock func(l Line, f float64) float64) []piece {
	var o, n []rune
	bounds := []int{0} // where old lines start in o, and its end
	for _, l := range old {
		o = append(o, []rune(l.Text)...)
		bounds = append(bounds, len(o))
	}
	type cut struct{ at, before, after, part int } // in n; in o for the piece before and after it
	ends := []int{}
	for _, p := range parts {
		n = append(n, []rune(strings.Join(strings.Fields(strings.ReplaceAll(p.Text, "\n", " ")), " "))...)
		ends = append(ends, len(n))
	}
	toNew, toOld := alignText(o, n)
	cuts := []cut{{0, 0, 0, 0}}
	for _, b := range bounds[1 : len(bounds)-1] {
		at := carry(b, toNew, len(n))
		// Rewriting a paragraph can put an old timestamp inside a new
		// word. Keep that word intact. A user-specified cut still wins.
		if at > 0 && at < len(n) {
			if wordBoundary(n[at-1], n[at]) {
				continue
			}
			// Don't trim an explicit space at a mixed-script boundary.
			space := at
			if n[at-1] == ' ' {
				space--
			}
			if space > 0 && space+1 < len(n) && n[space] == ' ' && !wordBoundary(n[space-1], n[space+1]) {
				continue
			}
		}
		cuts = append(cuts, cut{at: at, before: b, after: b, part: -1})
	}
	for i, e := range ends {
		if i < len(ends)-1 {
			q := carry(e, toOld, len(o))
			cuts = append(cuts, cut{at: e, before: q, after: q, part: i + 1})
		}
	}
	cuts = append(cuts, cut{len(n), len(o), len(o), len(parts)})
	sort.SliceStable(cuts, func(i, j int) bool { return cuts[i].at < cuts[j].at })
	// Cuts at one place are one: an old line's end says best where it is in
	// the old text.
	merged := []cut{}
	for _, c := range cuts {
		if k := len(merged) - 1; k >= 0 && merged[k].at == c.at {
			m := &merged[k]
			switch {
			case c.part >= 0 && m.part < 0:
				m.part = c.part
			case c.part < 0 && m.part >= 0 && c.at > 0 && c.at < len(n):
				m.before, m.after = c.before, c.after
			case c.part < 0:
				m.before, m.after = min(m.before, c.before), max(m.after, c.after)
			case c.part > m.part:
				m.part = c.part
			}
			continue
		}
		merged = append(merged, c)
	}
	lineAt := func(q int) int {
		i := sort.SearchInts(bounds, q+1) - 1
		return max(0, min(i, len(old)-1))
	}
	times := map[int]float64{}
	timeAt := func(q int, end bool) float64 {
		i := lineAt(q)
		if end && q > 0 && q == bounds[i] {
			return old[i-1].End
		}
		if q <= bounds[i] {
			return old[i].Start
		}
		if q >= bounds[i+1] {
			return old[i].End
		}
		if t, ok := times[q]; ok {
			return t
		}
		l := old[i]
		t := clock(l, float64(q-bounds[i])/float64(bounds[i+1]-bounds[i]))
		times[q] = math.Round(min(max(t, l.Start), l.End)*1000) / 1000
		return times[q]
	}
	out := []piece{}
	widths := []int{} // in the old text
	part, high := 0, 0
	for i := 0; i+1 < len(merged); i++ {
		a, b := merged[i], merged[i+1]
		if a.part >= 0 {
			part = a.part
		}
		for part < len(ends) && ends[part] <= a.at { // parts without words
			part++
		}
		text := strings.TrimSpace(string(n[a.at:b.at]))
		if text == "" || part >= len(parts) {
			continue
		}
		q0, q1 := max(a.after, high), max(b.before, a.after, high)
		high = q1
		// Bare punctuation belongs to the words before it.
		if k := len(out) - 1; k >= 0 && out[k].part == part && !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			out[k].text += text
			out[k].end = max(out[k].end, timeAt(q1, true))
			widths[k] += q1 - q0
			continue
		}
		src := lineAt(q0)
		if q0 == q1 && q0 > 0 { // words added: they go with the line they follow
			src = lineAt(q0 - 1)
		}
		out = append(out, piece{part: part, src: src, text: text, start: timeAt(q0, q0 == q1), end: timeAt(q1, true)})
		widths = append(widths, q1-q0)
	}
	shareTime(out, widths)
	return out
}

// shareTime gives lines that are all new, which have no time of their own,
// some of the line before them (or after, at the start), by their length.
func shareTime(ps []piece, widths []int) {
	for i := 0; i < len(ps); {
		j := i + 1
		for j < len(ps) && widths[j] == 0 {
			j++
		}
		if widths[i] == 0 && j < len(ps) { // new lines at the start
			for j++; j < len(ps) && widths[j] == 0; j++ {
			}
		}
		if j-i > 1 {
			a, b, total := math.Inf(1), math.Inf(-1), 0
			for _, p := range ps[i:j] {
				a, b, total = min(a, p.start), max(b, p.end), total+runeLen(p.text)
			}
			at := a
			for k := i; k < j; k++ {
				ps[k].start = math.Round(at*1000) / 1000
				at += (b - a) * float64(runeLen(ps[k].text)) / float64(total)
				ps[k].end = math.Round(at*1000) / 1000
			}
		}
		i = j
	}
}

// alignText pairs the characters two texts have in common, in order: for
// each of one text its place in the other, or -1.
func alignText(a, b []rune) (ab, ba []int) {
	ab, ba = make([]int, len(a)), make([]int, len(b))
	for i := range ab {
		ab[i] = -1
	}
	for i := range ba {
		ba[i] = -1
	}
	pair := func(i, j int) { ab[i], ba[j] = j, i }
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		pair(head, head)
		head++
	}
	ea, eb := len(a), len(b)
	for ea > head && eb > head && a[ea-1] == b[eb-1] {
		ea--
		eb--
		pair(ea, eb)
	}
	n, m := ea-head, eb-head
	if n == 0 || m == 0 || n*m > 25_000_000 {
		return ab, ba // what is left has nothing in common, or is too long to tell
	}
	// The longest common subsequence of the middle.
	w := m + 1
	best := make([]uint16, (n+1)*w)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[head+i] == b[head+j] {
				best[i*w+j] = best[(i+1)*w+j+1] + 1
			} else {
				best[i*w+j] = max(best[(i+1)*w+j], best[i*w+j+1])
			}
		}
	}
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case a[head+i] == b[head+j]:
			pair(head+i, head+j)
			i++
			j++
		case best[(i+1)*w+j] >= best[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	return ab, ba
}

// carry is where a cut before character p of a text comes in the other one:
// before the character p is there, or after the one before it; between two
// that have changed, in proportion.
func carry(p int, match []int, other int) int {
	if p < len(match) && match[p] >= 0 {
		return match[p]
	}
	if p > 0 && match[p-1] >= 0 {
		return match[p-1] + 1
	}
	a, at := 0, 0
	for i := p - 1; i >= 0; i-- {
		if match[i] >= 0 {
			a, at = i+1, match[i]+1
			break
		}
	}
	b, bt := len(match), other
	for i := p; i < len(match); i++ {
		if match[i] >= 0 {
			b, bt = i, match[i]
			break
		}
	}
	if b <= a {
		return at
	}
	return at + int(math.Round(float64(bt-at)*float64(p-a)/float64(b-a)))
}

// levelsPer is how many levels a second of sound gives a clock.
const levelsPer = 50

// clockOf times words inside a recording's lines: given a line and how far
// into its characters a cut is (0 to 1), the quietest moment near there,
// where one voice most likely stops and the next begins. Without audio,
// words take even time, as the transcript's own do (sentenceSegments).
func clockOf(id string) func(l Line, f float64) float64 {
	audio := filepath.Join(RecDir(id), "audio.m4a")
	heard := map[float64][]float64{}
	return func(l Line, f float64) float64 {
		even := l.Start + (l.End-l.Start)*f
		if l.End-l.Start < 0.4 || !isFile(audio) {
			return even
		}
		levels, ok := heard[l.Start]
		if !ok {
			levels = levelsOf(audio, l.Start, l.End)
			heard[l.Start] = levels
		}
		// The mean of 140 ms, a little dearer the further it is from there.
		best, cut, at := math.Inf(1), even, f*float64(len(levels))
		for i := max(3, int(at-1.2*levelsPer)); i < min(len(levels)-3, int(at+1.2*levelsPer)); i++ {
			mean := 0.0
			for _, v := range levels[i-3 : i+4] {
				mean += v / 7
			}
			if cost := mean + 8*math.Abs(float64(i)-at)/levelsPer; cost < best {
				best, cut = cost, l.Start+(float64(i)+0.5)/levelsPer
			}
		}
		return cut
	}
}

// levelsOf is how loud a stretch of a recording is, in dB, levelsPer a
// second; nil when it can't be read.
func levelsOf(audio string, from, to float64) []float64 {
	tmp, err := os.CreateTemp("", "actaviva-*.wav")
	if err != nil {
		return nil
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if toWAV(context.Background(), audio, tmp.Name(), 16000, from, to-from) != nil {
		return nil
	}
	w, err := openWAV(tmp.Name())
	if err != nil {
		return nil
	}
	defer w.f.Close()
	b, err := w.read(0, w.frames)
	if err != nil {
		return nil
	}
	const size = 2 * 16000 / levelsPer // bytes a level
	levels := []float64{}
	for i := 0; i+size <= len(b); i += size {
		sum := 0.0
		for k := i; k < i+size; k += 2 {
			v := float64(int16(uint16(b[k]) | uint16(b[k+1])<<8))
			sum += v * v
		}
		levels = append(levels, 20*math.Log10(math.Sqrt(sum/(size/2))+1))
	}
	return levels
}

// MARK: - The diarization

// relabel says in the recording's diarization who speaks the lines that
// changed their voice.
func relabel(id string, lines []Line, moved func(i int) bool) {
	path := filepath.Join(RecDir(id), "diarization.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	a := strings.Index(string(raw), "{")
	d := map[string]json.RawMessage{}
	if a < 0 || json.Unmarshal(raw[a:], &d) != nil {
		return
	}
	segs := segmentsOf(raw)
	for i, l := range lines {
		if moved(i) && l.End > l.Start {
			segs = sayWho(segs, l.Start, l.End, l.Speaker)
		}
	}
	out, _ := json.Marshal(segs)
	d["segments"] = out
	out, _ = json.MarshalIndent(d, "", "  ")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, out, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// sayWho gives a stretch of a diarization to one voice (none for -1).
func sayWho(segs []segment, a, b float64, speaker int) []segment {
	r := func(x float64) float64 { return math.Round(x*1000) / 1000 }
	out := []segment{}
	put := func(from, to float64, sp int) {
		if to-from > 0.05 {
			out = append(out, segment{Start: r(from), End: r(to), Speaker: sp, Duration: r(to - from)})
		}
	}
	for _, s := range segs {
		if s.End <= a || s.Start >= b {
			out = append(out, s)
			continue
		}
		put(s.Start, a, s.Speaker)
		put(b, s.End, s.Speaker)
	}
	if speaker >= 0 {
		put(a, b, speaker)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// MARK: - Telling who speaks

// VoiceGuess is whose voice a stretch most resembles.
type VoiceGuess struct {
	// Speaker is a voice of the recording, -1 when it's no telling. Name is
	// someone else, known by their voiceprint, who fits better than any.
	Speaker int     `json:"speaker"`
	Name    string  `json:"name"`
	Score   float64 `json:"score"`
}

const (
	// guessMin is the least speech, in seconds, a guess is made from.
	guessMin = 1.5
	// guessScore and guessMargin are how much a stretch must resemble a
	// voice, and more than the next one, for a guess. Measured on meetings,
	// nineteen in twenty are then right from 5 s on, nine in ten from 1.5 s.
	guessScore, guessMargin = 0.30, 0.08
	// turnCost is what a change of voice has to win back, in seconds of
	// speech times likeness: enough that one odd clause isn't one.
	turnCost = 0.4
	// clauseMin is the fewest characters a clause of a split has.
	clauseMin = 5
)

// GuessVoices says, for each part of an edit, whose voice it sounds like,
// going by the rest of the recording and the voiceprints.
func GuessVoices(ctx context.Context, id string, from, count int, parts []EditPart) ([]VoiceGuess, error) {
	g, spans, err := hearVoices(ctx, id, from, count, parts)
	if err != nil {
		return nil, err
	}
	defer g.close()
	out := make([]VoiceGuess, len(parts))
	for i := range parts {
		out[i] = g.guess(ctx, spans[i])
	}
	return out, ctx.Err()
}

// SplitByVoice cuts an edited stretch where another voice takes over, at
// the end of a clause. A part whose voice isn't among the recording's has
// no speaker (-1), or the name of the one whose voiceprint it is.
func SplitByVoice(ctx context.Context, id string, from, count int, parts []EditPart) ([]EditPart, error) {
	clauses := []EditPart{}
	for _, p := range parts {
		for _, c := range clausesOf(p.Text) {
			clauses = append(clauses, EditPart{Speaker: p.Speaker, Name: p.Name, Text: c})
		}
	}
	g, spans, err := hearVoices(ctx, id, from, count, clauses)
	if err != nil {
		return nil, err
	}
	defer g.close()
	voices := []int{-1} // someone else, as likely as the least a guess takes
	for sp := range g.voices {
		voices = append(voices, sp)
	}
	sort.Ints(voices)
	like := make([][]float64, len(clauses))
	for i := range clauses {
		length := 0.0
		for _, t := range spans[i] {
			length += t.b - t.a
		}
		like[i] = make([]float64, len(voices))
		if length < 0.3 {
			continue
		}
		v, err := g.embed(ctx, spans[i])
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			continue
		}
		for k, sp := range voices {
			x := guessScore
			if sp >= 0 {
				x = cosine(v, g.voices[sp])
			}
			like[i][k] = x * min(length, 6)
		}
	}
	who := likeliest(like)
	for i, k := range who {
		who[i] = voices[k]
	}
	out, heard := []EditPart{}, [][]turn{}
	for i, c := range clauses {
		if n := len(out); n > 0 && out[n-1].Speaker == who[i] {
			out[n-1].Text += c.Text
			heard[n-1] = append(heard[n-1], spans[i]...)
			continue
		}
		out = append(out, EditPart{Speaker: who[i], Text: c.Text})
		heard = append(heard, spans[i])
	}
	for i := range out {
		if out[i].Speaker < 0 {
			out[i].Name = g.guess(ctx, heard[i]).Name
		}
	}
	return out, ctx.Err()
}

// likeliest is the voice of each clause, given how much each clause is like
// each voice: the best run over all of them, changing seldom.
func likeliest(like [][]float64) []int {
	if len(like) == 0 {
		return nil
	}
	score := slices.Clone(like[0])
	came := make([][]int, len(like)) // the voice before, on the best way to each
	for i := 1; i < len(like); i++ {
		top := 0
		for k := range score {
			if score[k] > score[top] {
				top = k
			}
		}
		next := make([]float64, len(score))
		came[i] = make([]int, len(score))
		for k := range score {
			came[i][k], next[k] = k, score[k]
			if s := score[top] - turnCost; s > score[k] {
				came[i][k], next[k] = top, s
			}
			next[k] += like[i][k]
		}
		score = next
	}
	k := 0
	for j := range score {
		if score[j] > score[k] {
			k = j
		}
	}
	out := make([]int, len(like))
	for i := len(like) - 1; i >= 0; i-- {
		out[i] = k
		if i > 0 {
			k = came[i][k]
		}
	}
	return out
}

// clausesOf cuts text after its punctuation, in pieces of some length.
func clausesOf(text string) []string {
	out := []string{}
	rs := []rune(text)
	at := 0
	for i, r := range rs {
		ends := strings.ContainsRune("。？！，、；：…?!,;\n", r) || r == '.' && (i+1 == len(rs) || rs[i+1] == ' ')
		if ends && i+1-at >= clauseMin && i+1 < len(rs) {
			out = append(out, string(rs[at:i+1]))
			at = i + 1
		}
	}
	if n := len(out); n > 0 && len(rs)-at < 3 {
		out[n-1] += string(rs[at:])
	} else if at < len(rs) {
		out = append(out, string(rs[at:]))
	}
	return out
}

// guesser compares stretches of a recording with the voices around them.
type guesser struct {
	audio, dir string
	voices     map[int][]float64
	prints     []voiceprint
}

var errCantGuess = i18n.Error("此录音无法按声音识别")

// hearVoices gets ready to tell the voices of an edit's parts, and finds when
// each is spoken. It learns each voice from the recording outside the edited
// lines, where the voices may be mixed up.
func hearVoices(ctx context.Context, id string, from, count int, parts []EditPart) (*guesser, [][]turn, error) {
	if GetRec(id).IsSilentSample() {
		return nil, nil, ErrSilentSample
	}
	all := GetLines(id)
	if from < 0 || count <= 0 || from+count > len(all) {
		return nil, nil, errStale
	}
	audio := filepath.Join(RecDir(id), "audio.m4a")
	if Speech == nil || !isFile(audio) {
		return nil, nil, errCantGuess
	}
	spans := make([][]turn, len(parts))
	for _, p := range layOver(all[from:from+count], parts, clockOf(id)) {
		spans[p.part] = append(spans[p.part], turn{p.start, p.end})
	}
	dir, err := os.MkdirTemp("", "actaviva-guess")
	if err != nil {
		return nil, nil, err
	}
	g := &guesser{audio: audio, dir: dir, voices: map[int][]float64{}}
	for i := range all[from : from+count] {
		all[from+i].Speaker = -1
	}
	for sp, ts := range turnsOf(all) {
		sort.Slice(ts, func(i, j int) bool { return ts[i].b-ts[i].a > ts[j].b-ts[j].a })
		picked, total := []turn{}, 0.0
		for _, t := range ts {
			if total >= 30 || t.b-t.a < 1 {
				break
			}
			t.b = min(t.b, t.a+30-total)
			picked = append(picked, t)
			total += t.b - t.a
		}
		if total < 2 {
			continue
		}
		if v, err := g.embed(ctx, picked); err == nil {
			g.voices[sp] = v
		}
	}
	if ctx.Err() == nil {
		g.prints, _ = loadVoiceprints(ctx, VoiceprintDir, EmbedSpeaker)
	}
	if err := ctx.Err(); err != nil {
		g.close()
		return nil, nil, err
	}
	if len(g.voices) == 0 && len(g.prints) == 0 {
		g.close()
		return nil, nil, errCantGuess
	}
	return g, spans, nil
}

// turnsOf are the stretches each voice speaks in one go.
func turnsOf(lines []Line) map[int][]turn {
	out := map[int][]turn{}
	for i, l := range lines {
		if l.Speaker < 0 {
			continue
		}
		ts := out[l.Speaker]
		if n := len(ts); n > 0 && lines[i-1].Speaker == l.Speaker && l.Start-ts[n-1].b < 0.6 {
			ts[n-1].b = l.End
		} else {
			ts = append(ts, turn{l.Start, l.End})
		}
		out[l.Speaker] = ts
	}
	return out
}

func (g *guesser) close() { _ = os.RemoveAll(g.dir) }

func (g *guesser) embed(ctx context.Context, spans []turn) ([]float64, error) {
	clip := filepath.Join(g.dir, "clip.wav")
	if err := cutTurns(g.audio, spans, clip); err != nil {
		return nil, err
	}
	return EmbedSpeaker(ctx, clip, identifyEngine)
}

// guess is whose voice a stretch is, when it can tell.
func (g *guesser) guess(ctx context.Context, spans []turn) VoiceGuess {
	none := VoiceGuess{Speaker: -1}
	total := 0.0
	for _, t := range spans {
		total += t.b - t.a
	}
	if total < guessMin {
		return none
	}
	v, err := g.embed(ctx, spans)
	if err != nil {
		return none
	}
	best, next := none, 0.0
	for sp, x := range g.voices {
		if s := cosine(v, x); s > best.Score {
			best, next = VoiceGuess{Speaker: sp, Score: s}, best.Score
		} else if s > next {
			next = s
		}
	}
	// A voiceprint names someone who isn't among the voices.
	name, score := "", identifyMinScore
	for _, p := range g.prints {
		if s := cosine(v, p.emb); s >= score && s > best.Score+0.1 {
			name, score = VoiceName(p.id), s
		}
	}
	if name != "" {
		return VoiceGuess{Speaker: -1, Name: name, Score: score}
	}
	if best.Score < guessScore || best.Score-next < guessMargin {
		return none
	}
	return best
}

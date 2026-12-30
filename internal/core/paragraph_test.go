package core

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A made-up meeting: line 1 is two people's words taken for one's.
func meeting(t *testing.T) string {
	t.Helper()
	library(t)
	id := NewID()
	if _, err := InsertRec(F{"id": id, "title": "选题会", "kind": "meeting", "status": "done", "duration": 60.0, "created_at": NowISO(), "speakers": map[string]string{"0": "嘉慧"}}); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceLines(id, []Line{
		{Start: 0, End: 4, Speaker: 0, Conf: .9, Text: "今天先定选题。"},
		{Start: 5, End: 15, Speaker: 0, Conf: .9, Text: "你觉得什么时候能交我周五可以交。"},
		{Start: 16, End: 20, Speaker: 0, Conf: .9, Text: "那就周五。"},
		{Start: 21, End: 25, Speaker: 1, Conf: .9, Text: "好的没问题。"},
	}); err != nil {
		t.Fatal(err)
	}
	at := 5.0
	if err := UpdateRec(id, F{"notes": &Notes{Summary: "定了选题。", Topics: []Topic{{Title: "选题", Ev: []int{0, 1}}},
		Conclusions: []Item{{Text: "周五交", Ev: []int{2, 3}, T: &at}}, Todos: []Item{{Text: "交稿", Ev: []int{1}, T: &at}}}, "notes_at": "2026-01-01T00:00:00"}); err != nil {
		t.Fatal(err)
	}
	Refresh(id)
	return id
}

func texts(id string) []string {
	out := []string{}
	for _, l := range GetLines(id) {
		out = append(out, l.Text)
	}
	return out
}

func checkLines(t *testing.T, id string) {
	t.Helper()
	last := 0.0
	for i, l := range GetLines(id) {
		if l.Idx != i {
			t.Errorf("line %d has number %d", i, l.Idx)
		}
		if l.Start < last-0.001 || l.End < l.Start {
			t.Errorf("line %d runs %v–%v after %v", i, l.Start, l.End, last)
		}
		last = l.Start
	}
}

// Two people in one line come apart, each with their own words and time;
// what cites the lines follows, and undoing puts all of it back.
func TestSplitVoices(t *testing.T) {
	id := meeting(t)
	diar := filepath.Join(RecDir(id), "diarization.json")
	if err := os.MkdirAll(RecDir(id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(diar, []byte(`{"num_speakers":2,"segments":[{"start":0,"end":20,"speaker":0,"duration":20},{"start":21,"end":25,"speaker":1,"duration":4}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	was := GetLines(id)
	before := GetRec(id)
	res, err := EditLines(id, 0, 3, joinText(was[:3]), []EditPart{
		{Speaker: 0, Text: "今天先定选题。你觉得什么时候能交？"},
		{Name: "浩然", Text: "我周五可以交。"},
		{Speaker: 0, Text: "那就周五。"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"今天先定选题。", "你觉得什么时候能交？", "我周五可以交。", "那就周五。", "好的没问题。"}; !reflect.DeepEqual(texts(id), want) {
		t.Fatalf("lines are %q", texts(id))
	}
	checkLines(t, id)
	now := GetLines(id)
	if now[2].Speaker != 2 || now[2].Conf != 1 || now[1].Speaker != 0 || now[3].Speaker != 0 {
		t.Errorf("voices are %+v", now)
	}
	if c := now[1].End; c < 9 || c > 12 || now[2].Start != c || now[1].Start != 5 || now[2].End != 15 {
		t.Errorf("the line is cut at %v: %+v", c, now[1:3])
	}
	rec := GetRec(id)
	if rec.Speakers["2"] != "浩然" || rec.Speakers["0"] != "嘉慧" || rec.EditedAt == "" {
		t.Errorf("speakers %v, edited %q", rec.Speakers, rec.EditedAt)
	}
	if got := rec.Notes.Topics[0].Ev; !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Errorf("the topic cites %v", got)
	}
	if got := rec.Notes.Conclusions[0].Ev; !reflect.DeepEqual(got, []int{3, 4}) {
		t.Errorf("the conclusion cites %v", got)
	}
	if row, _ := DB.Q1("SELECT evidence FROM todos WHERE rec_id=?", id); row.S("evidence") != "[1,2]" {
		t.Errorf("the to-do cites %s", row.S("evidence"))
	}
	raw, _ := os.ReadFile(diar)
	segs := segmentsOf(raw)
	if len(segs) != 4 || segs[1].Speaker != 2 || segs[1].Start != now[2].Start || segs[1].End != 15 || segs[2].Start != 15 {
		t.Errorf("the diarization is %+v", segs)
	}
	if !strings.Contains(string(raw), "num_speakers") {
		t.Error("the diarization lost its other fields")
	}

	if _, err := UndoLast(id); err != nil {
		t.Fatal(err)
	}
	if got := GetLines(id); !reflect.DeepEqual(got, was) {
		t.Errorf("undone, the lines are %+v", got)
	}
	after := GetRec(id)
	if !reflect.DeepEqual(after.Notes, before.Notes) || !reflect.DeepEqual(after.Speakers, before.Speakers) || after.EditedAt != "" {
		t.Errorf("undone, the recording is %+v", after)
	}
	raw, _ = os.ReadFile(diar)
	for _, s := range segmentsOf(raw) {
		if s.Speaker == 2 {
			t.Errorf("undone, the diarization has %+v", s)
		}
	}
	if _, err := Undo(id, res.ID); err == nil {
		t.Error("undone twice")
	}
}

// Words rewritten, added and taken out keep the lines around them.
func TestEditWords(t *testing.T) {
	for _, c := range []struct {
		name  string
		parts []string
		want  []string
	}{
		{"one word", []string{"今天先定标题。你觉得什么时候能交我周五可以交。那就周五。"}, []string{"今天先定标题。", "你觉得什么时候能交我周五可以交。", "那就周五。"}},
		{"a sentence added", []string{"今天先定选题。时间也要定。你觉得什么时候能交我周五可以交。那就周五。"}, []string{"今天先定选题。时间也要定。", "你觉得什么时候能交我周五可以交。", "那就周五。"}},
		{"a line taken out", []string{"今天先定选题。那就周五。"}, []string{"今天先定选题。", "那就周五。"}},
		{"all rewritten", []string{"abc"}, nil},
		{"a line of its own", []string{"今天先定选题。", "嗯。", "你觉得什么时候能交我周五可以交。那就周五。"}, []string{"今天先定选题。", "嗯。", "你觉得什么时候能交我周五可以交。", "那就周五。"}},
		{"empty parts", []string{"", "今天先定选题。你觉得什么时候能交我周五可以交。", " ", "那就周五。", ""}, []string{"今天先定选题。", "你觉得什么时候能交我周五可以交。", "那就周五。"}},
		{"nothing left", []string{""}, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := meeting(t)
			was := GetLines(id)
			parts := []EditPart{}
			for _, p := range c.parts {
				parts = append(parts, EditPart{Text: p})
			}
			res, err := EditLines(id, 0, 3, joinText(was[:3]), parts)
			if err != nil {
				t.Fatal(err)
			}
			checkLines(t, id)
			got := texts(id)
			if got[len(got)-1] != was[3].Text {
				t.Fatalf("the line after is %q", got)
			}
			if joined := strings.Join(got[:len(got)-1], ""); joined != strings.TrimSpace(strings.Join(strings.Fields(strings.Join(c.parts, "")), "")) {
				t.Errorf("the words are %q", joined)
			}
			if c.want != nil && !reflect.DeepEqual(got[:len(got)-1], c.want) {
				t.Errorf("the lines are %q", got)
			}
			for _, l := range GetLines(id) {
				if l.End-l.Start < 0.1 {
					t.Errorf("%q has no time: %v–%v", l.Text, l.Start, l.End)
				}
			}
			if res.ID == 0 { // it came to the same words
				return
			}
			if _, err := UndoLast(id); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(GetLines(id), was) {
				t.Errorf("undone, the lines are %+v", GetLines(id))
			}
		})
	}
}

// An edit of words that are no longer there, or that would leave nothing, is
// refused; edits undo last first; a fix made before one still undoes.
func TestEditOrder(t *testing.T) {
	id := meeting(t)
	was := GetLines(id)
	if _, err := EditLines(id, 0, 1, "别的", []EditPart{{Text: "x"}}); err != errStale {
		t.Errorf("a stale edit gives %v", err)
	}
	if _, err := EditLines(id, 0, 4, joinText(was), []EditPart{{Text: " "}}); err != errLastLine {
		t.Errorf("an empty transcript gives %v", err)
	}
	if err := UpdateRec(id, F{"status": "processing"}); err != nil {
		t.Fatal(err)
	}
	if _, err := EditLines(id, 0, 1, was[0].Text, []EditPart{{Text: "x"}}); err != errBusy {
		t.Errorf("an edit while processing gives %v", err)
	}
	_ = UpdateRec(id, F{"status": "done"})
	if r, err := EditLines(id, 0, 1, was[0].Text, []EditPart{{Text: was[0].Text}}); err != nil || r.ID != 0 {
		t.Errorf("no change gives %+v, %v", r, err)
	}
	if _, err := EditLines(id, 0, 1, was[0].Text, []EditPart{{Text: "今天先定。"}, {Name: "明远", Text: " "}}); err != nil {
		t.Fatal(err)
	}
	if s := GetRec(id).Speakers; len(s) != 1 {
		t.Errorf("someone who says nothing is among %v", s)
	}
	if _, err := UndoLast(id); err != nil {
		t.Fatal(err)
	}
	fix, err := Correct(id, "没问题", "没有问题", false)
	if err != nil {
		t.Fatal(err)
	}
	first, err := EditLines(id, 1, 1, was[1].Text, []EditPart{{Text: "你觉得什么时候能交"}, {Speaker: 1, Text: "我周五可以交。"}})
	if err != nil {
		t.Fatal(err)
	}
	if first.From != 1 || first.Count != 2 || !first.Speakers {
		t.Errorf("the edit is %+v", first)
	}
	if _, err := EditLines(id, 0, 1, was[0].Text, []EditPart{{Text: "今天定选题。"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Undo(id, first.ID); err != errLaterEdit {
		t.Errorf("undoing the first of two gives %v", err)
	}
	if _, err := Undo(id, fix.ID); err != nil {
		t.Fatal(err)
	}
	// Lines moved by another edit are still found by their words.
	if r, err := EditLines(id, 2, 1, "那就周五。", []EditPart{{Text: "那就周五吧。"}}); err != nil || r.From != 3 {
		t.Errorf("edited at %d, %v", r.From, err)
	}
	if _, err := UndoLast(id); err != nil {
		t.Fatal(err)
	}
	if want := []string{"今天定选题。", "你觉得什么时候能交", "我周五可以交。", "那就周五。", "好的没问题。"}; !reflect.DeepEqual(texts(id), want) {
		t.Errorf("the lines are %q", texts(id))
	}
	for range 2 {
		if _, err := UndoLast(id); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(GetLines(id), was) {
		t.Errorf("undone, the lines are %+v", GetLines(id))
	}
	if _, err := UndoLast(id); err == nil {
		t.Error("there is nothing left to undo")
	}
}

// Undoing the word list's fix in a new transcript leaves the notes written
// after it alone.
func TestUndoBeforeNotes(t *testing.T) {
	id := meeting(t)
	notes := GetRec(id).Notes
	_ = UpdateRec(id, F{"notes": nil, "notes_at": "", "summary": ""})
	fix, err := correct(id, "选题", "标题", "auto")
	if err != nil {
		t.Fatal(err)
	}
	_ = UpdateRec(id, F{"notes": notes, "notes_at": "2999-01-01T00:00:00", "summary": notes.Summary})
	if _, err := Undo(id, fix.ID); err != nil {
		t.Fatal(err)
	}
	if rec := GetRec(id); rec.Notes == nil || rec.Summary != notes.Summary {
		t.Errorf("the notes are gone: %+v", rec.Notes)
	}
	if GetLines(id)[0].Text != "今天先定选题。" {
		t.Errorf("the fix stays: %q", texts(id))
	}
}

// Whatever is cut, added and taken out, no word is lost, the lines run in
// order inside the old ones' time, and undoing gives them back.
func TestEditAnything(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	letters := []rune("你我他的是在今天明，。？会议选题交稿 ab1")
	some := func(n int) string {
		out := []rune{}
		for range n {
			out = append(out, letters[r.IntN(len(letters))])
		}
		return string(out)
	}
	bare := func(s string) string { return strings.Join(strings.Fields(s), "") }
	id := meeting(t)
	for round := range 300 {
		lines, at := []Line{}, 0.0
		for range 1 + r.IntN(6) {
			text := bare(some(1 + r.IntN(20)))
			if text == "" {
				text = "好"
			}
			lines = append(lines, Line{Start: at, End: at + 1 + float64(r.IntN(8)), Speaker: r.IntN(3) - 1, Text: text})
			at = lines[len(lines)-1].End + float64(r.IntN(2))
		}
		if err := ReplaceLines(id, lines); err != nil {
			t.Fatal(err)
		}
		was := GetLines(id)
		from := r.IntN(len(was))
		count := 1 + r.IntN(len(was)-from)
		words := []rune(joinText(was[from : from+count]))
		for range r.IntN(4) { // change some words
			a := r.IntN(len(words) + 1)
			b := min(len(words), a+r.IntN(6))
			words = slices.Concat(words[:a], []rune(some(r.IntN(8))), words[b:])
		}
		parts, all := []EditPart{}, ""
		for len(words) > 0 || len(parts) == 0 {
			n := 1 + r.IntN(len(words)+1)
			n = min(n, len(words))
			parts = append(parts, EditPart{Speaker: r.IntN(3) - 1, Text: string(words[:n])})
			all += string(words[:n])
			words = words[n:]
		}
		res, err := EditLines(id, from, count, joinText(was[from:from+count]), parts)
		if err == errLastLine && bare(all) == "" {
			continue
		}
		if err != nil {
			t.Fatal(round, err)
		}
		now := GetLines(id)
		if len(now) != len(was)-count+res.Count {
			t.Fatalf("round %d: %d lines, %+v", round, len(now), res)
		}
		fresh := now[from : from+res.Count]
		if got := bare(joinText(fresh)); got != bare(all) {
			t.Fatalf("round %d: the words are %q, not %q", round, got, bare(all))
		}
		last := was[from].Start
		for _, l := range fresh {
			if l.Start < last-0.002 || l.End < l.Start || l.End > was[from+count-1].End+0.002 {
				t.Fatalf("round %d: %+v after %v\nof %+v\nto %+v", round, l, last, was[from:from+count], fresh)
			}
			last = l.Start
		}
		checkLines(t, id)
		if res.ID == 0 {
			continue
		}
		if _, err := Undo(id, res.ID); err != nil {
			t.Fatal(round, err)
		}
		if !reflect.DeepEqual(GetLines(id), was) {
			t.Fatalf("round %d: undone, the lines are %+v", round, GetLines(id))
		}
	}
}

// Cuts and characters carry over between two texts.
func TestAlign(t *testing.T) {
	a, b := []rune("你觉得什么时候能交我周五可以交"), []rune("你觉得啥时候能交？我周五就可以交")
	ab, ba := alignText(a, b)
	if string(a[:9]) != "你觉得什么时候能交" {
		t.Fatal("the test is wrong")
	}
	if got := carry(9, ab, len(b)); string(b[:got]) != "你觉得啥时候能交？" && string(b[:got]) != "你觉得啥时候能交" {
		t.Errorf("the cut comes after %q", string(b[:got]))
	}
	for i, j := range ab {
		if j >= 0 && (a[i] != b[j] || ba[j] != i) {
			t.Errorf("%d and %d don't pair", i, j)
		}
	}
	raw, _ := json.Marshal(sayWho([]segment{{0, 10, 0, 10}, {10, 12, 1, 2}}, 3, 11, 2))
	if string(raw) != `[{"start":0,"end":3,"speaker":0,"duration":3},{"start":3,"end":11,"speaker":2,"duration":8},{"start":11,"end":12,"speaker":1,"duration":1}]` {
		t.Errorf("the voices are %s", raw)
	}
}

// One odd clause among a voice's isn't a change; a lasting one is.
func TestLikeliest(t *testing.T) {
	a, b, odd := []float64{0.6, 0.1}, []float64{0.1, 0.6}, []float64{0.3, 0.45}
	if got := likeliest([][]float64{a, odd, a, b, b}); !reflect.DeepEqual(got, []int{0, 0, 0, 1, 1}) {
		t.Errorf("the voices are %v", got)
	}
	if got := likeliest(nil); len(got) != 0 {
		t.Errorf("no clauses have voices %v", got)
	}
	if got := clausesOf("你觉得什么时候能交？我周五，可以交 3.5 版。好"); !reflect.DeepEqual(got, []string{"你觉得什么时候能交？", "我周五，可以交 3.5 版。好"}) {
		t.Errorf("the clauses are %q", got)
	}
}

func TestNotesNeedEvidenceOfAttendance(t *testing.T) {
	id := meeting(t)
	lines := GetLines(id)
	rec := &Recording{Speakers: map[string]string{"0": "嘉慧", "1": "浩然", "2": "用户"}}
	prompt := func() string { return notesPrompt(rec, lines, 0, len(lines), [2]int{}, "Me", nil) }
	if p := prompt(); strings.Contains(p, "is the person who keeps these notes") || !strings.Contains(p, "use third person") {
		t.Fatal("implied participation by an absent note keeper")
	}
	rec.Speakers["0"] = "用户"
	if !strings.Contains(prompt(), "is the person who keeps these notes") {
		t.Fatal("lost identified note keeper")
	}
}
func TestMarkdownMinutesMatchLibrary(t *testing.T) {
	id := meeting(t)
	for sec, want := range map[float64]string{38.7: "minutes: 1", 90: "minutes: 2", 29: "minutes: 0"} {
		if err := UpdateRec(id, F{"duration": sec}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(Markdown(id, false), want+"\n") {
			t.Fatalf("%v: want %s", sec, want)
		}
	}
}

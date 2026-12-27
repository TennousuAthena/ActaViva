package core

// Edits a person makes after the fact: names for voices, remembering a voice,
// fixing misheard words.

import (
	"actaviva/internal/i18n"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func replaceInNotes(n *Notes, old, new string) *Notes {
	if n == nil || old == "" || old == new {
		return n
	}
	raw, _ := json.Marshal(n)
	o, _ := json.Marshal(old)
	w, _ := json.Marshal(new)
	out := replaceName(string(raw), strings.Trim(string(o), `"`), strings.Trim(string(w), `"`))
	var m Notes
	if json.Unmarshal([]byte(out), &m) != nil {
		return n
	}
	return &m
}

// replaceName puts new for every old in s, but not inside a longer label:
// 说话人1 is not the start of 说话人12.
func replaceName(s, old, new string) string {
	if old == "" || old == new {
		return s
	}
	if last, _ := utf8.DecodeLastRuneInString(old); last < '0' || last > '9' {
		return strings.ReplaceAll(s, old, new)
	}
	var b strings.Builder
	for {
		i := strings.Index(s, old)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		s = s[i+len(old):]
		if r, _ := utf8.DecodeRuneInString(s); r >= '0' && r <= '9' {
			b.WriteString(old)
		} else {
			b.WriteString(new)
		}
	}
}

// notesFields are the columns that follow a recording's notes: the notes and
// the summary the library shows.
func notesFields(f F, n *Notes) F {
	f["notes"] = n
	f["summary"] = ""
	if n != nil {
		f["summary"] = n.Summary
	}
	return f
}

// Refresh brings the search index, to-dos and export of a recording up to date.
func Refresh(id string) {
	_ = IndexNotes(id)
	_ = SyncTodos(id)
	_, _ = WriteFolder(id)
	changed(id)
}

// RenameResult says whether naming a voice merged it into another.
type RenameResult struct {
	Merged   bool              `json:"merged"`
	Speakers map[string]string `json:"speakers"`
}

// RenameSpeaker names a voice. The name of another voice in the recording, given
// or shown (说话人3), merges the two; a named voice keeps its name when merged
// into one that has none.
func RenameSpeaker(id string, speaker int, name string) (RenameResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return RenameResult{}, i18n.Error("名字不能为空")
	}
	rec := GetRec(id)
	if rec == nil {
		return RenameResult{}, i18n.Error("录音不存在")
	}
	owner := LoadSettings().OwnerName
	speakers := map[string]string{}
	for k, v := range rec.Speakers {
		speakers[k] = v
	}
	old := SpeakerLabel(speaker, speakers, owner)
	other := -1
	for _, n := range voicesIn(id) {
		if n != speaker && isCalled(name, n, speakers, owner) {
			other = n
			break
		}
	}
	if other >= 0 && isNobody(name) && !isNobody(old) {
		// Kai merged into 说话人3 is 说话人3 named Kai.
		return RenameSpeaker(id, other, old)
	}
	merged := other >= 0
	if merged {
		if _, err := DB.X("UPDATE lines SET speaker=? WHERE rec_id=? AND speaker=?", other, id, speaker); err != nil {
			return RenameResult{}, err
		}
		delete(speakers, strconv.Itoa(speaker))
	} else {
		speakers[strconv.Itoa(speaker)] = name
	}
	notes := rec.Notes
	if runeLen(old) >= 2 {
		notes = rec.Notes
		// Notes may be from when the app showed another language.
		labels := []string{old}
		if unnamed.MatchString(old) {
			labels = voiceLabels(speaker)
		}
		for _, l := range labels {
			notes = replaceInNotes(notes, l, name)
			_, _ = DB.X("UPDATE todos SET owner=? WHERE rec_id=? AND owner=?", name, id, l)
		}
	}
	if err := UpdateRec(id, notesFields(F{"speakers": speakers}, notes)); err != nil {
		return RenameResult{}, err
	}
	Refresh(id)
	return RenameResult{Merged: merged, Speakers: speakers}, nil
}

// CorrectResult is a misheard word fixed across a recording.
type CorrectResult struct {
	ID    int64 `json:"id"`
	Lines int   `json:"lines"`
}

type correction struct {
	Lines [][2]any `json:"lines"`
	Notes *Notes   `json:"notes"`
	Title string   `json:"title"`
}

// Correct fixes a misheard word in every line of a recording and in its
// notes, and with learn keeps the pair in the word list; Undo reverts it.
func Correct(id, heard, word string, learn bool) (CorrectResult, error) {
	h, w, ok := learnForms(heard, word)
	learn = learn && ok
	source := "user"
	if learn {
		source = "learned"
	}
	res, err := correct(id, heard, word, source)
	if err == nil && learn {
		_ = AddVocab(w, []string{h}, "", "learned", 0)
		markUsed(w, res.Lines)
	}
	return res, err
}

// correct replaces heard with word; source says who asked: "user",
// "learned" (and kept in the word list), "vocab" (the word list, across the
// library) or "auto" (the word list, in a new transcript).
func correct(id, heard, word, source string) (CorrectResult, error) {
	heard, word = strings.TrimSpace(heard), strings.TrimSpace(word)
	if heard == "" || word == "" || heard == word {
		return CorrectResult{}, i18n.Error("两个词不能为空或相同")
	}
	rec := GetRec(id)
	if rec == nil {
		return CorrectResult{}, i18n.Error("录音不存在")
	}
	changes := [][2]any{}
	for _, l := range GetLines(id) {
		if strings.Contains(l.Text, heard) {
			changes = append(changes, [2]any{l.Idx, l.Text})
			if err := SetLineText(id, l.Idx, strings.ReplaceAll(l.Text, heard, word)); err != nil {
				return CorrectResult{}, err
			}
		}
	}
	if n := replaceInNotes(rec.Notes, heard, word); n != nil {
		for i := range n.Terms {
			if n.Terms[i].Name == word {
				kept := []string{}
				for _, h := range n.Terms[i].Heard {
					if h != heard {
						kept = append(kept, h)
					}
				}
				n.Terms[i].Heard = kept
			}
		}
		if err := UpdateRec(id, F{"notes": n, "summary": n.Summary, "title": strings.ReplaceAll(rec.Title, heard, word)}); err != nil {
			return CorrectResult{}, err
		}
	}
	raw, _ := json.Marshal(correction{Lines: changes, Notes: rec.Notes, Title: rec.Title})
	res, err := DB.X("INSERT INTO corrections(rec_id, heard, word, changes, created_at, source) VALUES(?,?,?,?,?,?)",
		id, heard, word, string(raw), NowISO(), source)
	if err != nil {
		return CorrectResult{}, err
	}
	Refresh(id)
	return CorrectResult{ID: res.LastInsertID, Lines: len(changes)}, nil
}

// Undo reverts a correction.
func Undo(id string, correctionID int64) (int, error) {
	row, err := DB.Q1("SELECT * FROM corrections WHERE id=? AND rec_id=? AND undone=0", correctionID, id)
	if err != nil {
		return 0, err
	}
	if row == nil {
		return 0, i18n.Error("没有可撤销的修改")
	}
	if row.S("source") == "edit" {
		rec := GetRec(id)
		if rec == nil {
			return 0, errNoRec
		}
		return undoEdit(rec, correctionID, row.S("changes"), row.S("created_at"))
	}
	var c correction
	if err := json.Unmarshal([]byte(row.S("changes")), &c); err != nil {
		return 0, err
	}
	for _, ch := range c.Lines {
		idx, _ := ch[0].(float64)
		text, _ := ch[1].(string)
		if err := SetLineText(id, int(idx), text); err != nil {
			return 0, err
		}
	}
	// Notes written after the fix stay, and so does the title they gave: a fix
	// the word list makes in a new transcript comes before there are any.
	if rec := GetRec(id); c.Notes != nil && rec != nil && rec.NotesAt <= row.S("created_at") {
		f := F{"notes": c.Notes, "summary": c.Notes.Summary}
		if c.Title != "" {
			f["title"] = c.Title
		}
		if err := UpdateRec(id, f); err != nil {
			return 0, err
		}
	}
	_, _ = DB.X("UPDATE corrections SET undone=1 WHERE id=?", correctionID)
	// A fix the user kept in the word list is unlearned with it; fixes the
	// word list made only count down.
	if row.S("source") == "learned" || row.S("source") == "" {
		_ = ForgetHeard(row.S("word"), row.S("heard"))
	}
	_, _ = DB.X("UPDATE vocab SET fixes=MAX(0, fixes-?) WHERE word=?", len(c.Lines), row.S("word"))
	Refresh(id)
	return len(c.Lines), nil
}

// RenamePerson renames someone across the whole library.
func RenamePerson(old, new string) (int, error) {
	new = strings.TrimSpace(new)
	if new == "" {
		return 0, fmt.Errorf("名字不能为空")
	}
	owner := LoadSettings().OwnerName
	count := 0
	for _, rec := range AllRecs("") {
		hit := false
		for k, v := range rec.Speakers {
			if v == "用户" {
				v = owner
			}
			if v == old {
				rec.Speakers[k] = new
				hit = true
			}
		}
		if !hit {
			continue
		}
		// Two voices of a recording that are now this one person become one voice.
		first := -1
		for _, k := range sortedSpeakerKeys(rec.Speakers) {
			name := rec.Speakers[k]
			if name == "用户" {
				name = owner
			}
			n, err := strconv.Atoi(k)
			if err != nil || name != new {
				continue
			}
			if first < 0 {
				first = n
				continue
			}
			if _, err := DB.X("UPDATE lines SET speaker=? WHERE rec_id=? AND speaker=?", first, rec.ID, n); err != nil {
				return count, err
			}
			delete(rec.Speakers, k)
		}
		notes := rec.Notes
		if runeLen(old) >= 2 {
			notes = replaceInNotes(rec.Notes, old, new)
		}
		if err := UpdateRec(rec.ID, notesFields(F{"speakers": rec.Speakers}, notes)); err != nil {
			return count, err
		}
		Refresh(rec.ID)
		count++
	}
	_, _ = DB.X("UPDATE todos SET owner=? WHERE owner=?", new, old)
	_, err := UpdateSettings(func(s *Settings) {
		for k, v := range s.VoiceNames {
			if v == old {
				s.VoiceNames[k] = new
			}
		}
		if old == s.OwnerName {
			s.OwnerName = new
		}
	})
	mergePersonRow(old, new)
	return count, err
}

// voicesIn are the voices that speak in a recording, lowest number first.
func voicesIn(id string) []int {
	rows, _ := DB.Q("SELECT DISTINCT speaker FROM lines WHERE rec_id=? AND speaker>=0 ORDER BY speaker", id)
	out := make([]int, 0, len(rows))
	for _, r := range rows {
		out = append(out, int(r.I("speaker")))
	}
	return out
}

// sortedSpeakerKeys are a recording's speaker numbers, lowest first.
func sortedSpeakerKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, _ := strconv.Atoi(keys[i])
		b, _ := strconv.Atoi(keys[j])
		return a < b
	})
	return keys
}

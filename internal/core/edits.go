package core

// Edits a person makes after the fact: names for voices, remembering a voice,
// fixing misheard words.

import (
	"actaviva/internal/i18n"
	"actaviva/internal/sqlite"
	"encoding/json"
	"fmt"
	"reflect"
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
	// Replace data only. A correction such as “text” must never rename JSON keys.
	var data any
	if json.Unmarshal(raw, &data) != nil {
		return n
	}
	var replace func(any) any
	replace = func(v any) any {
		switch x := v.(type) {
		case string:
			return replaceName(x, old, new)
		case map[string]any:
			for k, w := range x {
				if k != "model" && k != "at" {
					x[k] = replace(w)
				}
			}
		case []any:
			for i, w := range x {
				x[i] = replace(w)
			}
		}
		return v
	}
	out, _ := json.Marshal(replace(data))
	var m Notes
	if json.Unmarshal(out, &m) != nil {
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
	Lines   [][2]any `json:"lines"`
	Notes   *Notes   `json:"notes"`
	Title   string   `json:"title"`
	After   *Notes   `json:"after,omitempty"`
	Locked  bool     `json:"locked,omitempty"`
	Learned bool     `json:"learned,omitempty"`
}

// Correct fixes a misheard word in every line of a recording and in its
// notes, and with learn keeps the pair in the word list; Undo reverts it.
func Correct(id, heard, word string, learn bool) (CorrectResult, error) {
	_, _, ok := learnForms(heard, word)
	learn = learn && ok
	source := "user"
	if learn {
		source = "learned"
	}
	return correct(id, heard, word, source)
}

// correct replaces heard with word; source says who asked: "user",
// "learned" (and kept in the word list), "vocab" (the word list, across the
// library) or "auto" (the word list, in a new transcript).
func correct(id, heard, word, source string) (CorrectResult, error) {
	heard, word = strings.TrimSpace(heard), strings.TrimSpace(word)
	if heard == "" || word == "" || heard == word {
		return CorrectResult{}, i18n.Error("两个词不能为空或相同")
	}
	var result CorrectResult
	err := DB.Tx(func(tx *sqlite.Tx) error {
		rec, err := recordingTx(tx, id)
		if err != nil {
			return err
		}
		rows, err := TxQ(tx, "SELECT idx,text FROM lines WHERE rec_id=? AND instr(text,?)>0 ORDER BY idx", id, heard)
		if err != nil {
			return err
		}
		c := correction{Lines: [][2]any{}, Notes: rec.Notes, Title: rec.Title, Locked: rec.TitleLocked}
		for _, r := range rows {
			idx, text := int(r.I("idx")), r.S("text")
			c.Lines = append(c.Lines, [2]any{idx, text})
			if err = setLineText(tx, id, idx, strings.ReplaceAll(text, heard, word)); err != nil {
				return err
			}
		}
		if rec.Notes != nil {
			c.After = correctedNotes(rec.Notes, heard, word)
			f := notesFields(F{}, c.After)
			if strings.Contains(rec.Title, heard) {
				f["title"] = strings.ReplaceAll(rec.Title, heard, word)
			}
			if err = writeCorrectionNotes(tx, id, f, c.After); err != nil {
				return err
			}
		}
		if source == "learned" {
			h, w, _ := learnForms(heard, word)
			c.Learned, err = learnCorrection(tx, w, h, len(rows))
			if err != nil {
				return err
			}
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return err
		}
		res, err := tx.Execute("INSERT INTO corrections(rec_id, heard, word, changes, created_at, source) VALUES(?,?,?,?,?,?)", id, heard, word, string(raw), NowISO(), source)
		if err == nil {
			result = CorrectResult{ID: res.LastInsertID, Lines: len(rows)}
		}
		return err
	})
	if err != nil {
		return CorrectResult{}, err
	}
	_, _ = WriteFolder(id)
	changed(id)
	return result, nil
}

func correctedNotes(n *Notes, heard, word string) *Notes {
	n = replaceInNotes(n, heard, word)
	for i := range n.Terms {
		if n.Terms[i].Name == word {
			kept := []string{}
			for _, h := range n.Terms[i].Heard {
				if h != heard && h != word {
					kept = append(kept, h)
				}
			}
			n.Terms[i].Heard = kept
		}
	}
	return n
}
func writeCorrectionNotes(tx *sqlite.Tx, id string, f F, n *Notes) error {
	if err := updateRec(tx, id, f); err != nil {
		return err
	}
	if err := indexNotes(tx, id, n); err != nil {
		return err
	}
	return syncTodos(tx, id, n)
}
func learnCorrection(tx *sqlite.Tx, word, heard string, count int) (bool, error) {
	rows, err := TxQ(tx, "SELECT * FROM vocab")
	if err != nil {
		return false, err
	}
	v := VocabEntry{Word: word}
	for _, r := range rows {
		if vocabKey(r.S("word")) == vocabKey(word) {
			v = entryOf(r)
			break
		}
	}
	forms := withHeard(v.Heard, []string{heard}, v.Word)
	raw, _ := json.Marshal(forms)
	_, err = tx.Execute(`INSERT INTO vocab(word,heard,source,fixes,used_at,updated_at) VALUES(?,?,'learned',?,?,?) ON CONFLICT(word) DO UPDATE SET heard=excluded.heard,fixes=vocab.fixes+excluded.fixes,used_at=excluded.used_at,updated_at=excluded.updated_at`, v.Word, string(raw), count, NowISO(), NowISO())
	return len(forms) > len(v.Heard), err
}

// Undo compares each value with the result of this specific correction.
// Later edits in the same second are protected too.
func Undo(id string, correctionID int64) (int, error) {
	const query = "SELECT * FROM corrections WHERE id=? AND rec_id=? AND undone=0"
	row, err := DB.Q1(query, correctionID, id)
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
	restored := 0
	err = DB.Tx(func(tx *sqlite.Tx) error {
		rows, err := TxQ(tx, query, correctionID, id)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errStale
		}
		r := rows[0]
		rec, err := recordingTx(tx, id)
		if err != nil {
			return err
		}
		var c correction
		if err = json.Unmarshal([]byte(r.S("changes")), &c); err != nil {
			return err
		}
		heard, word := r.S("heard"), r.S("word")
		for _, ch := range c.Lines {
			idx := int(ch[0].(float64))
			old, _ := ch[1].(string)
			cur, e := TxQ(tx, "SELECT text FROM lines WHERE rec_id=? AND idx=?", id, idx)
			if e != nil {
				return e
			}
			if len(cur) == 0 || cur[0].S("text") != strings.ReplaceAll(old, heard, word) {
				continue
			}
			if e = setLineText(tx, id, idx, old); e != nil {
				return e
			}
			restored++
		}
		if c.Notes != nil {
			if c.After == nil {
				c.After = correctedNotes(c.Notes, heard, word)
			}
			f := F{}
			if title := strings.ReplaceAll(c.Title, heard, word); title != c.Title && title == rec.Title && rec.TitleLocked == c.Locked {
				f["title"] = c.Title
			}
			if rec.NotesAt <= r.S("created_at") && reflect.DeepEqual(c.After, rec.Notes) && !reflect.DeepEqual(c.After, c.Notes) {
				if err = writeCorrectionNotes(tx, id, notesFields(f, c.Notes), c.Notes); err != nil {
					return err
				}
			} else if err = updateRec(tx, id, f); err != nil {
				return err
			}
		}
		if _, err = tx.Execute("UPDATE corrections SET undone=1 WHERE id=?", correctionID); err != nil {
			return err
		}
		if c.Learned || r.S("source") == "" {
			if h, w, ok := learnForms(heard, word); ok {
				heard, word = h, w
			}
			entries, e := TxQ(tx, "SELECT * FROM vocab")
			if e != nil {
				return e
			}
			for _, item := range entries {
				if vocabKey(item.S("word")) != vocabKey(word) {
					continue
				}
				v := entryOf(item)
				word = v.Word
				kept := []string{}
				for _, h := range v.Heard {
					if vocabKey(h) != vocabKey(heard) {
						kept = append(kept, h)
					}
				}
				raw, _ := json.Marshal(kept)
				if _, e = tx.Execute("UPDATE vocab SET heard=?,updated_at=? WHERE word=?", string(raw), NowISO(), word); e != nil {
					return e
				}
				break
			}
		}
		if r.S("source") != "user" {
			_, err = tx.Execute("UPDATE vocab SET fixes=MAX(0,fixes-?) WHERE word=?", restored, word)
		}
		return err
	})
	if err != nil {
		return 0, err
	}
	_, _ = WriteFolder(id)
	changed(id)
	return restored, nil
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

// EditNote changes text in place, retaining source line numbers and times.
// Check the visible value inside the same transaction as the search index.
func EditNote(id, field string, index int, before, after string) error {
	after = strings.TrimSpace(after)
	if after == "" {
		return i18n.Error("内容不能为空")
	}
	err := DB.Tx(func(tx *sqlite.Tx) error {
		rec, err := recordingTx(tx, id)
		if err != nil {
			return err
		}
		if rec.Status == "queued" || rec.Status == "processing" {
			return i18n.Error("正在处理，完成后可修改原文")
		}
		if rec.Notes == nil {
			return errStale
		}
		n := rec.Notes
		var dst *string
		switch field {
		case "summary":
			dst = &n.Summary
		case "topic":
			if index >= 0 && index < len(n.Topics) {
				dst = &n.Topics[index].Title
			}
		case "description":
			if index >= 0 && index < len(n.Topics) {
				dst = &n.Topics[index].Summary
			}
		case "point":
			for i := range n.Topics {
				if index >= 0 && index < len(n.Topics[i].Points) {
					dst = &n.Topics[i].Points[index].Text
					break
				}
				index -= len(n.Topics[i].Points)
			}
		case "conclusions", "questions":
			items := n.Conclusions
			if field == "questions" {
				items = n.Questions
			}
			if index >= 0 && index < len(items) {
				dst = &items[index].Text
			}
		}
		if dst == nil || *dst != before {
			return errStale
		}
		*dst = after
		return writeCorrectionNotes(tx, id, notesFields(F{}, n), n)
	})
	if err == nil {
		changed(id)
		_, _ = WriteFolder(id)
	}
	return err
}

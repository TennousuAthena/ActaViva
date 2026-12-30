package core

// The word list (词表), after Cicada's: the right spelling of names and
// jargon, and the forms speech recognition hears them as. Notes are written
// with the right spellings, search finds every form, and the misheard forms
// are fixed in new transcripts and, when asked, in the whole library.

import (
	"actaviva/internal/i18n"
	"encoding/json"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// VocabLimit is how many words the notes are told about, the most recently used first.
const VocabLimit = 300

// VocabEntry is a word of the word list with the forms it was misheard as.
type VocabEntry struct {
	Word  string   `json:"word"`
	Heard []string `json:"heard"`
	Note  string   `json:"note"`
	// Source: "user" when typed or pasted, "learned" when kept from 改错字.
	Source    string `json:"source"`
	Fixes     int    `json:"fixes"`
	UsedAt    string `json:"used_at"`
	UpdatedAt string `json:"updated_at"`
}

// vocabKey is how words compare: width, case and spaces don't count.
func vocabKey(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(norm.NFKC.String(s))), " ")
}

func entryOf(r Row) VocabEntry {
	v := VocabEntry{Word: r.S("word"), Note: r.S("note"), Source: r.S("source"), Fixes: int(r.I("fixes")),
		UsedAt: r.S("used_at"), UpdatedAt: r.S("updated_at"), Heard: []string{}}
	_ = json.Unmarshal([]byte(r.S("heard")), &v.Heard)
	return v
}

// Vocab is the word list, the most recently used or changed first.
func Vocab() []VocabEntry {
	rows, err := DB.Q("SELECT * FROM vocab ORDER BY max(used_at, updated_at) DESC, word")
	if err != nil {
		return nil
	}
	out := make([]VocabEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, entryOf(r))
	}
	return out
}

// findVocab is the word of the list that is the same as word, nil for none.
func findVocab(word string) *VocabEntry {
	k := vocabKey(word)
	for _, v := range Vocab() {
		if vocabKey(v.Word) == k {
			return &v
		}
	}
	return nil
}

func cleanWord(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

// withHeard adds forms to heard, once each, never the word itself.
func withHeard(heard, add []string, word string) []string {
	out := append([]string{}, heard...)
	for _, h := range add {
		h = cleanWord(h)
		if h == "" || vocabKey(h) == vocabKey(word) {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || vocabKey(o) == vocabKey(h)
		}
		if !dup {
			out = append(out, h)
		}
	}
	return out
}

func saveVocab(v VocabEntry, old string) error {
	raw, _ := json.Marshal(nonNil(v.Heard))
	if old == "" {
		_, err := DB.X("INSERT INTO vocab(word, heard, note, source, fixes, used_at, updated_at) VALUES(?,?,?,?,?,?,?)",
			v.Word, string(raw), v.Note, v.Source, v.Fixes, v.UsedAt, NowISO())
		return err
	}
	_, err := DB.X("UPDATE vocab SET word=?, heard=?, note=?, source=?, fixes=?, used_at=?, updated_at=? WHERE word=?",
		v.Word, string(raw), v.Note, v.Source, v.Fixes, v.UsedAt, NowISO(), old)
	return err
}

// AddVocab adds a word, or more misheard forms to one.
func AddVocab(word string, heard []string, note, source string, fixes int) error {
	word = cleanWord(word)
	if word == "" {
		return nil
	}
	if utf8.RuneCountInString(word) > 40 {
		return i18n.Error("「%s」过长，最多 40 个字", word)
	}
	if v := findVocab(word); v != nil {
		v.Heard = withHeard(v.Heard, heard, v.Word)
		if note = strings.TrimSpace(note); note != "" {
			v.Note = note
		}
		v.Fixes += fixes
		return saveVocab(*v, v.Word)
	}
	if source == "" {
		source = "user"
	}
	return saveVocab(VocabEntry{Word: word, Heard: withHeard(nil, heard, word), Note: strings.TrimSpace(note), Source: source, Fixes: fixes}, "")
}

// RenameVocab changes a word's spelling. Renaming it to another word of the
// list merges the two.
func RenameVocab(old, new string) error {
	new = cleanWord(new)
	if new == "" {
		return i18n.Error("写法不能为空")
	}
	if utf8.RuneCountInString(new) > 40 {
		return i18n.Error("最多 40 个字")
	}
	v := findVocab(old)
	if v == nil {
		return i18n.Error("词表中没有「%s」", old)
	}
	if other := findVocab(new); other != nil && other.Word != v.Word {
		other.Heard = withHeard(other.Heard, v.Heard, other.Word)
		other.Fixes += v.Fixes
		if other.Note == "" {
			other.Note = v.Note
		}
		if err := saveVocab(*other, other.Word); err != nil {
			return err
		}
		_, err := DB.X("DELETE FROM vocab WHERE word=?", v.Word)
		return err
	}
	from := v.Word
	v.Word = new
	v.Heard = withHeard(nil, v.Heard, new)
	return saveVocab(*v, from)
}

// SetVocabNote says who or what a word is.
func SetVocabNote(word, note string) error {
	v := findVocab(word)
	if v == nil {
		return i18n.Error("词表中没有「%s」", word)
	}
	v.Note = strings.TrimSpace(note)
	return saveVocab(*v, v.Word)
}

// HeardOwners are the words that already have heard as a misheard form.
func HeardOwners(heard, except string) []string {
	out := []string{}
	for _, v := range Vocab() {
		if vocabKey(v.Word) == vocabKey(except) {
			continue
		}
		for _, h := range v.Heard {
			if vocabKey(h) == vocabKey(heard) {
				out = append(out, v.Word)
				break
			}
		}
	}
	return out
}

// AddHeard adds a misheard form to a word. When another word has it and
// force is false, nothing changes and that word comes back.
func AddHeard(word, heard string, force bool) (string, error) {
	heard = cleanWord(heard)
	if heard == "" {
		return "", nil
	}
	if utf8.RuneCountInString(heard) > 40 {
		return "", i18n.Error("最多 40 个字")
	}
	v := findVocab(word)
	if v == nil {
		return "", i18n.Error("词表中没有「%s」", word)
	}
	if owners := HeardOwners(heard, v.Word); len(owners) > 0 && !force {
		return owners[0], nil
	}
	v.Heard = withHeard(v.Heard, []string{heard}, v.Word)
	return "", saveVocab(*v, v.Word)
}

// ForgetHeard takes a misheard form off a word.
func ForgetHeard(word, heard string) error {
	v := findVocab(word)
	if v == nil {
		return nil
	}
	kept := []string{}
	for _, h := range v.Heard {
		if vocabKey(h) != vocabKey(heard) {
			kept = append(kept, h)
		}
	}
	v.Heard = kept
	return saveVocab(*v, v.Word)
}

// DeleteVocab removes a word and returns it, for RestoreVocab.
func DeleteVocab(word string) (VocabEntry, error) {
	v := findVocab(word)
	if v == nil {
		return VocabEntry{}, i18n.Error("词表中没有「%s」", word)
	}
	_, err := DB.X("DELETE FROM vocab WHERE word=?", v.Word)
	return *v, err
}

// RestoreVocab puts back a deleted word.
func RestoreVocab(v VocabEntry) error {
	if findVocab(v.Word) != nil {
		return AddVocab(v.Word, v.Heard, v.Note, v.Source, v.Fixes)
	}
	v.Heard = withHeard(nil, v.Heard, v.Word)
	return saveVocab(v, "")
}

// MARK: - Pasting and copying

// VocabImport says what pasting lines into the word list does (or did).
type VocabImport struct {
	Added   int   `json:"added"`
	Updated int   `json:"updated"`
	Skipped []int `json:"skipped"`
}

type vocabLine struct {
	n     int
	word  string
	heard []string
}

// parseVocab reads one word a line: "Morpho = 莫拉、莫法". Lines it can't take
// come back with no word.
func parseVocab(text string) []vocabLine {
	out := []vocabLine{}
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		word, rest, _ := strings.Cut(strings.ReplaceAll(line, "＝", "="), "=")
		word = cleanWord(word)
		heard := []string{}
		for _, h := range strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune("、,，;；/|", r) }) {
			if h = cleanWord(h); h != "" {
				heard = append(heard, h)
			}
		}
		if word == "" || utf8.RuneCountInString(word) > 40 || strings.ContainsFunc(word, unicode.IsControl) {
			word = ""
		}
		out = append(out, vocabLine{n: i + 1, word: word, heard: heard})
	}
	return out
}

// ImportVocab adds pasted lines to the word list, or with apply false only
// counts what it would do.
func ImportVocab(text string, apply bool) (VocabImport, error) {
	res := VocabImport{Skipped: []int{}}
	seen := map[string]bool{}
	for _, l := range parseVocab(text) {
		if l.word == "" {
			res.Skipped = append(res.Skipped, l.n)
			continue
		}
		k := vocabKey(l.word)
		if seen[k] || findVocab(l.word) != nil {
			res.Updated++
		} else {
			res.Added++
		}
		seen[k] = true
		if apply {
			if err := AddVocab(l.word, l.heard, "", "user", 0); err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

// VocabText is the word list as lines ImportVocab reads.
func VocabText() string {
	lines := []string{}
	for _, v := range Vocab() {
		if len(v.Heard) > 0 {
			lines = append(lines, v.Word+" = "+strings.Join(v.Heard, "、"))
		} else {
			lines = append(lines, v.Word)
		}
	}
	return strings.Join(lines, "\n")
}

// MARK: - Fixing transcripts

// learnForms is Cicada's rule for a fix worth remembering, and the forms to
// keep: without punctuation at the ends, short, different, neither part of
// the other, and no punctuation inside the misheard form.
func learnForms(heard, word string) (string, string, bool) {
	edge := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) }
	h, w := strings.TrimFunc(heard, edge), strings.TrimFunc(word, edge)
	if h == "" || w == "" || utf8.RuneCountInString(h) > 20 || utf8.RuneCountInString(w) > 40 || vocabKey(h) == vocabKey(w) {
		return h, w, false
	}
	if strings.Contains(w, h) || strings.Contains(h, w) || strings.ContainsFunc(h, unicode.IsPunct) {
		return h, w, false
	}
	ok := !strings.ContainsFunc(w, func(r rune) bool { return unicode.IsPunct(r) && r != '.' && r != '-' })
	return h, w, ok
}

func learnable(heard, word string) bool {
	_, _, ok := learnForms(heard, word)
	return ok
}

type fixPair struct{ heard, word string }

// fixPairs are the misheard forms safe to replace on their own: two
// characters or more, and heard for one word only. Longest first, so a
// longer form is fixed before a shorter one inside it.
func fixPairs(words []VocabEntry) []fixPair {
	owners := map[string]int{}
	for _, v := range words {
		for _, h := range v.Heard {
			owners[vocabKey(h)]++
		}
	}
	out := []fixPair{}
	for _, v := range words {
		for _, h := range v.Heard {
			if utf8.RuneCountInString(h) >= 2 && owners[vocabKey(h)] == 1 && !strings.Contains(v.Word, h) {
				out = append(out, fixPair{h, v.Word})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return utf8.RuneCountInString(out[i].heard) > utf8.RuneCountInString(out[j].heard)
	})
	return out
}

// VocabHits counts, for each word, the transcript lines that still have one
// of its misheard forms.
func VocabHits() map[string]int {
	out := map[string]int{}
	for _, p := range fixPairs(Vocab()) {
		row, _ := DB.Q1("SELECT count(*) AS c FROM lines WHERE instr(text, ?) > 0", p.heard)
		if row != nil && row.I("c") > 0 {
			out[p.word] += int(row.I("c"))
		}
	}
	return out
}

// ApplyResult is a word fixed across the library.
type ApplyResult struct {
	Lines       int     `json:"lines"`
	Recordings  int     `json:"recordings"`
	Corrections []int64 `json:"corrections"`
}

// markUsed notes that a word fixed a transcript, n lines more.
func markUsed(word string, n int) {
	_, _ = DB.X("UPDATE vocab SET fixes=fixes+?, used_at=? WHERE word=?", n, NowISO(), word)
}

// ApplyVocab fixes a word's misheard forms in every recording. Each fix can
// be undone, together with UndoCorrections.
func ApplyVocab(word string) (ApplyResult, error) {
	v := findVocab(word)
	res := ApplyResult{Corrections: []int64{}}
	if v == nil {
		return res, i18n.Error("词表中没有「%s」", word)
	}
	pairs := []fixPair{}
	for _, p := range fixPairs(Vocab()) {
		if p.word == v.Word {
			pairs = append(pairs, p)
		}
	}
	res, err := applyPairs(pairs, false)
	if res.Lines > 0 {
		markUsed(v.Word, res.Lines)
	}
	return res, err
}

// CorrectLibrary applies just the selected spelling, never any other aliases
// the destination word might have. Learn at most once so undo is reversible.
func CorrectLibrary(heard, word string, learn bool) (ApplyResult, error) {
	heard, word = strings.TrimSpace(heard), strings.TrimSpace(word)
	if heard == "" || word == "" || heard == word {
		return ApplyResult{}, i18n.Error("两个词不能为空或相同")
	}
	return applyPairs([]fixPair{{heard, word}}, learn)
}

func applyPairs(pairs []fixPair, learn bool) (ApplyResult, error) {
	res := ApplyResult{Corrections: []int64{}}
	recs := map[string]bool{}
	for _, p := range pairs {
		rows, err := DB.Q("SELECT DISTINCT rec_id FROM lines WHERE instr(text, ?) > 0", p.heard)
		if err != nil {
			return res, err
		}
		for _, r := range rows {
			var c CorrectResult
			if learn {
				c, err = Correct(r.S("rec_id"), p.heard, p.word, true)
				learn = false
			} else {
				c, err = correct(r.S("rec_id"), p.heard, p.word, "vocab")
			}
			if err != nil {
				return res, err
			}
			if c.Lines > 0 {
				res.Lines += c.Lines
				res.Corrections = append(res.Corrections, c.ID)
				recs[r.S("rec_id")] = true
			}
		}
	}
	res.Recordings = len(recs)
	return res, nil
}

// UndoCorrections reverts fixes made together, the newest first.
func UndoCorrections(ids []int64) (int, error) {
	total := 0
	for i := len(ids) - 1; i >= 0; i-- {
		row, _ := DB.Q1("SELECT rec_id FROM corrections WHERE id=?", ids[i])
		if row == nil {
			continue
		}
		n, err := Undo(row.S("rec_id"), ids[i])
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// AutoFix fixes the word list's misheard forms in a new transcript. It
// returns how many lines changed.
func AutoFix(id string) int {
	if !LoadSettings().Autofix() {
		return 0
	}
	total := 0
	for _, p := range fixPairs(Vocab()) {
		row, _ := DB.Q1("SELECT count(*) AS c FROM lines WHERE rec_id=? AND instr(text, ?) > 0", id, p.heard)
		if row == nil || row.I("c") == 0 {
			continue
		}
		if c, err := correct(id, p.heard, p.word, "auto"); err == nil && c.Lines > 0 {
			total += c.Lines
			markUsed(p.word, c.Lines)
		}
	}
	return total
}

// AutoFixes are a recording's fixes from the word list that can still be undone.
func AutoFixes(id string) (lines int, ids []int64) {
	ids = []int64{}
	rows, _ := DB.Q("SELECT id, changes FROM corrections WHERE rec_id=? AND undone=0 AND source='auto' ORDER BY id", id)
	for _, r := range rows {
		var c correction
		if json.Unmarshal([]byte(r.S("changes")), &c) == nil {
			lines += len(c.Lines)
		}
		ids = append(ids, r.I("id"))
	}
	return lines, ids
}

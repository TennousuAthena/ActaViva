//go:build mobile || harmony

package core

import (
	"actaviva/internal/i18n"
	"actaviva/internal/sqlite"
	"encoding/json"
	"reflect"
)

// ExistingMedia compares the original file, before any transcoding. A new
// sandbox location or a different filename does not make it a new recording.
func ExistingMedia(path string) (string, error) {
	hash, err := fileHash(path)
	if err != nil {
		return "", err
	}
	row, err := DB.Q1("SELECT id FROM recordings WHERE source_hash=? AND audio_track=0 ORDER BY rowid LIMIT 1", hash)
	return row.S("id"), err
}

// PasteUndo lives only in the session that made the edit. Restore just
// the entries changed by this paste and refuse to overwrite later edits.
type PasteUndo struct{ before, after map[string]VocabEntry }

func PasteWords(text string) (VocabImport, *PasteUndo, error) {
	result := VocabImport{Skipped: []int{}}
	change := &PasteUndo{map[string]VocabEntry{}, map[string]VocabEntry{}}
	err := DB.Tx(func(tx *sqlite.Tx) error {
		rows, err := TxQ(tx, "SELECT * FROM vocab")
		if err != nil {
			return err
		}
		entries := map[string]VocabEntry{}
		for _, r := range rows {
			v := entryOf(r)
			entries[vocabKey(v.Word)] = v
		}
		for _, line := range parseVocab(text) {
			if line.word == "" {
				result.Skipped = append(result.Skipped, line.n)
				continue
			}
			key := vocabKey(line.word)
			word, ok := entries[key]
			if _, touched := change.before[key]; !touched {
				change.before[key] = word
			}
			if !ok {
				word.Word = line.word
				word.Source = "user"
				result.Added++
			} else {
				result.Updated++
			}
			word.Heard = withHeard(word.Heard, line.heard, word.Word)
			word.UpdatedAt = NowISO()
			entries[key] = word
			change.after[key] = word
		}
		for _, word := range change.after {
			if err := putPastedWord(tx, word); err != nil {
				return err
			}
		}
		return nil
	})
	return result, change, err
}
func putPastedWord(tx *sqlite.Tx, word VocabEntry) error {
	raw, err := json.Marshal(word.Heard)
	if err != nil {
		return err
	}
	_, err = TxX(tx, "INSERT INTO vocab(word,heard,note,source,fixes,used_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(word) DO UPDATE SET heard=excluded.heard,updated_at=excluded.updated_at", word.Word, string(raw), word.Note, word.Source, word.Fixes, word.UsedAt, word.UpdatedAt)
	return err
}
func (p *PasteUndo) Restore() error {
	if p == nil {
		return i18n.Error("词表已变化，无法撤销")
	}
	return DB.Tx(func(tx *sqlite.Tx) error {
		for key, word := range p.after {
			rows, err := TxQ(tx, "SELECT * FROM vocab WHERE word=?", word.Word)
			if err != nil {
				return err
			}
			if len(rows) != 1 || !reflect.DeepEqual(entryOf(rows[0]), word) {
				return i18n.Error("词表已变化，无法撤销")
			}
			if old := p.before[key]; old.Word != "" {
				err = putPastedWord(tx, old)
			} else {
				_, err = TxX(tx, "DELETE FROM vocab WHERE word=?", word.Word)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

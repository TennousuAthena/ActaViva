package main

// The word list and the kinds of recording, for the settings page.

import (
	"actaviva/internal/core"
)

// Vocab is the word list, the most recently used first.
func (Library) Vocab() []core.VocabEntry { return core.Vocab() }

// AddVocab adds one line of the word list: "浩然 = 好然、豪然".
func (Library) AddVocab(line string) (core.VocabImport, error) { return core.ImportVocab(line, true) }

// RenameVocab changes a word's spelling; another word's spelling merges the two.
func (Library) RenameVocab(old, new string) error { return core.RenameVocab(old, new) }

// SetVocabNote says who or what a word is.
func (Library) SetVocabNote(word, note string) error { return core.SetVocabNote(word, note) }

// AddHeard adds a form a word is misheard as. When another word has it and
// force is false, nothing changes and that word comes back.
func (Library) AddHeard(word, heard string, force bool) (string, error) {
	return core.AddHeard(word, heard, force)
}

// ForgetHeard takes a misheard form off a word.
func (Library) ForgetHeard(word, heard string) error { return core.ForgetHeard(word, heard) }

// DeleteVocab removes a word and returns it, for RestoreVocab.
func (Library) DeleteVocab(word string) (core.VocabEntry, error) { return core.DeleteVocab(word) }

// RestoreVocab puts back a deleted word.
func (Library) RestoreVocab(v core.VocabEntry) error { return core.RestoreVocab(v) }

// ImportVocab adds pasted lines, or with apply false says what it would do.
func (Library) ImportVocab(text string, apply bool) (core.VocabImport, error) {
	return core.ImportVocab(text, apply)
}

// VocabText is the word list as lines to paste elsewhere.
func (Library) VocabText() string { return core.VocabText() }

// VocabHits are, for each word, the transcript lines that still mishear it.
func (Library) VocabHits() map[string]int { return core.VocabHits() }

// ApplyVocab fixes a word's misheard forms in every recording.
func (Library) ApplyVocab(word string) (core.ApplyResult, error) { return core.ApplyVocab(word) }

// UndoCorrections reverts fixes made together.
func (Library) UndoCorrections(ids []int64) (int, error) { return core.UndoCorrections(ids) }

// SetVocabAutofix turns fixing new transcripts with the word list on or off.
func (Library) SetVocabAutofix(on bool) error {
	_, err := core.UpdateSettings(func(s *core.Settings) { s.VocabAutofix = &on })
	return err
}

// Kinds are the kinds of recording, with how many recordings each has.
func (Library) Kinds() []core.KindInfo { return core.KindInfos() }

// AddKind adds a kind of recording, noted after one of the built-in ones.
func (Library) AddKind(name, base, hint string) (core.KindDef, error) {
	return core.AddKind(name, base, hint)
}

// UpdateKind renames a kind, or changes how it is noted.
func (Library) UpdateKind(id, name, base, hint string) error {
	return core.UpdateKind(id, name, base, hint)
}

// DeleteKind removes a kind; its recordings become moveTo ("auto" to tell again).
func (Library) DeleteKind(id, moveTo string) (int, error) { return core.DeleteKind(id, moveTo) }

// MoveKind moves a kind up (-1) or down (+1).
func (Library) MoveKind(id string, by int) error { return core.MoveKind(id, by) }

// SetKindLook gives a kind another icon or color.
func (Library) SetKindLook(id, icon, color string) error { return core.SetKindLook(id, icon, color) }

// Tags are the tags in use, the most used first.
func (Library) Tags() []core.TagInfo { return core.TagInfos() }

// SetTags gives a recording its tags.
func (Library) SetTags(id string, tags []string) ([]string, error) { return core.SetTags(id, tags) }

// RenameTag renames a tag on every recording.
func (Library) RenameTag(old, name string) (int, error) { return core.RenameTag(old, name) }

// DeleteTag takes a tag off every recording.
func (Library) DeleteTag(name string) (int, error) { return core.DeleteTag(name) }

// SetTagColor gives a tag another color.
func (Library) SetTagColor(name, color string) error { return core.SetTagColor(name, color) }

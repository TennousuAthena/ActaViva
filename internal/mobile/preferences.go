//go:build harmony || mobile

package mobile

import (
	"os"
	"slices"
	"strings"
	"sync"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// Recognition can take minutes. Another request may have given the recording
// a transcript, or deleted it, meanwhile.
var firstLines sync.Mutex

func saveFirstLines(id string, lines []core.Line) error {
	firstLines.Lock()
	defer firstLines.Unlock()
	if core.GetRec(id) == nil {
		return i18n.Error("录音不存在")
	}
	if len(core.GetLines(id)) != 0 {
		return i18n.Error("原文已变化，请重试")
	}
	return saveLines(id, lines)
}

func saveLines(id string, lines []core.Line) error {
	if err := core.ReplaceLines(id, lines); err != nil {
		return err
	}
	core.AutoFix(id)
	return nil
}
func preferences(method string, r request) (any, error) {
	value := strings.TrimSpace(r.Value)
	var err error
	affected := 0
	var corrections []int64
	var removed core.VocabEntry
	switch method {
	case "words":
	case "owner":
		old := core.LoadSettings().OwnerName
		if value == "" {
			return nil, os.ErrInvalid
		}
		if value != old {
			if _, err = core.RenamePerson(old, value); err != nil {
				return nil, err
			}
		}
		_, err = core.UpdateSettings(func(s *core.Settings) { s.OwnerAliases = r.Values })
		return config(), err
	case "autofix":
		_, err = core.UpdateSettings(func(s *core.Settings) { s.VocabAutofix = &r.Enabled })
	case "kindLook":
		err = core.SetKindLook(r.ID, r.Was, value)
	case "tagColor":
		err = core.SetTagColor(r.ID, value)
	case "forgetHeard":
		err = core.ForgetHeard(value, r.Was)
	case "addWord":
		err = core.AddVocab(value, r.Values, r.Was, "user", 0)
	case "updateWord":
		if err = core.RenameVocab(r.Was, value); err == nil {
			err = core.SetVocabNote(value, r.Note)
		}
		for _, old := range r.Word.Heard {
			if err == nil && !slices.Contains(r.Values, old) {
				err = core.ForgetHeard(value, old)
			}
		}
		if err == nil {
			err = core.AddVocab(value, r.Values, r.Note, "user", 0)
		}
	case "dropWord":
		removed, err = core.DeleteVocab(value)
	case "restoreWord":
		err = core.RestoreVocab(r.Word)
	case "undoWords":
		affected, err = core.UndoCorrections(r.Corrections)
	case "moveKind":
		err = core.MoveKind(r.ID, r.Index)
	case "addTag":
		rec := core.GetRec(r.ID)
		if rec == nil {
			return nil, i18n.Error("录音不存在")
		}
		if len(rec.Tags) >= core.MaxTags || value == "" {
			return nil, os.ErrInvalid
		}
		_, err = core.SetTags(r.ID, append(rec.Tags, value))
	case "applyWord":
		var result core.ApplyResult
		result, err = core.ApplyVocab(value)
		affected = result.Lines
		corrections = result.Corrections
	case "addKind":
		var kind core.KindDef
		kind, err = core.AddKind(value, r.ID, r.Was)
		if err == nil && r.Color != "" {
			err = core.SetKindLook(kind.ID, r.Icon, r.Color)
		}
	case "updateKind":
		err = core.UpdateKind(r.ID, value, r.Folder, r.Was)
		if err == nil && r.Color != "" {
			err = core.SetKindLook(r.ID, r.Icon, r.Color)
		}
	case "dropKind":
		affected, err = core.DeleteKind(r.ID, value)
	case "renameTag":
		affected, err = core.RenameTag(r.Was, value)
	case "dropTag":
		affected, err = core.DeleteTag(value)
	default:
		return nil, os.ErrInvalid
	}
	if method == "addWord" || method == "updateWord" {
		// Forget only assignments shown in the confirmation. A new owner
		// added in the meantime must not lose their entry.
		if err == nil && value != "" {
			for h, owners := range r.MoveHeard {
				if !slices.Contains(r.Values, h) {
					continue
				}
				for _, owner := range core.HeardOwners(h, value) {
					if slices.Contains(owners, owner) {
						if err = core.ForgetHeard(owner, h); err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return core.F{
		"words":    append([]core.VocabEntry{}, core.Vocab()...),
		"kinds":    core.KindInfos(),
		"tags":     append([]core.TagInfo{}, core.TagInfos()...),
		"autofix":  core.LoadSettings().Autofix(),
		"affected": affected, "removed": removed, "corrections": corrections, "hits": core.VocabHits(),
	}, nil
}

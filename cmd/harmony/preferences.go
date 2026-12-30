//go:build harmony

package main

import (
	"os"
	"slices"
	"strings"

	"actaviva/internal/core"
)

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
	var removed core.VocabEntry
	var corrections []int64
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
	case "dropWord":
		removed, err = core.DeleteVocab(value)
	case "restoreWord":
		err = core.RestoreVocab(r.Word)
	case "undoWords":
		affected, err = core.UndoCorrections(r.Corrections)
	case "moveKind":
		err = core.MoveKind(r.ID, r.Index)
	case "applyWord":
		var result core.ApplyResult
		result, err = core.ApplyVocab(value)
		affected = result.Lines
		corrections = result.Corrections
	case "addKind":
		_, err = core.AddKind(value, r.ID, r.Was)
	case "updateKind":
		err = core.UpdateKind(r.ID, value, r.Folder, r.Was)
	case "dropKind":
		affected, err = core.DeleteKind(r.ID, value)
	case "renameTag":
		affected, err = core.RenameTag(r.Was, value)
	case "dropTag":
		affected, err = core.DeleteTag(value)
	default:
		return nil, os.ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	return core.F{
		"words":    append([]core.VocabEntry{}, core.Vocab()...),
		"kinds":    core.KindInfos(),
		"tags":     append([]core.TagInfo{}, core.TagInfos()...),
		"autofix":  core.LoadSettings().Autofix(),
		"affected": affected, "removed": removed, "corrections": corrections,
	}, nil
}

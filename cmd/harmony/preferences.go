//go:build harmony

package main

import (
	"os"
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
	case "addWord":
		err = core.AddVocab(value, r.Values, r.Was, "user", 0)
	case "dropWord":
		_, err = core.DeleteVocab(value)
	case "applyWord":
		var result core.ApplyResult
		result, err = core.ApplyVocab(value)
		affected = result.Lines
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
		"affected": affected,
	}, nil
}

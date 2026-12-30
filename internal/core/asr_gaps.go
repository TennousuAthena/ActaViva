package core

import (
	"encoding/json"
	"slices"
)

// ASRGap describes untranscribed speech in seconds on the original recording.
// Do not insert placeholder lines: notes and speaker matches depend on indices.
type ASRGap struct {
	Language   string
	Start, End float64
}

func SaveASRGaps(id string, gaps []ASRGap) error {
	return saveASRGaps(id, gaps)
}

func saveASRGaps(id string, gaps []ASRGap) error {
	if len(gaps) == 0 {
		_, err := DB.X("DELETE FROM asr_gaps WHERE rec_id=?", id)
		return err
	}
	raw, err := json.Marshal(gaps)
	if err != nil {
		return err
	}
	_, err = DB.X("INSERT OR REPLACE INTO asr_gaps(rec_id,ranges) VALUES(?,?)", id, string(raw))
	return err
}

// ASRGapNotice is localized on read, even after a change of interface language.
func ASRGapNotice(id string) string {
	row, err := DB.Q1("SELECT ranges FROM asr_gaps WHERE rec_id=?", id)
	var gaps []ASRGap
	if err != nil || row == nil || json.Unmarshal([]byte(row.S("ranges")), &gaps) != nil || len(gaps) == 0 {
		return ""
	}
	var names []string
	for _, gap := range gaps {
		if tinyCodes[gap.Language] == "" {
			continue
		}
		name := LanguageName(gap.Language)
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return tr("部分语种不支持轻量转写")
	}
	return tr("部分内容未转写，需补充语言包：%s", listed(names))
}

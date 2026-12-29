package core

import (
	"actaviva/internal/sqlite"
	"encoding/json"
	"path/filepath"
	"strings"
)

func recordingTx(tx *sqlite.Tx, id string) (*Recording, error) {
	rows, err := TxQ(tx, "SELECT * FROM recordings WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errNoRec
	}
	return decodeRec(rows[0]), nil
}

// Keep the prior transcript together with the evidence it was numbered for.
// Only the current revision participates in search, active tasks and export.
func archiveTranscript(tx *sqlite.Tx, id string) error {
	r, err := recordingTx(tx, id)
	if err != nil {
		return err
	}
	lines, err := TxQ(tx, "SELECT * FROM lines WHERE rec_id=? ORDER BY idx", id)
	if err != nil {
		return err
	}
	todos, err := TxQ(tx, "SELECT * FROM todos WHERE rec_id=? ORDER BY id", id)
	if err != nil {
		return err
	}
	if len(lines) > 0 || r.Notes != nil || len(todos) > 0 {
		raw, e := json.Marshal(F{"recording": r, "lines": linesOf(lines), "todos": todos})
		if e != nil {
			return e
		}
		if _, err = tx.Execute("INSERT INTO transcript_history(rec_id,saved_at,snapshot) VALUES(?,?,?)", id, NowISO(), string(raw)); err != nil {
			return err
		}
	}
	// A title taken from superseded notes may itself assert an obsolete
	// conclusion. A title chosen by the user always survives.
	if !r.TitleLocked && r.Notes != nil && r.Notes.Title != "" && r.Title == r.Notes.Title {
		name := strings.TrimSuffix(r.SourceName, filepath.Ext(r.SourceName))
		if _, err = tx.Execute("UPDATE recordings SET title=? WHERE id=?", name, id); err != nil {
			return err
		}
	}
	for _, q := range []string{
		"DELETE FROM notes_fts WHERE rec_id=?", "DELETE FROM todos WHERE rec_id=?", "UPDATE corrections SET undone=1 WHERE rec_id=?",
		`UPDATE recordings SET notes='',summary='',notes_status='none',notes_at='',notes_model='',edited_at='',transcript_version=transcript_version+1 WHERE id=?`,
	} {
		if _, err = tx.Execute(q, id); err != nil {
			return err
		}
	}
	return nil
}

func TranscriptHistory(id string) ([]Row, error) {
	rows, err := DB.Q("SELECT id,saved_at,snapshot FROM transcript_history WHERE rec_id=? ORDER BY id DESC", id)
	for _, r := range rows {
		r["snapshot"] = json.RawMessage(r.S("snapshot"))
	}
	return rows, err
}

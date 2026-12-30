package core

import (
	"actaviva/internal/i18n"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"actaviva/internal/sqlite"
)

var schema = []string{
	`CREATE TABLE IF NOT EXISTS recordings(
  id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', title_locked INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL DEFAULT 'auto', status TEXT NOT NULL DEFAULT 'queued', stage TEXT NOT NULL DEFAULT '',
  progress REAL NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '', source_path TEXT NOT NULL DEFAULT '',
  source_name TEXT NOT NULL DEFAULT '', audio_file TEXT NOT NULL DEFAULT '', duration REAL NOT NULL DEFAULT 0,
  language TEXT NOT NULL DEFAULT 'auto', num_speakers INTEGER, recorded_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, speakers TEXT NOT NULL DEFAULT '{}',
  voices TEXT NOT NULL DEFAULT '{}', stages TEXT NOT NULL DEFAULT '{}', notes TEXT NOT NULL DEFAULT '',
  notes_status TEXT NOT NULL DEFAULT 'none', notes_model TEXT NOT NULL DEFAULT '', notes_at TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]', summary TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS lines(
  rec_id TEXT NOT NULL, idx INTEGER NOT NULL, start REAL NOT NULL, end REAL NOT NULL,
  speaker INTEGER NOT NULL DEFAULT -1, conf REAL NOT NULL DEFAULT 0, text TEXT NOT NULL, PRIMARY KEY(rec_id, idx))`,
	`CREATE VIRTUAL TABLE IF NOT EXISTS lines_fts USING fts5(text, py, rec_id UNINDEXED, idx UNINDEXED, tokenize='trigram')`,
	`CREATE VIRTUAL TABLE IF NOT EXISTS notes_fts USING fts5(text, py, rec_id UNINDEXED, field UNINDEXED, t UNINDEXED, tokenize='trigram')`,
	`CREATE TABLE IF NOT EXISTS todos(
  id INTEGER PRIMARY KEY AUTOINCREMENT, rec_id TEXT NOT NULL, text TEXT NOT NULL, owner TEXT NOT NULL DEFAULT '',
  due TEXT NOT NULL DEFAULT '', t REAL, evidence TEXT NOT NULL DEFAULT '[]', status TEXT NOT NULL DEFAULT 'open',
  created_at TEXT NOT NULL, done_at TEXT NOT NULL DEFAULT '', UNIQUE(rec_id, text))`,
	`CREATE TABLE IF NOT EXISTS vocab(
  word TEXT PRIMARY KEY, heard TEXT NOT NULL DEFAULT '[]', note TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT 'user', fixes INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS insights(
  id INTEGER PRIMARY KEY AUTOINCREMENT, rec_id TEXT, kind TEXT NOT NULL, question TEXT NOT NULL DEFAULT '',
  content TEXT NOT NULL, refs TEXT NOT NULL DEFAULT '[]', model TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS corrections(
  id INTEGER PRIMARY KEY AUTOINCREMENT, rec_id TEXT NOT NULL, heard TEXT NOT NULL, word TEXT NOT NULL,
  changes TEXT NOT NULL, created_at TEXT NOT NULL, undone INTEGER NOT NULL DEFAULT 0)`,
	`CREATE TABLE IF NOT EXISTS people(
  name TEXT PRIMARY KEY, voiceprint TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS voice_samples(
  id TEXT PRIMARY KEY, voice TEXT NOT NULL, source TEXT NOT NULL DEFAULT '', rec_id TEXT NOT NULL DEFAULT '',
  speaker INTEGER NOT NULL DEFAULT -1, label TEXT NOT NULL DEFAULT '', seconds REAL NOT NULL DEFAULT 0, created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS voices(
  id TEXT PRIMARY KEY, built TEXT NOT NULL DEFAULT '', checked TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS folders(name TEXT PRIMARY KEY, created_at TEXT NOT NULL)`,
	// Recordings another process changed (an agent through MCP, the command
	// line), for the open window to show; "" is something else of the library.
	`CREATE TABLE IF NOT EXISTS ignored_sources(source_key TEXT PRIMARY KEY, stamp TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS transcript_history(id INTEGER PRIMARY KEY, rec_id TEXT NOT NULL, saved_at TEXT NOT NULL, snapshot TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS asr_gaps(rec_id TEXT PRIMARY KEY, ranges TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS touched(rec_id TEXT PRIMARY KEY)`,
	`CREATE INDEX IF NOT EXISTS idx_samples_voice ON voice_samples(voice)`,
	`CREATE INDEX IF NOT EXISTS idx_todos_status ON todos(status)`,
	`CREATE INDEX IF NOT EXISTS idx_insights_rec ON insights(rec_id)`,
}

// schemaVersion 2: pinyin keys come from this program, so the index and the
// queries agree on every character's reading. 3: avatars, when a word of the
// word list was last used, who made a correction, and voiceprint clips. 4:
// folders, and when a transcript was last edited. 5: folders inside folders,
// by path. 6: canonical source identities, audio streams and transcript history.
const schemaVersion = 6

// newColumns came after schema 2, for libraries made before.
var newColumns = [][3]string{
	{"people", "avatar", "TEXT NOT NULL DEFAULT ''"},
	{"vocab", "used_at", "TEXT NOT NULL DEFAULT ''"},
	{"corrections", "source", "TEXT NOT NULL DEFAULT ''"},
	{"recordings", "folder", "TEXT NOT NULL DEFAULT ''"},
	{"recordings", "edited_at", "TEXT NOT NULL DEFAULT ''"},
	{"recordings", "transcript_version", "INTEGER NOT NULL DEFAULT 0"},
	{"recordings", "source_key", "TEXT NOT NULL DEFAULT ''"},
	{"recordings", "audio_hash", "TEXT NOT NULL DEFAULT ''"},
	{"recordings", "source_hash", "TEXT NOT NULL DEFAULT ''"},
	{"recordings", "audio_track", "INTEGER NOT NULL DEFAULT 0"},
	{"recordings", "track_count", "INTEGER NOT NULL DEFAULT 1"},
	{"recordings", "export_error", "TEXT NOT NULL DEFAULT ''"},
}

// Row is one result row by column name.
type Row map[string]any

func (r Row) S(k string) string {
	switch v := r[k].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func (r Row) F(k string) float64 {
	switch v := r[k].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	}
	return 0
}

func (r Row) I(k string) int64 {
	switch v := r[k].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	}
	return 0
}

// FPtr is a nullable REAL.
func (r Row) FPtr(k string) *float64 {
	switch v := r[k].(type) {
	case float64:
		return &v
	case int64:
		f := float64(v)
		return &f
	}
	return nil
}

// Store is the library's SQLite database.
type Store struct {
	db *sqlite.DB
}

// DB is the open library. Open sets it.
var DB *Store

// OnChange, when set, hears about every change to a recording.
var OnChange func(id string)

func changed(id string) {
	if OnChange != nil && id != "" {
		OnChange(id)
	}
}

// Open opens (and creates) the library at Home.
func Open() error {
	if DB != nil {
		return nil
	}
	if err := EnsureDirs(); err != nil {
		return err
	}
	lock, err := libraryLock("open")
	if err != nil {
		return err
	}
	defer lock.Close()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, DBPath(), sqlite.OpenOptions{BusyTimeout: 15 * time.Second})
	if err != nil {
		return i18n.Error("无法打开录音库：%v", err)
	}
	s := &Store{db: db}
	defer func() {
		if DB == nil {
			db.Close()
		}
	}()
	if _, err := s.Q("PRAGMA journal_mode=WAL"); err != nil {
		return err
	}
	if _, err := s.X("PRAGMA synchronous=FULL"); err != nil {
		return err
	}
	for _, stmt := range schema {
		if _, err := s.X(stmt); err != nil {
			return i18n.Error("建表失败：%v", err)
		}
	}
	if err = s.migrate(); err != nil {
		return err
	}
	if err = s.rebaseLibrary(); err != nil {
		return err
	}
	if err = s.recoverInbox(); err != nil {
		return err
	}
	DB = s
	return nil
}

// Close closes the library.
func Close() {
	if DB != nil {
		DB.db.Close()
		DB = nil
	}
}

func (s *Store) migrate() error {
	row, err := s.Q1("PRAGMA user_version")
	if err != nil {
		return err
	}
	version := int64(0)
	if row != nil {
		version = row.I("user_version")
	}
	if version >= schemaVersion {
		return nil
	}
	for _, c := range newColumns {
		cols, err := s.Q("SELECT name FROM pragma_table_info('" + c[0] + "')")
		if err != nil {
			return err
		}
		have := false
		for _, r := range cols {
			have = have || r.S("name") == c[1]
		}
		if !have {
			if _, err := s.X("ALTER TABLE " + c[0] + " ADD COLUMN " + c[1] + " " + c[2]); err != nil {
				return err
			}
		}
	}
	if version == 4 {
		// A "/" in a folder's name now says it is inside another.
		for _, q := range []string{"UPDATE OR IGNORE folders SET name=replace(name,'/','／') WHERE name LIKE '%/%'",
			"UPDATE recordings SET folder=replace(folder,'/','／') WHERE folder LIKE '%/%'"} {
			if _, err := s.X(q); err != nil {
				return err
			}
		}
	}
	if err := s.migrateSources(); err != nil {
		return err
	}
	if version >= 2 {
		_, err = s.X(fmt.Sprintf("PRAGMA user_version=%d", schemaVersion))
		return err
	}
	for _, table := range []string{"lines_fts", "notes_fts"} {
		rows, err := s.Q("SELECT rowid AS r, text FROM " + table)
		if err != nil {
			return err
		}
		err = s.Tx(func(tx *sqlite.Tx) error {
			for _, r := range rows {
				if _, err := tx.Execute("UPDATE "+table+" SET py=? WHERE rowid=?", PinyinKey(r.S("text")), r.I("r")); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	_, err = s.X(fmt.Sprintf("PRAGMA user_version=%d", schemaVersion))
	return err
}

func args(in []any) []any {
	out := make([]any, len(in))
	for i, a := range in {
		switch v := a.(type) {
		case *float64:
			if v == nil {
				out[i] = nil
			} else {
				out[i] = *v
			}
		case *int:
			if v == nil {
				out[i] = nil
			} else {
				out[i] = *v
			}
		case bool:
			if v {
				out[i] = 1
			} else {
				out[i] = 0
			}
		default:
			out[i] = a
		}
	}
	return out
}

func rowsOf(r sqlite.Rows) []Row {
	out := make([]Row, 0, len(r.Values))
	for _, vals := range r.Values {
		row := Row{}
		for j, c := range r.Columns {
			row[c] = vals[j]
		}
		out = append(out, row)
	}
	return out
}

// Q runs a query.
func (s *Store) Q(sql string, a ...any) ([]Row, error) {
	r, err := s.db.Query(context.Background(), sql, args(a)...)
	if err != nil {
		return nil, err
	}
	return rowsOf(r), nil
}

// Q1 is the first row of a query, or nil.
func (s *Store) Q1(sql string, a ...any) (Row, error) {
	rows, err := s.Q(sql, a...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// X runs one statement.
func (s *Store) X(sql string, a ...any) (sqlite.Result, error) {
	return s.db.Execute(context.Background(), sql, args(a)...)
}

// Tx runs fn in one immediate transaction.
func (s *Store) Tx(fn func(tx *sqlite.Tx) error) error {
	return s.db.TransactionFunc(context.Background(), fn)
}

// TxX is tx.Execute with the store's argument conversion.
func TxX(tx *sqlite.Tx, sql string, a ...any) (sqlite.Result, error) {
	return tx.Execute(sql, args(a)...)
}

func TxQ(tx *sqlite.Tx, sql string, a ...any) ([]Row, error) {
	r, err := tx.Query(sql, args(a)...)
	if err != nil {
		return nil, err
	}
	return rowsOf(r), nil
}

// NowISO is local time with its offset and no fraction.
func NowISO() string { return time.Now().Format("2006-01-02T15:04:05-07:00") }

// Existing IDs are opaque. New ones keep the date and use 80 random bits.
func NewID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return time.Now().Format("060102") + hex.EncodeToString(b)
}

// MARK: - Recordings

// Recording is one row of recordings, with its JSON fields decoded.
type Recording struct {
	TranscriptVersion int64             `json:"-"`
	ID                string            `json:"id"`
	Title             string            `json:"title"`
	TitleLocked       bool              `json:"title_locked"`
	Kind              string            `json:"kind"`
	Status            string            `json:"status"`
	Stage             string            `json:"stage"`
	Progress          float64           `json:"progress"`
	Error             string            `json:"error"`
	SourcePath        string            `json:"source_path"`
	AudioHash         string            `json:"-"`
	SourceHash        string            `json:"-"`
	AudioTrack        int               `json:"audio_track"`
	TrackCount        int               `json:"track_count"`
	ExportError       string            `json:"export_error"`
	SourceName        string            `json:"source_name"`
	AudioFile         string            `json:"audio_file"`
	Duration          float64           `json:"duration"`
	Language          string            `json:"language"`
	NumSpeakers       int               `json:"num_speakers"`
	RecordedAt        string            `json:"recorded_at"`
	CreatedAt         string            `json:"created_at"`
	UpdatedAt         string            `json:"updated_at"`
	Speakers          map[string]string `json:"speakers"`
	Voices            map[string]any    `json:"voices"`
	Stages            map[string]string `json:"stages"`
	Notes             *Notes            `json:"notes"`
	NotesStatus       string            `json:"notes_status"`
	NotesModel        string            `json:"notes_model"`
	NotesAt           string            `json:"notes_at"`
	Tags              []string          `json:"tags"`
	Summary           string            `json:"summary"`
	// Folder is the folder it is in, "" for none.
	Folder string `json:"folder"`
	// EditedAt is when its transcript was last edited by hand.
	EditedAt string `json:"edited_at"`
}

func decodeRec(r Row) *Recording {
	rec := &Recording{
		TranscriptVersion: r.I("transcript_version"), ID: r.S("id"), Title: r.S("title"), TitleLocked: r.I("title_locked") != 0, Kind: r.S("kind"),
		Status: r.S("status"), Stage: r.S("stage"), Progress: r.F("progress"), Error: r.S("error"),
		SourcePath: r.S("source_path"), AudioHash: r.S("audio_hash"), SourceHash: r.S("source_hash"), AudioTrack: int(r.I("audio_track")), TrackCount: int(r.I("track_count")), ExportError: r.S("export_error"), SourceName: r.S("source_name"), AudioFile: r.S("audio_file"),
		Duration: r.F("duration"), Language: r.S("language"), NumSpeakers: int(r.I("num_speakers")),
		RecordedAt: r.S("recorded_at"), CreatedAt: r.S("created_at"), UpdatedAt: r.S("updated_at"),
		NotesStatus: r.S("notes_status"), NotesModel: r.S("notes_model"), NotesAt: r.S("notes_at"),
		Summary: r.S("summary"), Folder: r.S("folder"), EditedAt: r.S("edited_at"),
		Speakers: map[string]string{}, Voices: map[string]any{}, Stages: map[string]string{}, Tags: []string{},
	}
	_ = json.Unmarshal([]byte(r.S("speakers")), &rec.Speakers)
	_ = json.Unmarshal([]byte(r.S("voices")), &rec.Voices)
	_ = json.Unmarshal([]byte(r.S("stages")), &rec.Stages)
	_ = json.Unmarshal([]byte(r.S("tags")), &rec.Tags)
	if raw := r.S("notes"); raw != "" {
		var n Notes
		if json.Unmarshal([]byte(raw), &n) == nil {
			rec.Notes = &n
		}
	}
	if rec.Speakers == nil {
		rec.Speakers = map[string]string{}
	}
	if rec.Voices == nil {
		rec.Voices = map[string]any{}
	}
	if rec.Stages == nil {
		rec.Stages = map[string]string{}
	}
	if rec.Tags == nil {
		rec.Tags = []string{}
	}
	return rec
}

// GetRec is a recording, or nil.
func GetRec(id string) *Recording {
	r, err := DB.Q1("SELECT * FROM recordings WHERE id=?", id)
	if err != nil || r == nil {
		return nil
	}
	return decodeRec(r)
}

// AllRecs lists recordings; where is SQL after FROM recordings.
func AllRecs(where string, a ...any) []*Recording {
	rows, err := DB.Q("SELECT * FROM recordings "+where, a...)
	if err != nil {
		return nil
	}
	out := make([]*Recording, 0, len(rows))
	for _, r := range rows {
		out = append(out, decodeRec(r))
	}
	return out
}

var jsonFields = map[string]bool{"speakers": true, "voices": true, "stages": true, "tags": true, "notes": true}

func encodeField(k string, v any) any {
	if jsonFields[k] {
		if s, ok := v.(string); ok {
			return s
		}
		if n, ok := v.(*Notes); ok && n == nil {
			return ""
		}
		raw, _ := json.Marshal(v)
		return string(raw)
	}
	return v
}

// F is a set of fields to write.
type F map[string]any

// InsertRec adds a recording and returns its id.
func InsertRec(f F) (string, error) { return insertRec(f, nil) }

// A queued transcript must become visible together with its lines, even
// if a worker in another process is already running.
func insertRec(f F, lines []Line) (string, error) {
	id, _ := f["id"].(string)
	if id == "" {
		id = NewID()
	}
	now := NowISO()
	f["id"] = id
	if _, ok := f["created_at"]; !ok {
		f["created_at"] = now
	}
	if _, ok := f["updated_at"]; !ok {
		f["updated_at"] = now
	}
	if path, ok := f["source_path"].(string); ok {
		f["source_key"] = sourceKey(path)
	}
	keys := sortedKeys(f)
	vals := make([]any, len(keys))
	for i, k := range keys {
		vals[i] = encodeField(k, f[k])
	}
	stmt := fmt.Sprintf("INSERT INTO recordings(%s) VALUES(%s)", strings.Join(keys, ","),
		strings.TrimSuffix(strings.Repeat("?,", len(keys)), ","))
	var err error
	if lines == nil {
		_, err = DB.X(stmt, vals...)
	} else {
		err = DB.Tx(func(tx *sqlite.Tx) error {
			if _, err := TxX(tx, stmt, vals...); err != nil {
				return err
			}
			if err := replaceLines(tx, id, lines); err != nil {
				return err
			}
			// A ready recording with notes must also appear in search and to-dos
			// in this transaction, even if the app quits during import.
			if n, ok := f["notes"].(*Notes); ok && n != nil {
				if err := indexNotes(tx, id, n); err != nil {
					return err
				}
				return syncTodos(tx, id, n)
			}
			return nil
		})
	}
	if err == nil {
		changed(id)
	}
	return id, err
}

// UpdateRec writes fields of a recording.
func UpdateRec(id string, f F) error {
	if len(f) == 0 {
		return nil
	}
	err := writeRec(id, f)
	if err == nil {
		changed(id)
	}
	return err
}

func writeRec(id string, f F) error {
	return DB.Tx(func(tx *sqlite.Tx) error { return updateRec(tx, id, f) })
}

func updateRec(tx *sqlite.Tx, id string, f F) error {
	if len(f) == 0 {
		return nil
	}
	f["updated_at"] = NowISO()
	if path, ok := f["source_path"].(string); ok {
		f["source_key"] = sourceKey(path)
	}
	keys := sortedKeys(f)
	sets := make([]string, len(keys))
	vals := make([]any, 0, len(keys)+1)
	for i, k := range keys {
		sets[i] = k + "=?"
		vals = append(vals, encodeField(k, f[k]))
	}
	vals = append(vals, id)
	_, err := TxX(tx, "UPDATE recordings SET "+strings.Join(sets, ",")+" WHERE id=?", vals...)
	return err
}

func sortedKeys(f F) []string {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// MarkStage records how a stage ended.
func MarkStage(id, stage, state string) {
	rec := GetRec(id)
	if rec == nil {
		return
	}
	rec.Stages[stage] = state
	_ = UpdateRec(id, F{"stages": rec.Stages})
}

// DeleteRec removes a recording and everything that hangs off it.
func DeleteRec(id string) error {
	err := DB.Tx(func(tx *sqlite.Tx) error {
		rows, err := TxQ(tx, "SELECT source_path,source_key FROM recordings WHERE id=?", id)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errNoRec
		}
		if path := rows[0].S("source_path"); path != "" && filepath.Dir(path) != RecDir(id) {
			if info, e := os.Stat(path); e == nil {
				if _, err = tx.Execute("INSERT OR REPLACE INTO ignored_sources(source_key,stamp) VALUES(?,?)", rows[0].S("source_key"), fileStamp(info)); err != nil {
					return err
				}
			}
		}
		for _, t := range []string{"lines", "lines_fts", "notes_fts", "todos", "insights", "corrections", "transcript_history", "asr_gaps"} {
			if _, err := tx.Execute("DELETE FROM "+t+" WHERE rec_id=?", id); err != nil {
				return err
			}
		}
		_, err = tx.Execute("DELETE FROM recordings WHERE id=?", id)
		return err
	})
	if err == nil {
		_ = os.RemoveAll(RecDir(id))
		changed(id)
	}
	return err
}

// MARK: - Lines

// Line is one sentence of a transcript.
type Line struct {
	Idx     int     `json:"idx"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speaker int     `json:"speaker"`
	Conf    float64 `json:"conf"`
	Text    string  `json:"text"`
}

// GetLines is a recording's transcript in order.
func GetLines(id string) []Line {
	rows, err := DB.Q("SELECT idx, start, end, speaker, conf, text FROM lines WHERE rec_id=? ORDER BY idx", id)
	if err != nil {
		return nil
	}
	return linesOf(rows)
}
func linesOf(rows []Row) []Line {
	out := make([]Line, len(rows))
	for i, r := range rows {
		out[i] = Line{Idx: int(r.I("idx")), Start: r.F("start"), End: r.F("end"), Speaker: int(r.I("speaker")),
			Conf: r.F("conf"), Text: r.S("text")}
	}
	return out
}

// ReplaceLines writes a whole transcript and its search index.
func ReplaceLines(id string, lines []Line) error {
	return DB.Tx(func(tx *sqlite.Tx) error {
		if err := archiveTranscript(tx, id); err != nil {
			return err
		}
		return replaceLines(tx, id, lines)
	})
}

func replaceLines(tx *sqlite.Tx, id string, lines []Line) error {
	if _, err := tx.Execute("DELETE FROM lines WHERE rec_id=?", id); err != nil {
		return err
	}
	if _, err := tx.Execute("DELETE FROM lines_fts WHERE rec_id=?", id); err != nil {
		return err
	}
	for i, l := range lines {
		if _, err := tx.Execute("INSERT INTO lines(rec_id, idx, start, end, speaker, conf, text) VALUES(?,?,?,?,?,?,?)",
			id, i, l.Start, l.End, l.Speaker, l.Conf, l.Text); err != nil {
			return err
		}
		if _, err := tx.Execute("INSERT INTO lines_fts(text, py, rec_id, idx) VALUES(?,?,?,?)",
			l.Text, PinyinKey(l.Text), id, i); err != nil {
			return err
		}
	}
	return nil
}

// SetLineText changes one line and its index entry.
func SetLineText(id string, idx int, text string) error {
	return DB.Tx(func(tx *sqlite.Tx) error { return setLineText(tx, id, idx, text) })
}
func setLineText(tx *sqlite.Tx, id string, idx int, text string) error {
	res, err := tx.Execute("UPDATE lines SET text=? WHERE rec_id=? AND idx=?", text, id, idx)
	if err != nil {
		return err
	}
	if res.Changes != 1 {
		return errStale
	}
	if _, err = tx.Execute("DELETE FROM lines_fts WHERE rec_id=? AND idx=?", id, idx); err != nil {
		return err
	}
	_, err = tx.Execute("INSERT INTO lines_fts(text, py, rec_id, idx) VALUES(?,?,?,?)", text, PinyinKey(text), id, idx)
	return err
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func nonNil(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

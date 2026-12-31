package main

import (
	"actaviva/internal/i18n"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"actaviva/internal/core"
)

// Library is what the page calls: the recordings, their notes, search, the AI
// features and the settings.
type Library struct{}

// Brief is a recording in the list.
type Brief struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Kind         string   `json:"kind"`
	Status       string   `json:"status"`
	Stage        string   `json:"stage"`
	StageLabel   string   `json:"stage_label"`
	Progress     float64  `json:"progress"`
	Error        string   `json:"error"`
	Duration     float64  `json:"duration"`
	RecordedAt   string   `json:"recorded_at"`
	CreatedAt    string   `json:"created_at"`
	Summary      string   `json:"summary"`
	People       []string `json:"people"`
	NotesStatus  string   `json:"notes_status"`
	TodosOpen    int      `json:"todos_open"`
	SilentSample bool     `json:"silent_sample"`
	HasAudio     bool     `json:"has_audio"`
	Tags         []string `json:"tags"`
	Folder       string   `json:"folder"`
	SourceName   string   `json:"source_name"`
}

func stageLabel(rec *core.Recording) string {
	st := rec.Stage
	if st == "" {
		st = core.NextStage(rec)
	}
	return core.StageName(st)
}

func stageNames() map[string]string {
	out := map[string]string{}
	for st := range core.StageLabel {
		out[st] = core.StageName(st)
	}
	return out
}

func brief(rec *core.Recording, todos map[string]int) Brief {
	return Brief{ID: rec.ID, Title: rec.Title, Kind: rec.Kind, Status: rec.Status, Stage: rec.Stage, StageLabel: stageLabel(rec),
		Progress: rec.Progress, Error: rec.Error, Duration: rec.Duration, RecordedAt: rec.RecordedAt, CreatedAt: rec.CreatedAt,
		Summary: core.UnquoteMeIn(rec.Summary), People: core.Names(rec), NotesStatus: rec.NotesStatus, TodosOpen: todos[rec.ID],
		SilentSample: rec.IsSilentSample(), HasAudio: playbackFile(rec) != "", Tags: rec.Tags,
		Folder: rec.Folder, SourceName: rec.SourceName}
}

// Only expose the two playback filenames served by the local media handler.
func playbackFile(rec *core.Recording) string {
	if rec == nil {
		return ""
	}
	name := "audio.m4a"
	if rec.AudioFile == "audio.wav" {
		name = rec.AudioFile
	}
	if fileExists(filepath.Join(core.RecDir(rec.ID), name)) {
		return name
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

func openTodoCounts() map[string]int {
	rows, _ := core.DB.Q("SELECT rec_id, count(*) AS c FROM todos WHERE status='open' GROUP BY rec_id")
	out := map[string]int{}
	for _, r := range rows {
		out[r.S("rec_id")] = int(r.I("c"))
	}
	return out
}

// Status is what the sidebar shows.
type Status struct {
	Queue       []Brief           `json:"queue"`
	Total       int               `json:"total"`
	Failed      int               `json:"failed"`
	Seconds     float64           `json:"seconds"`
	OMLX        bool              `json:"omlx"`
	Speech      bool              `json:"speech"`
	Voiceprints []string          `json:"voiceprints"`
	LLM         LLMStatus         `json:"llm"`
	ASR         ASRStatus         `json:"asr"`
	Kinds       map[string]string `json:"kinds"`
	KindList    []core.KindDef    `json:"kind_list"`
	Stages      map[string]string `json:"stages"`
	Owner       string            `json:"owner"`
	TodosOpen   int               `json:"todos_open"`
	TodosAll    int               `json:"todos_all"`
	TodosMine   int               `json:"todos_mine"`
	Home        string            `json:"home"`
	Processing  bool              `json:"processing"`
	// MediaBase is where the loopback server serves audio, clips and avatars.
	MediaBase string `json:"media_base"`
}

// LLMStatus says which AI service is set up.
type LLMStatus struct {
	Destinations map[string]core.ModelPrivacy `json:"destinations"`
	Configured   bool                         `json:"configured"`
	Model        string                       `json:"model"`
	Backend      string                       `json:"backend"`
	Provider     string                       `json:"provider"`
}

// ASRStatus reports the selected service. With no service, a ready system
// recognizer is enough for a recording to go through.
type ASRStatus struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Local    bool   `json:"local"`
	Up       bool   `json:"up"`
}

var omlxCache struct {
	at time.Time
	up bool
}

// Status reports the queue, the services and the library's size.
func (Library) Status() Status {
	s := core.LoadSettings()
	queue := []Brief{}
	for _, r := range core.AllRecs("WHERE status IN ('queued','processing') ORDER BY created_at") {
		queue = append(queue, brief(r, nil))
	}
	if time.Since(omlxCache.at) > 10*time.Second {
		omlxCache.up, omlxCache.at = core.OMLXUp(), time.Now()
	}
	row, _ := core.DB.Q1("SELECT count(*) AS total, sum(status='failed') AS failed, sum(duration) AS seconds FROM recordings")
	// Mine: the owner's, alone or with others (「我、嘉慧」).
	todos, _ := core.DB.Q1("SELECT sum(status='open') AS c, sum(status!='dismissed') AS n, "+
		"sum(status='open' AND ('、'||replace(replace(replace(owner,'，','、'),',','、'),'/','、')||'、') LIKE '%、'||?||'、%') AS mine FROM todos", s.OwnerName)
	names := core.VoiceIDs()
	kinds := map[string]string{}
	for _, k := range core.KindList() {
		kinds[k.ID] = k.Name
	}
	destinations := make(map[string]core.ModelPrivacy, len(core.LLMUses))
	for _, use := range core.LLMUses {
		destinations[use] = s.TextPrivacy(use)
	}
	st := Status{Queue: queue, OMLX: omlxCache.up, Speech: core.Speech != nil, Voiceprints: names,
		LLM: LLMStatus{Configured: core.RouteFor("").Ready(), Model: core.LLMLabel(s.LLM), Backend: s.LLM.Backend,
			Provider: core.LLMProvider(s.LLM), Destinations: destinations},
		ASR: ASRStatus{Provider: s.ASR.Provider, Name: core.ASRName(s.ASR), Local: core.ASRLocal(s.ASR),
			Up: s.ASR.Provider != "" && (s.ASR.Provider != "omlx" || !core.ProviderOf("omlx").AtDefault(s.ASR.BaseURL) || omlxCache.up)},
		Kinds: kinds, KindList: core.KindList(), Stages: stageNames(), Owner: s.OwnerName, Home: core.Home, Processing: processing, MediaBase: currentMediaBase()}
	if row != nil {
		st.Total, st.Failed, st.Seconds = int(row.I("total")), int(row.I("failed")), row.F("seconds")
	}
	if s.ASR.Provider == "" && !s.ASR.DisableSystem && systemReady(s.Language) {
		st.ASR.Name, st.ASR.Local, st.ASR.Up = tr("系统转写"), true, true
	}
	if todos != nil {
		st.TodosOpen, st.TodosAll, st.TodosMine = int(todos.I("c")), int(todos.I("n")), int(todos.I("mine"))
	}
	return st
}

// Recordings lists the library, newest first, optionally of one kind, with
// one person, with one tag or in one folder (and the ones inside it).
func (Library) Recordings(kind, person, tag, folder string) []Brief {
	todos := openTodoCounts()
	out := []Brief{}
	for _, r := range core.AllRecs("ORDER BY recorded_at DESC, created_at DESC") {
		if kind != "" && r.Kind != kind {
			continue
		}
		if person != "" && !containsStr(core.Names(r), person) {
			continue
		}
		if tag != "" && !containsStr(r.Tags, tag) || folder != "" && !core.InFolder(r.Folder, folder) {
			continue
		}
		out = append(out, brief(r, todos))
	}
	return out
}

func containsStr(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// DetailLine is a transcript line with its speaker's name.
type DetailLine struct {
	Idx     int     `json:"idx"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Speaker int     `json:"speaker"`
	Conf    float64 `json:"conf"`
	Text    string  `json:"text"`
	Who     string  `json:"who"`
}

// VoiceInfo is how sure the voiceprints were about a voice.
type VoiceInfo struct {
	// Best is the name of the closest voiceprint, Voice its id.
	Best     string  `json:"best"`
	Voice    string  `json:"voice"`
	Score    float64 `json:"score"`
	Margin   float64 `json:"margin"`
	Accepted bool    `json:"accepted"`
	// Rejected is the name the user said this voice is not.
	Rejected string `json:"rejected"`
}

// SpeakerInfo is one voice of a recording.
type SpeakerInfo struct {
	Speaker int        `json:"speaker"`
	Name    string     `json:"name"`
	Seconds float64    `json:"seconds"`
	Lines   int        `json:"lines"`
	Named   bool       `json:"named"`
	Voice   *VoiceInfo `json:"voice"`
	// HasVoiceprint says the person named has a voiceprint.
	HasVoiceprint bool `json:"has_voiceprint"`
}

// CorrectionInfo is a fix that can still be undone.
type CorrectionInfo struct {
	ID        int64  `json:"id"`
	Heard     string `json:"heard"`
	Word      string `json:"word"`
	CreatedAt string `json:"created_at"`
}

// Detail is one recording with everything the page shows.
type Detail struct {
	ASRNotice    string            `json:"asr_notice"`
	BuiltinModel string            `json:"builtin_model"`
	SystemASR    bool              `json:"system_asr"`
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	TitleLocked  bool              `json:"title_locked"`
	Kind         string            `json:"kind"`
	Status       string            `json:"status"`
	Stage        string            `json:"stage"`
	StageLabel   string            `json:"stage_label"`
	Progress     float64           `json:"progress"`
	Error        string            `json:"error"`
	Duration     float64           `json:"duration"`
	RecordedAt   string            `json:"recorded_at"`
	CreatedAt    string            `json:"created_at"`
	Language     string            `json:"language"`
	Notes        *core.Notes       `json:"notes"`
	NotesStatus  string            `json:"notes_status"`
	SilentSample bool              `json:"silent_sample"`
	NotesModel   string            `json:"notes_model"`
	NotesAt      string            `json:"notes_at"`
	Tags         []string          `json:"tags"`
	Folder       string            `json:"folder"`
	Summary      string            `json:"summary"`
	SourceName   string            `json:"source_name"`
	ExportError  string            `json:"export_error"`
	AudioTrack   int               `json:"audio_track"`
	TrackCount   int               `json:"track_count"`
	SourcePath   string            `json:"source_path"`
	Stages       map[string]string `json:"stages"`
	Lines        []DetailLine      `json:"lines"`
	Speakers     []SpeakerInfo     `json:"speakers"`
	Todos        []core.TodoRow    `json:"todos"`
	Insights     []core.Insight    `json:"insights"`
	Corrections  []CorrectionInfo  `json:"corrections"`
	HasAudio     bool              `json:"has_audio"`
	AudioURL     string            `json:"audio_url"`
	People       []string          `json:"people"`
	// AutoFixed lines the word list fixed by itself, AutoFixes undoes them.
	AutoFixed int     `json:"auto_fixed"`
	AutoFixes []int64 `json:"auto_fixes"`
	// NotesStale says the transcript was edited after the notes were written.
	NotesStale bool `json:"notes_stale"`
	// Undoable is the transcript's last change by hand, for Undo; 0 for none.
	Undoable int64 `json:"undoable"`
	// Guesses says parts of the transcript can be told by voice here.
	Guesses bool `json:"guesses"`
	// GuessReady says that takes no download first.
	GuessReady bool `json:"guess_ready"`
}

// Recording is one recording with its transcript, notes, to-dos and insights.
func (Library) Recording(id string) (Detail, error) {
	rec := core.GetRec(id)
	if rec == nil {
		return Detail{}, i18n.Error("录音不存在")
	}
	owner := core.LoadSettings().OwnerName
	lines := core.GetLines(id)
	out := Detail{ID: rec.ID, Title: rec.Title, TitleLocked: rec.TitleLocked, Kind: rec.Kind, Status: rec.Status,
		Stage: rec.Stage, StageLabel: stageLabel(rec), Progress: rec.Progress, Error: rec.Error, Duration: rec.Duration,
		RecordedAt: rec.RecordedAt, CreatedAt: rec.CreatedAt, Language: rec.Language, Notes: core.UnquoteMe(rec.Notes),
		NotesStatus: rec.NotesStatus, SilentSample: rec.IsSilentSample(), NotesModel: rec.NotesModel, NotesAt: rec.NotesAt, Tags: rec.Tags, Summary: core.UnquoteMeIn(rec.Summary),
		SourceName: rec.SourceName, SourcePath: rec.SourcePath, ExportError: rec.ExportError, AudioTrack: rec.AudioTrack, TrackCount: rec.TrackCount, Stages: rec.Stages, People: core.Names(rec),
		Lines: make([]DetailLine, len(lines)), Speakers: []SpeakerInfo{}, Todos: core.TodosOf(id), Insights: core.InsightsOf(id),
		Corrections: []CorrectionInfo{}}
	if rec.Stages["transcribe"] == "done" {
		out.BuiltinModel, out.SystemASR = core.SavedASR(id)
		if out.BuiltinModel == core.TinyModel {
			out.ASRNotice = core.ASRGapNotice(id)
		}
	}
	by := map[int]*SpeakerInfo{}
	order := []int{}
	for i, l := range lines {
		who := ""
		if l.Speaker >= 0 {
			who = core.SpeakerLabel(l.Speaker, rec.Speakers, owner)
			s := by[l.Speaker]
			if s == nil {
				_, named := rec.Speakers[strconv.Itoa(l.Speaker)]
				s = &SpeakerInfo{Speaker: l.Speaker, Name: who, Named: named}
				by[l.Speaker] = s
				order = append(order, l.Speaker)
			}
			s.Seconds += l.End - l.Start
			s.Lines++
		}
		out.Lines[i] = DetailLine{Idx: l.Idx, Start: l.Start, End: l.End, Speaker: l.Speaker, Conf: l.Conf, Text: l.Text, Who: who}
	}
	for _, sp := range order {
		s := by[sp]
		if v, ok := rec.Voices[strconv.Itoa(sp)].(map[string]any); ok {
			s.Voice = voiceInfo(v)
		}
		s.HasVoiceprint = s.Named && core.VoiceOf(s.Name) != ""
		out.Speakers = append(out.Speakers, *s)
	}
	sort.SliceStable(out.Speakers, func(i, j int) bool { return out.Speakers[i].Seconds > out.Speakers[j].Seconds })
	rows, _ := core.DB.Q("SELECT id, heard, word, created_at FROM corrections WHERE rec_id=? AND undone=0 AND source!='edit' ORDER BY id DESC LIMIT 5", id)
	for _, r := range rows {
		out.Corrections = append(out.Corrections, CorrectionInfo{ID: r.I("id"), Heard: r.S("heard"), Word: r.S("word"), CreatedAt: r.S("created_at")})
	}
	if name := playbackFile(rec); name != "" {
		out.HasAudio = true
		out.AudioURL = currentMediaBase() + id + "/" + name
	}
	out.AutoFixed, out.AutoFixes = core.AutoFixes(id)
	out.Folder = rec.Folder
	out.Undoable = core.LastEdit(id)
	out.NotesStale = rec.Notes != nil && rec.EditedAt > rec.NotesAt
	out.Guesses = out.HasAudio && !out.SilentSample && core.Speech != nil
	out.GuessReady = out.Guesses && voicesReady()
	return out, nil
}

// voiceInfo reads what identify_speakers.py said of a voice: the voiceprint
// it matched, or else the closest one.
func voiceInfo(v map[string]any) *VoiceInfo {
	vi := &VoiceInfo{}
	vid, _ := v["name"].(string)
	vi.Score, _ = v["score"].(float64)
	vi.Margin, _ = v["margin"].(float64)
	vi.Accepted = vid != ""
	if vid == "" {
		best := -1.0
		scores, _ := v["scores"].(map[string]any)
		for k, x := range scores {
			if f, _ := x.(float64); f > best {
				vid, best = k, f
			}
		}
	}
	if vid != "" {
		vi.Voice, vi.Best = vid, core.VoiceName(vid)
	}
	if r, _ := v["rejected"].(string); r != "" {
		vi.Rejected = core.VoiceName(r)
	}
	return vi
}

// Rename gives a recording its own title, which later notes keep.
func (Library) Rename(id, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return i18n.Error("名字不能为空")
	}
	if err := core.UpdateRec(id, core.F{"title": title, "title_locked": 1}); err != nil {
		return err
	}
	_, err := core.WriteFolder(id)
	return err
}

func (Library) RetryExport(id string) error { _, err := core.WriteFolder(id); return err }

// SetKind says what kind of recording this is.
func (Library) SetKind(id, kind string) error {
	if core.KindName(kind) == "" {
		return i18n.Error("未知的场景")
	}
	return core.UpdateRec(id, core.F{"kind": kind})
}

var confirmDelete = func(ctx context.Context, title string) (bool, error) {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: mygo.CallerWindow(ctx), Type: mygo.MessageWarning,
		Message: tr("删除「%s」？", title), Detail: tr("原文件不受影响"),
		Buttons: []string{tr("取消"), tr("删除")}, DestructiveButtons: []int{1}, CancelButton: 0})
	return err == nil && res.Button == 1, err
}

// Delete asks, then removes a recording, its notes and its audio in the
// library; the original file stays where it is.
func (Library) Delete(ctx context.Context, id string) (bool, error) {
	rec := core.GetRec(id)
	if rec == nil {
		return false, i18n.Error("录音不存在")
	}
	ok, err := confirmDelete(ctx, rec.Title)
	if err != nil || !ok {
		return false, err
	}
	return true, core.DeleteRec(id)
}

// Reprocess runs a recording again from a stage ("notes" rewrites the notes).
func (Library) Reprocess(id, from string) error {
	if core.StageLabel[from] == "" {
		return i18n.Error("未知的步骤")
	}
	return core.Requeue(id, from)
}

// Imported is what an import queued: its recordings, and how many of them are new
// (the others were in the library already).
type Imported struct {
	IDs []string `json:"ids"`
	New int      `json:"new"`
	// Refused is how many need FFmpeg, which this computer hasn't.
	Refused  int      `json:"refused"`
	Problems []string `json:"problems"`
}

// Import queues audio and video files, and the media inside folders; folder
// is the library's folder to put them in, "" for none.
func (Library) Import(paths []string, folder string) (Imported, error) {
	return importInto(paths, folder)
}

func importInto(paths []string, folder string) (Imported, error) {
	in, err := importPaths(paths)
	core.FileNew(in.IDs, folder)
	return in, err
}

func importPaths(paths []string) (Imported, error) {
	ids := []string{}
	added, refused := 0, 0
	var problems []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			problems = append(problems, tr("%s：%s", filepath.Base(p), err))
			continue
		}
		files := []string{p}
		if st.IsDir() {
			files = nil
			entries, e := os.ReadDir(p)
			if e != nil {
				problems = append(problems, tr("%s：%s", filepath.Base(p), e))
				continue
			}
			for _, e := range entries {
				if !e.IsDir() && core.MediaExts[strings.ToLower(filepath.Ext(e.Name()))] {
					files = append(files, filepath.Join(p, e.Name()))
				}
			}
		}
		for _, f := range files {
			if id := core.KnownMedia(f); id != "" {
				ids = append(ids, id)
				continue
			}
			id, err := core.AddMedia(f, "auto", "", false, 0)
			if err != nil {
				problems = append(problems, tr("%s：%s", filepath.Base(f), err))
				if errors.Is(err, core.ErrNeedsFFmpeg) {
					refused++
				}
				continue
			}
			ids = append(ids, id)
			added++
		}
	}
	core.Queue.Kick()
	if len(ids) == 0 && len(problems) > 0 {
		return Imported{IDs: ids}, errors.New(strings.Join(problems, "\n"))
	}
	return Imported{IDs: ids, New: added, Refused: refused, Problems: problems}, nil
}

func (Library) LocateSource(ctx context.Context, id string) (bool, error) {
	paths, err := chooseMedia(mygo.CallerWindow(ctx))
	if err != nil || len(paths) == 0 {
		return false, err
	}
	if len(paths) != 1 {
		return false, i18n.Error("请选择一个音频文件")
	}
	err = core.RelinkSource(ctx, id, paths[0])
	return err == nil, err
}

func (Library) ImportTrack(id string, track int) (string, error) {
	rec := core.GetRec(id)
	if rec == nil || track < 0 || track >= rec.TrackCount {
		return "", i18n.Error("音轨不存在")
	}
	return core.ImportSiblingTrack(rec, track)
}

// ChooseAndImport opens the system's file dialog and queues what was chosen,
// into one of the library's folders when given.
func (Library) ChooseAndImport(ctx context.Context, folder string) (Imported, error) {
	paths, err := chooseMedia(mygo.CallerWindow(ctx))
	if err != nil || len(paths) == 0 {
		return Imported{IDs: []string{}}, err
	}
	return importInto(paths, folder)
}

func chooseMedia(parent *mygo.Window) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: tr("导入录音"), ButtonLabel: tr("导入"),
		Message: tr("选择录音或视频"), Multiple: true,
		Filters: []mygo.FileFilter{{Name: tr("录音和视频"), MIMETypes: []string{"audio/*", "video/*"}}}})
}

// RenameSpeaker names a voice; the name of another voice merges the two.
func (Library) RenameSpeaker(id string, speaker int, name string) (core.RenameResult, error) {
	return core.RenameSpeaker(id, speaker, name)
}

// Correct fixes a misheard word across a recording (and learns it when asked).
func (Library) Correct(id, heard, word string, learn bool) (core.CorrectResult, error) {
	return core.Correct(id, heard, word, learn)
}

// Undo reverts a correction.
func (Library) Undo(id string, correction int64) (int, error) {
	return core.Undo(id, correction)
}

// EditLines gives count lines from line from new words and voices; was is
// the text they had when the edit began. Undo takes it back.
func (Library) EditLines(id string, from, count int, was string, parts []core.EditPart) (core.EditResult, error) {
	return core.EditLines(id, from, count, was, parts)
}

// GuessVoices says whose voice each part of an edit sounds like.
func (Library) GuessVoices(ctx context.Context, id string, from, count int, parts []core.EditPart) ([]core.VoiceGuess, error) {
	return core.GuessVoices(ctx, id, from, count, parts)
}

// SplitByVoice cuts an edited stretch where another voice takes over.
func (Library) SplitByVoice(ctx context.Context, id string, from, count int, parts []core.EditPart) ([]core.EditPart, error) {
	return core.SplitByVoice(ctx, id, from, count, parts)
}

// FindIn is every line of a recording that matches a query.
func (Library) FindIn(id, query string) []core.HitLine { return core.FindIn(id, query) }

// SearchPage shows a preview across recordings and longer pages within one recording.
func (Library) SearchPage(query, id string, offset, lineOffset int) core.SearchResult {
	if id != "" {
		return core.SearchPage(query, []string{id}, 60, 0, 1, lineOffset)
	}
	return core.SearchPage(query, nil, 6, offset, 60, lineOffset)
}

// Search looks through titles, transcripts and notes.
func (Library) Search(query string) core.SearchResult { return core.Search(query, nil, 0) }

// Find is 一句话找回来: recordings from a vague description.
func (Library) Find(ctx context.Context, query string) (core.FindResult, error) {
	return core.Find(ctx, query)
}

// AskRecording answers a question from one recording.
func (Library) AskRecording(ctx context.Context, id, question string, history []core.Turn) (core.Answer, error) {
	return core.AskRecording(ctx, id, question, history)
}

// AskLibrary answers a question from the whole library.
func (Library) AskLibrary(ctx context.Context, question string, history []core.Turn) (core.Answer, error) {
	return core.AskLibrary(ctx, question, history)
}

// MakeInsight runs 发芽, 点评, 拷问 or 润色 on a recording.
func (Library) MakeInsight(ctx context.Context, id, kind string) (core.Insight, error) {
	return core.MakeInsight(ctx, id, kind)
}

// DeleteInsight removes a saved insight.
func (Library) DeleteInsight(id int64) error {
	row, _ := core.DB.Q1("SELECT rec_id FROM insights WHERE id=?", id)
	_, err := core.DB.X("DELETE FROM insights WHERE id=?", id)
	if row != nil {
		recordingChanged(row.S("rec_id"))
	}
	return err
}

// Todos lists to-dos: "open", "done" or "all".
func (Library) Todos(status string) []core.TodoRow { return core.AllTodos(status) }

// SetTodo ticks a to-do off ("done") or opens it again ("open").
func (Library) SetTodo(id int64, status string) error { return core.SetTodo(id, status) }

// PublicLLM is one of the AI services set up, without its key.
type PublicLLM struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	// Title is what it is called, Name what the user called it, if they did.
	Title string `json:"title"`
	Name  string `json:"name"`
	// Mark is the service whose logo it has.
	Mark string `json:"mark"`
	// API is how a custom one is talked to: "anthropic", or "".
	API             string `json:"api"`
	BaseURL         string `json:"base_url"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
	HasKey          bool   `json:"has_key"`
	KeyHint         string `json:"key_hint"`
	// Reach is where recordings' text goes.
	Reach   core.Reach `json:"reach"`
	Consent string     `json:"consent"`
}

// PublicASR are the transcription settings without the key.
type PublicASR struct {
	Consent   string `json:"consent"`
	SystemASR bool   `json:"system_asr"`
	Provider  string `json:"provider"`
	BaseURL   string `json:"base_url"`
	Model     string `json:"model"`
	HasKey    bool   `json:"has_key"`
	KeyHint   string `json:"key_hint"`
	// Local tells whether the audio stays on this Mac.
	Local bool `json:"local"`
	// Reach is where the audio goes.
	Reach core.Reach `json:"reach"`
	// LanguageSupport reports whether this service honors the selected recognition language.
	LanguageSupport core.LanguageSupport `json:"language_support"`
}

// PublicSettings are the settings the page edits.
type PublicSettings struct {
	OwnerName    string   `json:"owner_name"`
	OwnerAliases []string `json:"owner_aliases"`
	Language     string   `json:"language"`
	// Shown is the language picked for the app itself, "" for the system's.
	Shown      string `json:"shown"`
	Appearance string `json:"appearance"`
	// LLMs are the AI services, the default first; LLMUses the ones that
	// notes, answers and insights have of their own, by use; LLMBackup
	// whether the next is asked when one can't answer.
	LLMs      []PublicLLM       `json:"llms"`
	LLMUses   map[string]string `json:"llm_uses"`
	LLMBackup bool              `json:"llm_backup"`
	Privacy   core.ModelPrivacy `json:"privacy"`
	ASR       PublicASR         `json:"asr"`
	// Keys are the saved keys by service, masked.
	Keys               map[string]string `json:"keys"`
	ExportFolder       string            `json:"export_folder"`
	WatchFolders       []string          `json:"watch_folders"`
	Home               string            `json:"home"`
	Inbox              string            `json:"inbox"`
	OpenAtLogin        bool              `json:"open_at_login"`
	Portable           bool              `json:"portable"`
	SecretsUnavailable bool              `json:"secrets_unavailable"`
	VocabAutofix       bool              `json:"vocab_autofix"`
	// ModelHub is where the built-in transcription's models download from:
	// "" (automatic), "huggingface" or "mirror".
	ModelHub string `json:"model_hub"`
	// Agent is what agents may do: "" reads and manages, "read" or "off".
	Agent string `json:"agent"`
}

// SettingsInput is the general settings form.
type SettingsInput struct {
	Changed      []string `json:"changed,omitempty"`
	OwnerName    string   `json:"owner_name"`
	OwnerAliases []string `json:"owner_aliases"`
	Language     string   `json:"language"`
	ExportFolder string   `json:"export_folder"`
	WatchFolders []string `json:"watch_folders"`
}

func publicSettings() PublicSettings {
	s := core.LoadSettings()
	remember(&s)
	keys := map[string]string{}
	for id, k := range s.Keys {
		if k != "" {
			keys[id] = core.MaskKey(k)
		}
	}
	llms := []PublicLLM{}
	for _, v := range s.LLMs {
		mark := v.Provider
		if id := core.GuessURL(v.BaseURL); mark == "custom" && id != "" {
			mark = id
		}
		notice := v.Notice()
		approved := notice.Accepted(v.Consent)
		llms = append(llms, PublicLLM{ID: v.ID, Provider: v.Provider, Title: v.Title(), Name: v.Name, Mark: mark, API: v.API,
			BaseURL: v.BaseURL, Model: v.Model, ReasoningEffort: v.ReasoningEffort, HasKey: v.APIKey != "", KeyHint: core.MaskKey(v.APIKey),
			Reach: notice.Reach, Consent: approved})
	}
	return PublicSettings{OwnerName: s.OwnerName, OwnerAliases: s.OwnerAliases, Language: s.Language, Shown: pickedLanguage(),
		Appearance: string(mygo.Theme.Source()),
		LLMs:       llms, LLMUses: s.LLMUses, LLMBackup: s.LLMBackup,
		Privacy: s.ModelPrivacy(),
		ASR: PublicASR{SystemASR: !s.ASR.DisableSystem, Provider: s.ASR.Provider, BaseURL: s.ASR.BaseURL, Model: s.ASR.Model, HasKey: s.ASR.APIKey != "",
			KeyHint: core.MaskKey(s.ASR.APIKey), Local: core.ASRLocal(s.ASR),
			Consent: s.ASR.Notice().Accepted(s.ASR.Consent), Reach: core.ReachOf(core.ProviderOf(s.ASR.Provider), s.ASR.BaseURL, s.ASR.Model),
			LanguageSupport: core.ASRLanguageSupport(s.ASR, s.Language)},
		Keys: keys, ExportFolder: s.Export.Folder, WatchFolders: s.Watch.Folders, Home: core.Home, Inbox: core.InboxDir(),
		OpenAtLogin: !isPortable() && mygo.App.OpenAtLogin(), Portable: isPortable(), SecretsUnavailable: core.SecretsUnavailable() && core.NeedsAPIKey(s),
		VocabAutofix: s.Autofix(), ModelHub: s.ModelHub, Agent: s.Agent}
}

// Settings are the current settings.
func (Library) Settings() PublicSettings { return publicSettings() }

// SaveSettings saves the general settings form. A new name for the user renames them everywhere.
func (Library) SaveSettings(in SettingsInput) (PublicSettings, error) {
	// A blur or folder picker saves just that field. Older clients sent a
	// complete form without a change list.
	has := func(name string) bool { return in.Changed == nil || slices.Contains(in.Changed, name) }
	var old string
	_, err := core.UpdateSettingsChecked(func(s *core.Settings) error {
		old = s.OwnerName
		if has("export_folder") {
			f := strings.TrimSpace(in.ExportFolder)
			if f != "" && f != s.Export.Folder {
				if _, err := core.PrepareExportFolder(f); err != nil {
					return err
				}
			}
			s.Export.Folder = f
		}
		if has("owner_aliases") {
			s.OwnerAliases = trimmed(in.OwnerAliases)
		}
		if has("language") && in.Language != "" {
			s.Language = core.CanonicalLanguage(in.Language)
		}
		if has("watch_folders") {
			s.Watch.Folders = trimmed(in.WatchFolders)
		}
		return nil
	})
	if err != nil {
		return PublicSettings{}, err
	}
	if n := strings.TrimSpace(in.OwnerName); has("owner_name") && n != "" && n != old {
		if _, err := core.RenamePerson(old, n); err != nil {
			return PublicSettings{}, err
		}
	}
	return publicSettings(), nil
}

func trimmed(xs []string) []string {
	out := []string{}
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// ChooseFolder opens the system's folder dialog; "" when canceled.
func (Library) ChooseFolder(ctx context.Context, title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: title, Directory: true,
		CreateDirectories: true, ButtonLabel: tr("选择")})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// ExportAll writes every finished recording into the export folder.
func (Library) ExportAll(folder string) (int, error) {
	return core.ExportAll(folder)
}

// SaveMarkdown asks where to save a recording as Markdown; "" when canceled.
func (Library) SaveMarkdown(ctx context.Context, id string) (string, error) {
	rec := core.GetRec(id)
	if rec == nil {
		return "", i18n.Error("录音不存在")
	}
	date := ""
	if len(rec.RecordedAt) >= 10 {
		date = rec.RecordedAt[:10] + " "
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: mygo.CallerWindow(ctx), Title: tr("导出 Markdown"),
		DefaultPath: date + core.SafeFilename(rec.Title) + ".md"})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(core.Markdown(id, true)), 0o644)
}

// CopyNotes puts a recording's notes on the clipboard as Markdown, without the
// frontmatter a file keeps, ready to paste into a chat or a document.
func (Library) CopyNotes(id string) error {
	md := core.Markdown(id, false)
	if md == "" {
		return i18n.Error("录音不存在")
	}
	if strings.HasPrefix(md, "---\n") {
		if i := strings.Index(md[4:], "\n---\n"); i >= 0 {
			md = strings.TrimLeft(md[4+i+5:], "\n")
		}
	}
	return mygo.Clipboard.Write(transfer.TextData(md))
}

// Reveal shows a recording's original file in Finder.
func (Library) Reveal(id string) error {
	rec := core.GetRec(id)
	if rec == nil {
		return i18n.Error("录音不存在")
	}
	if fileExists(rec.SourcePath) {
		return mygo.Shell.RevealItem(rec.SourcePath)
	}
	if name := playbackFile(rec); name != "" {
		return mygo.Shell.RevealItem(filepath.Join(core.RecDir(id), name))
	}
	return i18n.Error("找不到原文件")
}

// OpenLibraryFolder shows the library in Finder.
func (Library) OpenLibraryFolder() error { return mygo.Shell.OpenPath(core.Home) }

// OpenFolder shows one of the folders the settings name (the inbox, a folder
// imported from, the Markdown folder) in Finder.
func (Library) OpenFolder(path string) error {
	s := core.LoadSettings()
	known := append([]string{core.InboxDir(), s.Export.Folder}, s.Watch.Folders...)
	for _, k := range known {
		if k != "" && k == path {
			home, _ := os.UserHomeDir()
			if strings.HasPrefix(path, "~/") {
				path = filepath.Join(home, path[2:])
			}
			return mygo.Shell.OpenPath(path)
		}
	}
	return i18n.Error("不是设置中的文件夹")
}

// OpenInbox shows the folder whose new recordings are imported by themselves.
func (Library) OpenInbox() error { return mygo.Shell.OpenPath(core.InboxDir()) }

// SetOpenAtLogin starts the app when the user logs in, so the queue keeps running.
func (Library) SetOpenAtLogin(on bool) error {
	if isPortable() {
		return i18n.Error("绿色版不支持登录时打开")
	}
	if err := mygo.App.SetOpenAtLogin(on); err != nil {
		log.Printf("open at login: %v", err)
		switch runtime.GOOS {
		case "darwin":
			return i18n.Error("设置失败：请从「应用程序」中打开「记得」")
		case "linux":
			return i18n.Error("无法更改登录启动设置，请检查 autostart 文件夹的写入权限")
		default:
			return i18n.Error("无法更改登录启动设置，请检查系统启动项权限")
		}
	}
	return nil
}

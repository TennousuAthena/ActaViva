//go:build harmony || mobile

package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

type task struct {
	core.TodoRow
	Owners []string `json:"owners"`
}

type card struct {
	People       []string     `json:"people"`
	Open         int          `json:"open"`
	Hit          *core.HitRec `json:"hit,omitempty"`
	Kind         string       `json:"kind"`
	Tags         []string     `json:"tags"`
	SilentSample bool         `json:"silent_sample"`
	PCM          bool         `json:"pcm"`
	Audio        bool         `json:"audio"`
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Date         string       `json:"date"`
	Minutes      string       `json:"minutes"`
	Duration     float64      `json:"duration"`
	Folder       string       `json:"folder"`
	Summary      string       `json:"summary"`
	// How the processing queue is doing with it, where the client runs one.
	Status      string  `json:"status"`
	Stage       string  `json:"stage"`
	Progress    float64 `json:"progress"`
	Error       string  `json:"error"`
	NotesStatus string  `json:"notesStatus"`
	Local       bool    `json:"local,omitempty"`
	AudioOnly   bool    `json:"audioOnly,omitempty"`
}

func summary(rec *core.Recording) card {
	return card{
		Local: rec.Stages["waveLocal"] != "" && rec.Stage != "notes", PCM: !rec.IsSilentSample() && rec.AudioFile == "audio.wav", Minutes: core.Minutes(rec.Duration), SilentSample: rec.IsSilentSample(),
		Kind: rec.Kind, Tags: append([]string{}, rec.Tags...), Audio: rec.AudioFile != "", ID: rec.ID, Title: rec.Title, Date: rec.RecordedAt, Duration: rec.Duration, Folder: rec.Folder,
		Summary: core.UnquoteMeIn(rec.Summary), People: core.Names(rec), Status: rec.Status, Stage: rec.Stage, Progress: rec.Progress, Error: rec.Error, NotesStatus: rec.NotesStatus, AudioOnly: rec.Stages["transcribe"] == "skipped",
	}
}

func library(r request) core.F {
	records := []card{}
	var samples []string
	var audio []string
	total := 0
	matches := map[string]*core.HitRec{}
	order := map[string]int{}
	all := core.AllRecs("ORDER BY recorded_at DESC, rowid DESC")
	tasks := []task{}
	open := map[string]int{}
	mine := 0
	owner := core.LoadSettings().OwnerName
	for _, td := range core.AllTodos("all") {
		names := core.TodoOwners(td.Owner)
		tasks = append(tasks, task{td, names})
		if td.Status == "open" {
			open[td.RecID]++
			if slices.Contains(names, owner) {
				mine++
			}
		}
	}
	query := strings.TrimSpace(r.Value)
	if query != "" {
		for i, h := range core.SearchPage(query, nil, 6, 0, max(1, len(all)), 0).Recordings {
			matches[h.ID] = &h
			order[h.ID] = i + 1
		}
	}
	for _, rec := range all {
		total++
		if len(samples) < 3 && rec.Status == "ready" && rec.Title != "" && rec.Stages["transcribe"] != "skipped" {
			samples = append(samples, rec.Title)
		}
		if waitingForASR(rec) {
			audio = append(audio, rec.ID)
		}
		if query != "" && matches[rec.ID] == nil && !strings.Contains(strings.ToLower(rec.Title), strings.ToLower(query)) {
			continue
		}
		item := summary(rec)
		item.Open = open[rec.ID]
		item.Hit = matches[rec.ID]
		records = append(records, item)
	}
	if query != "" {
		// Keep the core's relevance order. Include title-only matches first.
		slices.SortStableFunc(records, func(a, b card) int { return order[a.ID] - order[b.ID] })
	}
	folders := append([]core.FolderInfo{}, core.Folders()...)
	return core.F{
		"people":  append([]core.Person{}, core.PeopleList()...),
		"silence": core.F{"after": core.SilenceAfter.Seconds(), "countdown": core.SilenceCountdown.Seconds(), "level": core.SpeechLevel},
		"kinds":   core.KindInfos(),
		"tags":    append([]core.TagInfo{}, core.TagInfos()...),
		"records": records, "samples": samples, "audioOnly": audio, "total": total,
		"folders": folders,
		"todos":   tasks, "mine": mine,
		"config":  config(),
		"pending": core.PendingLive(""),
	}
}

func detail(rec *core.Recording) core.F {
	tasks := []task{}
	for _, td := range core.TodosOf(rec.ID) {
		tasks = append(tasks, task{td, core.TodoOwners(td.Owner)})
	}
	conclusions, questions := core.NoteHeadings(core.BaseKind(rec.Kind))
	path := ""
	if rec.AudioFile != "" {
		path = filepath.Join(core.RecDir(rec.ID), filepath.Base(rec.AudioFile))
	}
	return core.F{
		"item": summary(rec), "todos": tasks, "conclusions": conclusions, "questions": questions,
		"stale":         rec.Notes != nil && rec.EditedAt > rec.NotesAt,
		"interruptions": core.RecordingInterruptions(rec.ID),
		"gapNotice":     core.ASRGapNotice(rec.ID),
		"audio":         path,
		"lines":         append([]core.Line{}, core.GetLines(rec.ID)...),
		"notes":         rec.Notes,
		"insights":      append([]core.Insight{}, core.InsightsOf(rec.ID)...),
		"topics":        core.SavedLiveOutline(rec.ID),
		"preview":       core.PartialLiveTurns(rec.ID),
		"undo":          core.LastEdit(rec.ID) > 0,
		"speakers":      rec.Speakers,
	}
}

// Run answers one request against the open library.
func Run(ctx context.Context, method string, r Request) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	switch method {
	case "guide":
		if r.Enabled || core.FreshLibrary() {
			if err := core.BeginGuide(); err != nil {
				return nil, err
			}
		}
		return core.F{"show": core.LoadSettings().Guide == "new", "sample": core.SampleID()}, nil
	case "addSample":
		return core.AddSample(ctx)
	case "endGuide":
		return true, core.EndGuide()
	case "project":
		return core.Project(), nil
	case "updateChecks":
		return core.F{"enabled": core.UpdateChecks().Enabled, "answered": core.UpdateChecks().Answered, "ask": core.FreshLibrary()}, nil
	case "setUpdateChecks":
		return true, core.SetUpdateChecks(r.Enabled)
	case "autoCheckUpdate":
		if !core.UpdateChecks().Enabled {
			return core.UpdateResult{}, nil
		}
		fallthrough
	case "checkUpdate":
		return core.CheckUpdate(ctx)
	case "liveTurn":
		return liveTurn(ctx, r)
	case "nameLive":
		if !slices.Contains(core.PendingLive(""), r.Value) {
			return nil, os.ErrInvalid
		}
		return true, core.NameLive(r.Value, strings.TrimSpace(r.Was))
	case "liveMap":
		if len(r.Turns) == 0 {
			return nil, os.ErrInvalid
		}
		result, err := core.RefineLiveMap(ctx, r.Model, r.Turns)
		if err != nil {
			return nil, err
		}
		return core.MergeLiveWindow(r.Topics, result, r.Turns[0].Index), nil
	case "person":
		return core.PersonInfo(r.Value)
	case "people":
		return people(), nil
	case "forgetVoice", "restoreVoice", "ignorePair", "mergePeople", "mergePerson":
		return changePeople(method, r)
	case "voiceList", "voiceAdd", "voiceDelete":
		return voiceAction(method, r)
	case "tinyPacks", "tinyDownload", "tinyDelete":
		if core.NewTiny == nil {
			return nil, os.ErrInvalid
		}
		settings := core.LoadSettings()
		if method == "tinyPacks" {
			return core.TinyPacks(settings.Language, r.Locale), nil
		}
		if method == "tinyDelete" {
			return true, core.DeleteTinyPack(r.Value)
		}
		err := core.DownloadTinyPack(ctx, r.Value, settings.ModelHub, r.report)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if core.IsTinyDataError(err) {
				return nil, i18n.Error("语言包校验失败，请重新下载")
			}
			return nil, i18n.Error("下载失败")
		}
		return true, nil
	case "network":
		if !core.WaveQueue {
			return nil, os.ErrInvalid
		}
		core.WaveNetwork(r.Enabled)
		return true, nil
	case "grantWork":
		return true, core.WaveGrant(r.ID, r.Value, r.Was, r.Enabled)
	case "jobPlan":
		return core.WavePlan(), nil
	case "pendingWork":
		return len(core.AllRecs("WHERE status IN ('queued','processing')")), nil
	case "open":
		return library(r), nil
	case "processAudio":
		return processAudio(ctx, r)
	case "importWords", "pasteWords":
		return core.ImportVocab(r.Value, r.Enabled)
	case "modelHints":
		return modelHints(r), nil
	case "keyHint":
		return strings.Join(otherProviders(r.LLM), " · "), nil
	case "modelNotice":
		return draftNotice(r), nil
	case "find":
		if !core.RouteFor(core.UseAsk).Ready() {
			return nil, i18n.Error("未设置大模型")
		}
		if r.Was != "" && r.Was != config()["ask"].(service).Consent {
			return nil, i18n.Error("设置已变化，请重试")
		}
		result, err := core.Find(ctx, r.Value)
		if err != nil {
			return nil, err
		}
		type found struct {
			core.Recalled
			SilentSample bool `json:"silent_sample"`
		}
		items := []found{}
		for _, item := range result.Recordings {
			if rec := core.GetRec(item.ID); rec != nil {
				items = append(items, found{item, rec.IsSilentSample()})
			}
		}
		return core.F{"recordings": items, "keywords": result.Keywords}, nil
	case "askLibrary":
		if r.Was != "" && r.Was != config()["ask"].(service).Consent {
			return nil, i18n.Error("设置已变化，请重试")
		}
		// A missing recording ID must never broaden a single-recording question.
		if !core.RouteFor(core.UseAsk).Ready() {
			return nil, i18n.Error("未设置大模型")
		}
		return core.AskLibrary(ctx, r.Value, r.History)
	case "modelHub", "tinySelect", "llmLocal", "recordingLanguage", "llmMove", "llmSave", "llmTest", "llmList", "llmDrop", "llmDefault", "llmUse", "llmBackup", "asrSave", "asrTest", "asrList":
		return modelAction(ctx, method, r)
	case "settings":
		return saveConfig(r)
	case "config":
		return config(), nil
	case "restoreLibrary":
		return restoreLibrary(ctx, r)
	case "restoreFolder":
		return true, core.RestoreFolder(r.Gone)
	case "moveFolder":
		return core.MoveFolder(r.Folder, r.Value)
	case "addRecords":
		return true, core.MoveToFolder(r.Values, r.Folder)
	case "renameFolder":
		return core.RenameFolder(r.Folder, r.Value)
	case "deleteFolder":
		return core.DeleteFolder(r.Folder)
	case "heardOwners":
		conflicts := map[string][]string{}
		for _, h := range r.Values {
			if owners := core.HeardOwners(h, r.Value); len(owners) > 0 {
				conflicts[h] = owners
			}
		}
		return conflicts, nil
	case "words", "forgetHeard", "addWord", "updateWord", "applyWord", "dropWord", "restoreWord", "undoWords", "addTag", "tagColor", "moveKind", "kindLook", "autofix", "owner", "addKind", "updateKind", "dropKind", "renameTag", "dropTag":
		return preferences(method, r)
	case "addMedia":
		return addMedia(ctx, r)
	case "newFolder":
		return core.NewFolder(r.Folder, r.Value)
	case "todo":
		return true, core.SetTodo(int64(r.Index), r.Value)
	case "start":
		if !r.Mic && !r.System {
			return nil, os.ErrInvalid
		}
		return core.NewLive(core.LiveMeta{PCM16: true, Microphone: r.Mic, System: r.System, Folder: r.Folder})
	case "finish":
		for _, dir := range core.PendingLive("") {
			if dir == r.Value {
				return finishMeeting(ctx, dir, r)
			}
		}
		return nil, core.ErrSilent
	case "importPicked":
		name := filepath.Base(r.Value)
		id, err := core.ExistingImport(name, strings.EqualFold(filepath.Ext(name), ".json"))
		known := id != ""
		if !known && err == nil {
			id, err = importFile(r)
		}
		return core.F{"id": id, "known": known}, err
	case "import":
		return importFile(r)
	}
	rec := core.GetRec(r.ID)
	if rec == nil {
		return nil, i18n.Error("录音不存在")
	}
	if (rec.Status == "processing" || rec.Status == "queued") && slices.Contains([]string{"edit", "editNote", "undo", "speaker", "enroll", "correct", "renameSpeaker", "correctLibrary", "correctSelected"}, method) {
		return nil, i18n.Error("正在处理，完成后可修改原文")
	}
	switch method {
	case "speaker", "enroll":
		return changeSpeaker(method, r, rec)
	case "copyNotes":
		md := core.Markdown(rec.ID, false)
		if strings.HasPrefix(md, "---\n") {
			if _, body, ok := strings.Cut(md[4:], "\n---\n"); ok {
				md = strings.TrimLeft(body, "\n")
			}
		}
		return md, nil
	case "classify":
		if r.Value != "auto" && core.KindName(r.Value) == "" {
			return nil, i18n.Error("未知的场景")
		}
		if _, err := core.SetTags(rec.ID, r.Values); err != nil {
			return nil, err
		}
		return true, core.UpdateRec(rec.ID, core.F{"kind": r.Value})
	case "detail":
		return detail(rec), nil
	case "moreHits":
		return core.SearchPage(r.Value, []string{r.ID}, 60, 0, 1, max(0, r.Index)), nil
	case "findIn":
		return append([]core.HitLine{}, core.FindIn(r.ID, r.Value)...), nil
	case "renameSpeaker":
		if !slices.ContainsFunc(core.GetLines(rec.ID), func(l core.Line) bool { return l.Speaker == r.Index && r.Index >= 0 }) {
			return nil, os.ErrInvalid
		}
		return core.RenameSpeaker(rec.ID, r.Index, r.Value)
	case "correctLibrary", "correctSelected":
		lines := core.GetLines(rec.ID)
		if r.Index < 0 || r.Index >= len(lines) || !strings.Contains(lines[r.Index].Text, r.Was) {
			return nil, i18n.Error("原文已变化，请重试")
		}
		if method == "correctLibrary" {
			return core.CorrectLibrary(r.Was, r.Value, r.Enabled)
		}
		result, err := core.Correct(rec.ID, r.Was, r.Value, r.Enabled)
		return core.ApplyResult{Lines: result.Lines, Recordings: 1, Corrections: []int64{result.ID}}, err
	case "correct":
		return core.Correct(rec.ID, r.Was, r.Value, true)
	case "export":
		return core.Markdown(rec.ID, true), nil
	case "move":
		return true, core.MoveToFolder([]string{rec.ID}, r.Folder)
	case "rename":
		if strings.TrimSpace(r.Value) == "" {
			return nil, os.ErrInvalid
		}
		return true, core.UpdateRec(r.ID, core.F{"title": strings.TrimSpace(r.Value), "title_locked": 1})
	case "delete":
		return true, core.DeleteRec(rec.ID)
	case "editNote":
		return true, core.EditNote(r.ID, r.Note, r.Index, r.Was, r.Value)
	case "edit":
		lines := core.GetLines(rec.ID)
		if r.Index < 0 || r.Index >= len(lines) || lines[r.Index].Text != r.Was {
			return nil, i18n.Error("原文已变化，请重试")
		}
		parts := r.Parts
		if len(parts) == 0 {
			for _, s := range strings.Split(r.Value, "\n") {
				if v := strings.TrimSpace(s); v != "" {
					parts = append(parts, core.EditPart{Speaker: lines[r.Index].Speaker, Text: v})
				}
			}
		}
		if len(parts) == 0 || slices.ContainsFunc(parts, func(p core.EditPart) bool { return strings.TrimSpace(p.Text) == "" }) {
			return nil, i18n.Error("原文不能为空")
		}
		return core.EditLines(rec.ID, r.Index, 1, r.Was, parts)
	case "undo":
		return core.UndoLast(rec.ID)
	case "requeue":
		if rec.IsSilentSample() && r.Value != "notes" && r.Value != "index" {
			return nil, core.ErrSilentSample
		}
		if core.WaveQueue {
			c := config()
			local := c["tinyReady"].(bool) && r.ASR.Provider == "builtin" && r.ASR.Model == core.TinyModel
			if !local && r.Value == "transcribe" && (r.ASR.Consent == "" || r.ASR.Consent != c["asr"].(service).Consent) {
				return nil, i18n.Error("请确认录音的发送范围")
			}
			llm := c["llm"].(service)
			if r.LLM.Consent != llm.Consent || r.LLM.Destinations != llm.Destinations {
				return nil, i18n.Error("设置已变化，请重试")
			}
		}
		return true, core.Requeue(rec.ID, r.Value)
	case "transcribe", "lines":
		if rec.IsSilentSample() {
			return nil, core.ErrSilentSample
		}
		if method == "transcribe" {
			if !r.Enabled && len(core.GetLines(rec.ID)) != 0 {
				return nil, i18n.Error("原文已变化，请重试")
			}
			return transcribe(ctx, rec, r)
		}
		if len(core.GetLines(rec.ID)) != 0 {
			return nil, i18n.Error("原文已变化，请重试")
		}
		lines := validLines(r.Lines, rec.Duration)
		if len(lines) == 0 {
			return nil, i18n.Error("录音中未识别到语音")
		}
		if err := saveFirstLines(rec.ID, lines); err != nil {
			return nil, err
		}
		return true, core.SaveASRGaps(rec.ID, nil)
	case "insight":
		if core.WaveQueue {
			target := config()["insight"].(service)
			if target.Consent == "" || r.LLM.Consent != target.Consent || r.LLM.Destinations != target.Destinations {
				return nil, i18n.Error("设置已变化，请重试")
			}
		}
		if !core.RouteFor(core.UseInsight).Ready() {
			return nil, i18n.Error("未设置大模型")
		}
		return core.MakeInsight(ctx, r.ID, r.Value)
	case "dropInsight":
		_, err := core.DB.X("DELETE FROM insights WHERE rec_id=? AND id=?", r.ID, r.Index)
		return true, err
	case "notes":
		if !core.RouteFor(core.UseNotes).Ready() {
			return nil, i18n.Error("未设置大模型")
		}
		n, err := core.GenerateNotes(ctx, r.ID, r.report)
		if err == nil {
			err = core.ApplyNotes(r.ID, n)
		}
		if err == nil {
			err = core.IndexNotes(r.ID)
		}
		if err == nil {
			err = core.SyncTodos(r.ID)
		}
		return true, err
	case "ask":
		if r.Was != "" && r.Was != config()["ask"].(service).Consent {
			return nil, i18n.Error("设置已变化，请重试")
		}
		if !core.RouteFor(core.UseAsk).Ready() {
			return nil, i18n.Error("未设置大模型")
		}
		a, err := core.AskRecording(ctx, r.ID, r.Value, r.History)
		return a, err
	}
	return nil, errors.New("Unsupported operation")
}

func validLines(in []core.Line, duration float64) []core.Line {
	out := []core.Line{}
	var previous float64
	for _, line := range in {
		line.Text = strings.TrimSpace(line.Text)
		if line.Text == "" {
			continue
		}
		line.Idx = len(out)
		line.Start = min(duration, max(previous, line.Start))
		line.End = min(duration, max(line.Start, line.End))
		previous = line.Start
		out = append(out, line)
	}
	return out
}

func importFile(r request) (string, error) {
	name := filepath.Base(r.Value)
	title := strings.TrimSuffix(name, filepath.Ext(name))
	if title == "" || name == "." || name == ".." {
		return "", i18n.Error("无法读取此文件")
	}
	if !strings.EqualFold(filepath.Ext(name), ".json") {
		return core.ImportWave(filepath.Join(core.Home, "incoming.wav"), title, r.Folder)
	}
	// The file picker grants access to this JSON only. Never follow its source_file.
	var doc struct {
		Segments []struct {
			Start, End float64
			Speaker    *int
			Text       string
		}
		Speakers map[string]string
	}
	path := filepath.Join(core.Home, "incoming.json")
	st, err := os.Stat(path)
	if err != nil || st.Size() > 32<<20 {
		return "", i18n.Error("无法读取此文件")
	}
	buf, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if err = json.Unmarshal(buf, &doc); err != nil {
		return "", i18n.Error("转写文件格式无效：%v", err)
	}
	var duration float64
	var lines []core.Line
	for _, s := range doc.Segments {
		sp := -1
		if s.Speaker != nil {
			sp = *s.Speaker
		}
		duration = max(duration, s.End, s.Start)
		lines = append(lines, core.Line{Start: s.Start, End: s.End, Speaker: sp, Text: s.Text})
	}
	lines = validLines(lines, duration)
	if len(lines) == 0 {
		return "", i18n.Error("转写文件不含有效文字")
	}
	id := core.NewID()
	dir := core.RecDir(id)
	if err = os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, "transcript.json")
	if err = os.WriteFile(dest, buf, 0600); err == nil {
		_, err = core.ImportLines(core.F{"id": id, "title": title, "kind": "auto", "status": "ready", "duration": duration, "recorded_at": core.NowISO(), "folder": r.Folder, "source_name": name, "source_path": dest, "speakers": doc.Speakers}, lines)
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return id, nil
}

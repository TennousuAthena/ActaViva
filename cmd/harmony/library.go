//go:build harmony

package main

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
}

func summary(rec *core.Recording) card {
	return card{PCM: !rec.IsSilentSample() && rec.AudioFile == "audio.wav", Minutes: core.Minutes(rec.Duration), Kind: rec.Kind, Tags: append([]string{}, rec.Tags...), SilentSample: rec.IsSilentSample(), Audio: rec.AudioFile != "", ID: rec.ID, Title: rec.Title, Date: rec.RecordedAt, Duration: rec.Duration, Folder: rec.Folder, Summary: core.UnquoteMeIn(rec.Summary), People: core.Names(rec)}
}

func library(r request) core.F {
	records := []card{}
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
		"records": records,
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
		"audio":    path,
		"lines":    append([]core.Line{}, core.GetLines(rec.ID)...),
		"notes":    rec.Notes,
		"insights": append([]core.Insight{}, core.InsightsOf(rec.ID)...),
		"topics":   core.SavedLiveOutline(rec.ID),
		"stale":    rec.Notes != nil && rec.EditedAt > rec.NotesAt,
		"undo":     core.LastEdit(rec.ID) > 0,
		"speakers": rec.Speakers,
	}
}

func run(method string, r request) (any, error) {
	if method == "exportLibrary" {
		return exportLibrary(r)
	}
	if method == "agentListen" {
		return localAgent(context.Background(), method, r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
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
	case "mergePerson":
		// Local preview samples have a single owner. Do not silently discard
		// or reassign one when merging a participant into another person.
		bank, err := voiceSamples()
		if err != nil {
			return nil, err
		}
		from, into := false, false
		for _, p := range core.PeopleList() {
			if p.Name == r.Was && !p.Me {
				from = true
			}
			if p.Name == r.Value {
				into = true
			}
		}
		if !from || !into || slices.ContainsFunc(bank, func(v core.LiveVoice) bool { return v.Name == r.Was }) {
			return nil, i18n.Error("请选择其他人")
		}
		if _, err = core.MergePeople(r.Was, r.Value); err != nil {
			return nil, err
		}
		return voiceAction("voiceList", request{})
	case "voiceList", "voiceAdd", "voiceDelete":
		return voiceAction(method, r)
	case "open":
		return library(r), nil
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
		return core.Find(ctx, r.Value)
	case "askLibrary":
		// A missing recording ID must never broaden a single-recording question.
		if !core.RouteFor(core.UseAsk).Ready() {
			return nil, i18n.Error("未设置大模型")
		}
		return core.AskLibrary(ctx, r.Value, r.History)
	case "recordingLanguage", "llmLocal", "llmMove", "llmSave", "llmTest", "llmList", "llmDrop", "llmDefault", "llmUse", "llmBackup", "asrSave", "asrTest", "asrList":
		return modelAction(ctx, method, r)
	case "settings":
		return saveConfig(r)
	case "config":
		return config(), nil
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
	case "pasteWords":
		return core.ImportVocab(r.Value, r.Enabled)
	case "kindLook", "tagColor", "forgetHeard", "restoreWord", "undoWords", "moveKind", "words", "addWord", "applyWord", "dropWord", "autofix", "owner", "addKind", "updateKind", "dropKind", "renameTag", "dropTag":
		return preferences(method, r)
	case "agentSet", "agentInfo", "agentCopy", "agentRotate":
		return localAgent(ctx, method, r)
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
	switch method {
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
	case "copyNotes":
		md := core.Markdown(rec.ID, false)
		if strings.HasPrefix(md, "---\n") {
			if _, body, found := strings.Cut(md, "\n---\n"); found {
				md = strings.TrimLeft(body, "\n")
			}
		}
		return md, nil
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
	case "transcribe", "lines":
		if rec.IsSilentSample() {
			return nil, core.ErrSilentSample
		}
		if len(core.GetLines(rec.ID)) != 0 {
			return nil, i18n.Error("原文已变化，请重试")
		}
		if method == "transcribe" {
			return transcribe(ctx, rec, r.CanFallback)
		}
		lines := validLines(r.Lines, rec.Duration)
		if len(lines) == 0 {
			return nil, i18n.Error("录音中未识别到语音")
		}
		return true, saveLines(rec.ID, lines)
	case "insight":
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
		n, err := core.GenerateNotes(ctx, r.ID, func(float64) {})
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

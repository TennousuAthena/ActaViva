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

type card struct {
	Kind     string   `json:"kind"`
	Tags     []string `json:"tags"`
	Audio    bool     `json:"audio"`
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Date     string   `json:"date"`
	Duration float64  `json:"duration"`
	Folder   string   `json:"folder"`
	Summary  string   `json:"summary"`
}

func summary(rec *core.Recording) card {
	return card{rec.Kind, append([]string{}, rec.Tags...), rec.AudioFile == "audio.wav", rec.ID, rec.Title, rec.RecordedAt, rec.Duration, rec.Folder, rec.Summary}
}

func library(r request) core.F {
	records := []card{}
	matches := map[string]bool{}
	query := strings.TrimSpace(r.Value)
	if query != "" {
		for _, h := range core.Search(query, nil, 2).Recordings {
			matches[h.ID] = true
		}
	}
	for _, rec := range core.AllRecs("ORDER BY recorded_at DESC, rowid DESC") {
		if query != "" && !matches[rec.ID] && !strings.Contains(strings.ToLower(rec.Title), strings.ToLower(query)) {
			continue
		}
		records = append(records, summary(rec))
	}
	folders := append([]core.FolderInfo{}, core.Folders()...)
	return core.F{
		"kinds":   core.KindInfos(),
		"tags":    append([]core.TagInfo{}, core.TagInfos()...),
		"records": records,
		"folders": folders,
		"todos":   core.AllTodos("all"),
		"config":  config(),
		"pending": core.PendingLive(""),
	}
}

func detail(rec *core.Recording) core.F {
	path := ""
	if rec.AudioFile != "" {
		path = filepath.Join(core.RecDir(rec.ID), filepath.Base(rec.AudioFile))
	}
	return core.F{
		"item":     summary(rec),
		"audio":    path,
		"lines":    append([]core.Line{}, core.GetLines(rec.ID)...),
		"notes":    rec.Notes,
		"insights": append([]core.Insight{}, core.InsightsOf(rec.ID)...),
		"topics":   core.SavedLiveOutline(rec.ID),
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
	case "project":
		return core.Project(), nil
	case "updateChecks":
		return core.F{"enabled": core.UpdateChecks().Enabled, "ask": core.FreshLibrary()}, nil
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
	case "liveMap":
		return core.RefineLiveMap(ctx, r.Model, r.Turns)
	case "voiceList", "voiceAdd", "voiceDelete":
		return voiceAction(method, r)
	case "open":
		return library(r), nil
	case "modelNotice":
		return draftNotice(r), nil
	case "askLibrary":
		// A missing recording ID must never broaden a single-recording question.
		if !core.RouteFor(core.UseAsk).Ready() {
			return nil, i18n.Error("未设置大模型")
		}
		return core.AskLibrary(ctx, r.Value, r.History)
	case "llmLocal", "llmMove", "llmSave", "llmTest", "llmList", "llmDrop", "llmDefault", "llmUse", "llmBackup", "asrSave", "asrTest", "asrList":
		return modelAction(ctx, method, r)
	case "settings":
		return saveConfig(r)
	case "config":
		return config(), nil
	case "renameFolder":
		return core.RenameFolder(r.Folder, r.Value)
	case "deleteFolder":
		return core.DeleteFolder(r.Folder)
	case "words", "addWord", "applyWord", "dropWord", "autofix", "owner", "addKind", "updateKind", "dropKind", "renameTag", "dropTag":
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

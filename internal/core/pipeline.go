package core

// The processing queue: media stages on one goroutine, AI stages on two.
//
//	prepare → transcribe → diarize → identify → merge   (ffmpeg, oMLX Qwen3-ASR, Core ML, voiceprints)
//	notes → index                                        (the AI service, search index, export)
//
// The media stages run the machine-wide mlx-audio-transcription skill scripts,
// so every agent on this Mac gets the same transcripts.

import (
	"actaviva/internal/i18n"
	"bufio"
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"golang.org/x/text/unicode/norm"
)

// Stages in order, and their names.
var Stages = []string{"prepare", "transcribe", "diarize", "identify", "merge", "notes", "index"}

var StageLabel = map[string]string{"prepare": "准备音频", "transcribe": "转写", "diarize": "区分说话人",
	"identify": "识别说话人", "merge": "整理原文", "notes": "生成纪要", "index": "建立索引"}

var mediaStage = map[string]bool{"prepare": true, "transcribe": true, "diarize": true, "identify": true, "merge": true}

// StageName is a stage's name in the language the app shows.
func StageName(st string) string {
	if StageLabel[st] == "" {
		return ""
	}
	return tr(StageLabel[st])
}

func finished(state string) bool { return state == "done" || state == "skipped" || state == "imported" }

// OnReady, when set, hears about each recording that finished processing.
var OnReady func(rec *Recording)

type stageError struct{ msg string }

func (e *stageError) Error() string { return e.msg }

// waiting means the stage can't run yet (oMLX is closed): keep the recording queued.
type waiting struct{ msg string }

func (e *waiting) Error() string { return e.msg }

func logf(format string, a ...any) { log.Printf(format, a...) }

// NextStage is the first stage not yet finished, or "".
func NextStage(rec *Recording) string {
	for _, s := range Stages {
		if !finished(rec.Stages[s]) {
			return s
		}
	}
	return ""
}

func workDir(id string) string {
	d := filepath.Join(RecDir(id), "work")
	_ = os.MkdirAll(d, 0o755)
	return d
}

// run starts a command, streams its stderr lines to onLine and returns its
// stdout. env adds variables, such as a key that mustn't show in the arguments.
func run(ctx context.Context, name string, argv []string, onLine func(string), stdoutPath string, env ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, argv...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout bytes.Buffer
	if stdoutPath != "" {
		f, err := os.Create(stdoutPath)
		if err != nil {
			return "", err
		}
		defer f.Close()
		cmd.Stdout = f
	} else {
		cmd.Stdout = &stdout
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", i18n.Error("运行 %s 失败：%v", name, err)
	}
	tail := []string{}
	sc := bufio.NewScanner(stderr)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		tail = append(tail, line)
		if len(tail) > 30 {
			tail = tail[1:]
		}
		if onLine != nil {
			onLine(line)
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if len(tail) > 8 {
			tail = tail[len(tail)-8:]
		}
		msg := strings.Join(tail, "\n")
		if msg == "" {
			msg = err.Error()
		}
		return "", &stageError{msg}
	}
	return stdout.String(), nil
}

// MARK: - Finding moved files

var searchRoots = []string{"Downloads", "Documents", "Desktop", "Movies", "Music"}

// Locate finds a moved source file by its name: Spotlight first, then the usual folders.
func Locate(name string) string {
	if name == "" {
		return ""
	}
	want := norm.NFC.String(name)
	hits := []string{}
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if out, err := exec.Command("mdfind", "-name", stem).Output(); err == nil {
		for _, p := range strings.Split(string(out), "\n") {
			if p != "" && norm.NFC.String(filepath.Base(p)) == want {
				hits = append(hits, p)
			}
		}
	}
	if len(hits) == 0 {
		home, _ := os.UserHomeDir()
		for _, root := range searchRoots {
			base := filepath.Join(home, root)
			for _, depth := range []string{"*", "*/*", "*/*/*", "*/*/*/*"} {
				m, _ := filepath.Glob(filepath.Join(base, depth, name))
				hits = append(hits, m...)
			}
			if len(hits) > 0 {
				break
			}
		}
	}
	kept := []string{}
	for _, p := range hits {
		if st, err := os.Stat(p); err == nil && !st.IsDir() && !strings.HasPrefix(p, Home+string(os.PathSeparator)) {
			kept = append(kept, p)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		a, _ := os.Stat(kept[i])
		b, _ := os.Stat(kept[j])
		return a.ModTime().After(b.ModTime())
	})
	if len(kept) == 0 {
		return ""
	}
	return kept[0]
}

func needsASR(rec *Recording) bool {
	s := rec.Stages["transcribe"]
	return s != "imported" && s != "done"
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// A transcript can have a source document but no source audio. This also
// covers imports queued by earlier versions that have not run prepare yet.
func transcriptOnly(rec *Recording) bool {
	return rec.Stages["transcribe"] == "imported" && (rec.SourcePath == "" || strings.EqualFold(filepath.Ext(rec.SourcePath), ".json"))
}

// MARK: - Stages

func stagePrepare(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if transcriptOnly(rec) {
		return "skipped", nil
	}
	src := rec.SourcePath
	if !isFile(src) {
		found := Locate(rec.SourceName)
		if found == "" && src != "" {
			found = Locate(filepath.Base(src))
		}
		if found != "" {
			src = found
			_ = UpdateRec(rec.ID, F{"source_path": found})
			logf("%s: found the moved source at %s", rec.ID, found)
		}
	}
	if !isFile(src) {
		if needsASR(rec) {
			return "", i18n.Error("找不到原文件：%s", rec.SourcePath)
		}
		return "skipped", nil
	}
	if err := os.MkdirAll(RecDir(rec.ID), 0o755); err != nil {
		return "", err
	}
	fields := F{}
	if d := ProbeDuration(src); d > 0 {
		fields["duration"] = d
	}
	if rec.RecordedAt == "" || strings.Contains(rec.RecordedAt, "T00:00:00") {
		name := rec.SourceName
		if name == "" {
			name = filepath.Base(src)
		}
		if when := GuessRecordedAt(name, src, ""); !strings.Contains(when, "T00:00:00") {
			fields["recorded_at"] = when
		}
	}
	audio := filepath.Join(RecDir(rec.ID), "audio.m4a")
	if !isFile(audio) {
		progress(0.1)
		if err := toM4A(ctx, src, audio, 64); err != nil {
			return "", err
		}
	}
	fields["audio_file"] = "audio.m4a"
	if needsASR(rec) || !finished(rec.Stages["diarize"]) {
		wav := filepath.Join(workDir(rec.ID), "audio16k.wav")
		if !isFile(wav) {
			progress(0.6)
			if err := toWAV(ctx, src, wav, 16000, 0, 0); err != nil {
				return "", err
			}
		}
	}
	return "done", UpdateRec(rec.ID, fields)
}

// wav16k is the recording's 16 kHz mono WAV, which the media stages read.
// The index stage clears it when a recording is done, so a recording sent
// back to transcription or 认人 gets it made again: from its source while
// that is still there, as the prepare stage made it, else from the
// library's audio.m4a.
func wav16k(ctx context.Context, rec *Recording) (string, error) {
	wav := filepath.Join(workDir(rec.ID), "audio16k.wav")
	if isFile(wav) {
		return wav, nil
	}
	src := rec.SourcePath
	if strings.EqualFold(filepath.Ext(src), ".json") || !isFile(src) {
		src = filepath.Join(RecDir(rec.ID), "audio.m4a")
	}
	if !isFile(src) {
		return "", i18n.Error("找不到此录音的音频")
	}
	if err := toWAV(ctx, src, wav, 16000, 0, 0); err != nil {
		return "", err
	}
	return wav, nil
}

const omlxHealth = "http://127.0.0.1:8000/health"

var lastOMLXOpen time.Time
var omlxMu sync.Mutex

// OMLXUp tells whether the shared transcription service answers.
func OMLXUp() bool {
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get(omlxHealth)
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode == 200
}

// ensureOMLX only ever reopens the oMLX app; it never starts a replacement
// service or loads a model itself.
func ensureOMLX(ctx context.Context) error {
	if OMLXUp() {
		return nil
	}
	if runtime.GOOS != "darwin" {
		return i18n.Error("oMLX 未运行，请在设置的模型页面选择可用的转写服务")
	}
	omlxMu.Lock()
	reopen := time.Since(lastOMLXOpen) > 10*time.Minute
	if reopen {
		lastOMLXOpen = time.Now()
	}
	omlxMu.Unlock()
	if reopen {
		if err := exec.CommandContext(ctx, "open", "-g", "-a", "oMLX").Run(); err != nil {
			logf("oMLX: open failed: %v", err)
		} else {
			logf("oMLX is not answering: reopened the app")
			for i := 0; i < 20 && ctx.Err() == nil; i++ {
				sleepCtx(ctx, 3*time.Second)
				if OMLXUp() {
					return nil
				}
			}
		}
	}
	return &waiting{tr("oMLX 未运行，启动后自动继续")}
}

// failedTranscript is an error when every chunk of a transcription failed:
// TranscribeFile lists failed chunks and goes on, as the skill did.
func failedTranscript(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return i18n.Error("转写未产生结果")
	}
	var t struct {
		Segments []struct {
			Text string `json:"text"`
		} `json:"segments"`
		Errors []string `json:"errors"`
	}
	if json.Unmarshal(raw, &t) != nil || len(t.Errors) == 0 {
		return nil
	}
	for _, seg := range t.Segments {
		if strings.TrimSpace(seg.Text) != "" {
			return nil
		}
	}
	msg := t.Errors[0]
	if i := strings.Index(msg, ": "); strings.HasPrefix(msg, "chunk ") && i > 0 {
		msg = msg[i+2:]
	}
	return i18n.Error("转写失败：%s", asrReason(msg))
}

var asrStatus = regexp.MustCompile(`\bHTTP (\d{3}) from`)

// asrReason says why a service didn't transcribe, from what the transcript's
// file has of it, in words for the user where it is one of the usual reasons.
func asrReason(msg string) string {
	if m := asrStatus.FindStringSubmatch(msg); m != nil {
		switch m[1] {
		case "401", "403":
			return tr("API Key 无效")
		case "404":
			return tr("该服务未提供此模型")
		case "429":
			return tr("服务繁忙或额度已用尽")
		}
		code, _ := strconv.Atoi(m[1])
		return tr("请求失败（%d）", code)
	}
	if strings.Contains(msg, "dial tcp") || strings.Contains(msg, "no such host") || strings.Contains(msg, "connection re") {
		return tr("无法连接")
	}
	return msg
}

// "This is a speech recognition test." Synthetic speech rendered with
// eSpeak NG 1.50 (-v en-us -s 145), mono signed 16-bit PCM at 16 kHz.
// No microphone, library recording or speech synthesizer is needed.
//
//go:embed asr-test.wav
var testSpeech []byte

// TestASR transcribes a short spoken clip with the given settings: the whole
// way a recording goes, so a pass means recordings will go through too.
func TestASR(ctx context.Context, a ASRSettings) (float64, string, error) {
	tmp, err := os.MkdirTemp("", "actaviva-asr-")
	if err != nil {
		return 0, "", err
	}
	defer os.RemoveAll(tmp)
	wav := filepath.Join(tmp, "test.wav")
	lang := "English"
	if runtime.GOOS == "darwin" && exec.CommandContext(ctx, "say", "-o", wav, "--data-format=LEI16@16000", "-v", "Tingting", "你好，这是一段转写测试。").Run() == nil { // i18n:off
		lang = "Chinese"
	} else if err := os.WriteFile(wav, testSpeech, 0o600); err != nil {
		return 0, "", i18n.Error("无法生成测试录音")
	}
	start := time.Now()
	if a.Provider == "builtin" {
		err = transcribeBuiltin(ctx, a, wav, lang, tmp, nil)
	} else if err = TranscribeFile(once(ctx), a, wav, lang, tmp, nil); err == nil {
		err = failedTranscript(filepath.Join(tmp, "test.json"))
	}
	if err != nil {
		return 0, "", err
	}
	raw, err := os.ReadFile(filepath.Join(tmp, "test.txt"))
	if err != nil {
		return 0, "", err
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return 0, "", i18n.Error("未识别到文字")
	}
	return time.Since(start).Seconds(), text, nil
}

func stageTranscribe(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if rec.Stages["transcribe"] == "imported" {
		return "imported", nil
	}
	a := LoadSettings().ASR
	if a.Provider == "" {
		return "", i18n.Error("请在设置的模型页面选择转写服务")
	}
	if a.Provider == "omlx" && ProviderOf("omlx").AtDefault(a.BaseURL) {
		if err := ensureOMLX(ctx); err != nil {
			return "", err
		}
	}
	wav, err := wav16k(ctx, rec)
	if err != nil {
		return "", err
	}
	out := filepath.Join(RecDir(rec.ID), "asr")
	_ = os.MkdirAll(out, 0o755)
	lang := rec.Language
	if lang == "" {
		lang = "Chinese"
	}
	if a.Provider == "builtin" {
		if err := transcribeBuiltin(ctx, a, wav, lang, out, progress); err != nil {
			return "", err
		}
		return "done", nil
	}
	if !ASRLocal(a) {
		logf("%s: transcribing with %s (uploads the audio)", rec.ID, ASRName(a))
	}
	err = TranscribeFile(ctx, a, wav, lang, out, func(done, total int) {
		if total > 0 {
			progress(float64(done) / float64(total))
		}
	})
	if err != nil {
		return "", err
	}
	if err := failedTranscript(filepath.Join(out, "audio16k.json")); err != nil {
		return "", err
	}
	return "done", nil
}

func stageDiarize(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if rec.Stages["diarize"] == "imported" {
		return "imported", nil
	}
	if Speech == nil {
		return "skipped", nil
	}
	wav, err := wav16k(ctx, rec)
	if err != nil {
		return "", err
	}
	target := filepath.Join(RecDir(rec.ID), "diarization.json")
	raw, err := Speech.Diarize(ctx, wav, rec.NumSpeakers, progress)
	if err == nil {
		err = os.WriteFile(target, raw, 0o644)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		logf("%s: diarization failed, keeping one voice: %v", rec.ID, err)
		_ = os.Remove(target)
		return "skipped", nil
	}
	return "done", nil
}

// VoiceName is the display name of an enrolled voiceprint.
func VoiceName(stem string) string {
	if n, ok := LoadSettings().VoiceNames[stem]; ok {
		return n
	}
	if r, _ := DB.Q1("SELECT name FROM people WHERE voiceprint=?", stem); r != nil {
		return r.S("name")
	}
	return stem
}

func stageIdentify(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if rec.Stages["identify"] == "imported" {
		return "imported", nil
	}
	diar := filepath.Join(RecDir(rec.ID), "diarization.json")
	if rec.Stages["diarize"] != "done" || !isFile(diar) || len(VoiceIDs()) == 0 {
		return "skipped", nil
	}
	raw, err := os.ReadFile(diar)
	if err != nil {
		return "skipped", nil
	}
	wav, err := wav16k(ctx, rec)
	if err != nil {
		return "", err
	}
	result, err := IdentifySpeakers(ctx, wav, segmentsOf(raw), VoiceprintDir, EmbedSpeaker)
	if err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		logf("%s: voiceprint identification failed: %v", rec.ID, err)
		return "skipped", nil
	}
	speakers := map[string]string{}
	for k, v := range rec.Speakers {
		speakers[k] = v
	}
	for sp, m := range result {
		if m.Name != nil && *m.Name != "" {
			if _, set := speakers[sp]; !set {
				speakers[sp] = VoiceName(*m.Name)
			}
		}
	}
	return "done", UpdateRec(rec.ID, F{"voices": result, "speakers": speakers})
}

func stageMerge(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if rec.Stages["merge"] == "imported" {
		return "imported", nil
	}
	asr := filepath.Join(RecDir(rec.ID), "asr", "audio16k.json")
	diar := filepath.Join(RecDir(rec.ID), "diarization.json")
	raw, err := os.ReadFile(asr)
	if err != nil {
		return "", err
	}
	var t transcriptFile
	if err := json.Unmarshal(raw, &t); err != nil {
		return "", err
	}
	// Every segment, empty ones too: the speaker before carries over them.
	all := make([]Line, 0, len(t.Segments))
	for _, s := range t.Segments {
		sp := -1
		if s.Speaker != nil {
			sp = *s.Speaker
		}
		all = append(all, Line{Start: s.Start, End: s.End, Speaker: sp, Conf: s.SpeakerConf, Text: strings.TrimSpace(s.Text)})
	}
	if rec.Stages["diarize"] == "done" && isFile(diar) {
		if d, err := os.ReadFile(diar); err == nil {
			if segs := segmentsOf(d); len(segs) > 0 {
				all = MergeSpeakers(all, segs)
			}
		}
	}
	lines := []Line{}
	for _, l := range all {
		if l.Text != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return "", i18n.Error("录音中未识别到语音")
	}
	if err := ReplaceLines(rec.ID, lines); err != nil {
		return "", err
	}
	// What was edited before is of a transcript that is gone.
	_, _ = DB.X("UPDATE corrections SET undone=1 WHERE rec_id=?", rec.ID)
	_ = UpdateRec(rec.ID, F{"edited_at": ""})
	if n := AutoFix(rec.ID); n > 0 {
		logf("%s: the word list fixed %d lines", rec.ID, n)
	}
	return "done", nil
}

// ApplyNotes stores new notes and what they say about the recording.
func ApplyNotes(id string, n *Notes) error {
	rec := GetRec(id)
	if rec == nil {
		return nil
	}
	f := F{"notes": n, "notes_status": "final", "notes_model": n.Model, "notes_at": n.At, "summary": n.Summary}
	// The notes name a recording once, while it still has its file's name;
	// rewriting them later keeps the title it has.
	if !rec.TitleLocked && n.Title != "" && (rec.Title == "" || rec.Title == strings.TrimSuffix(rec.SourceName, filepath.Ext(rec.SourceName)) || rec.Notes == nil) {
		f["title"] = n.Title
	}
	if rec.Kind == "auto" && n.Kind != "" {
		f["kind"] = n.Kind
	}
	return UpdateRec(id, f)
}

func stageNotes(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if !RouteFor(UseNotes).Ready() {
		_ = UpdateRec(rec.ID, F{"notes_status": "none"})
		return "skipped", nil
	}
	_ = UpdateRec(rec.ID, F{"notes_status": "running"})
	n, err := GenerateNotes(ctx, rec.ID, progress)
	if err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		_ = UpdateRec(rec.ID, F{"notes_status": "failed", "error": tr("纪要生成失败：%s", err)})
		return "skipped", nil
	}
	return "done", ApplyNotes(rec.ID, n)
}

// IndexNotes rebuilds the search index of a recording's notes.
func IndexNotes(id string) error {
	rec := GetRec(id)
	if rec == nil {
		return nil
	}
	type entry struct {
		field, text string
		t           *float64
	}
	rows := []entry{}
	if n := rec.Notes; n != nil {
		rows = append(rows, entry{"title", n.Title, nil}, entry{"summary", n.Summary, nil})
		for _, t := range n.Topics {
			start := t.Start
			rows = append(rows, entry{"topic", labeled(t.Title, t.Summary), &start})
			for _, p := range t.Points {
				tt := p.T
				if tt == nil {
					tt = &start
				}
				rows = append(rows, entry{"point", p.Text, tt})
			}
		}
		for _, g := range []struct {
			field string
			items []Item
		}{{"conclusion", n.Conclusions}, {"todo", n.Todos}, {"question", n.Questions}} {
			for _, it := range g.items {
				rows = append(rows, entry{g.field, it.Text, it.T})
			}
		}
		for _, t := range n.Terms {
			rows = append(rows, entry{"term", strings.TrimSpace(t.Name + " " + t.Note + " " + strings.Join(t.Heard, " ")), nil})
		}
		if n.Polished != "" {
			rows = append(rows, entry{"polished", n.Polished, nil})
		}
	}
	return DB.Tx(func(tx *sqlite.Tx) error {
		if _, err := tx.Execute("DELETE FROM notes_fts WHERE rec_id=?", id); err != nil {
			return err
		}
		for _, e := range rows {
			if e.text == "" {
				continue
			}
			if _, err := TxX(tx, "INSERT INTO notes_fts(text, py, rec_id, field, t) VALUES(?,?,?,?,?)",
				e.text, PinyinKey(e.text), id, e.field, e.t); err != nil {
				return err
			}
		}
		return nil
	})
}

// SyncTodos keeps the to-do list in step with the notes, keeping what was ticked.
func SyncTodos(id string) error {
	rec := GetRec(id)
	if rec == nil {
		return nil
	}
	items := []Item{}
	if rec.Notes != nil {
		items = rec.Notes.Todos
	}
	return DB.Tx(func(tx *sqlite.Tx) error {
		rows, err := TxQ(tx, "SELECT id, text, t, evidence, status FROM todos WHERE rec_id=?", id)
		if err != nil {
			return err
		}
		// A to-do is the same one when its words are, or, worded anew (a voice
		// named, a word fixed, the notes rewritten), when it cites the same
		// moment and lines: it keeps its row, so a done one stays done.
		byText := map[string]Row{}
		bySpot := map[string][]Row{}
		for _, r := range rows {
			byText[r.S("text")] = r
			k := todoSpot(r.FPtr("t"), r.S("evidence"))
			bySpot[k] = append(bySpot[k], r)
		}
		used := map[int64]bool{}
		match := make([]Row, len(items))
		for i, it := range items {
			if r, ok := byText[it.Text]; ok && !used[r.I("id")] {
				match[i] = r
				used[r.I("id")] = true
			}
		}
		for i, it := range items {
			if match[i] != nil {
				continue
			}
			ev, _ := json.Marshal(nonNilInts(it.Ev))
			for _, r := range bySpot[todoSpot(it.T, string(ev))] {
				if !used[r.I("id")] {
					match[i] = r
					used[r.I("id")] = true
					break
				}
			}
		}
		for i, it := range items {
			ev, _ := json.Marshal(nonNilInts(it.Ev))
			if r := match[i]; r != nil {
				if _, err := TxX(tx, "UPDATE OR IGNORE todos SET text=?, owner=?, due=?, t=?, evidence=? WHERE id=?",
					it.Text, it.Owner, it.Due, it.T, string(ev), r.I("id")); err != nil {
					return err
				}
				continue
			}
			if _, err := TxX(tx, "INSERT INTO todos(rec_id, text, owner, due, t, evidence, created_at) VALUES(?,?,?,?,?,?,?) "+
				"ON CONFLICT(rec_id, text) DO UPDATE SET owner=excluded.owner, due=excluded.due, t=excluded.t, evidence=excluded.evidence",
				id, it.Text, it.Owner, it.Due, it.T, string(ev), NowISO()); err != nil {
				return err
			}
		}
		for _, r := range rows {
			if !used[r.I("id")] && r.S("status") == "open" {
				if _, err := tx.Execute("DELETE FROM todos WHERE id=?", r.I("id")); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// todoSpot is where in a recording a to-do was said: its moment and the lines it cites.
func todoSpot(t *float64, evidence string) string {
	at := "-"
	if t != nil {
		at = strconv.FormatFloat(*t, 'f', 1, 64)
	}
	return at + "|" + evidence
}

func nonNilInts(xs []int) []int {
	if xs == nil {
		return []int{}
	}
	return xs
}

func stageIndex(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if err := IndexNotes(rec.ID); err != nil {
		return "", err
	}
	if err := SyncTodos(rec.ID); err != nil {
		return "", err
	}
	if _, err := WriteFolder(rec.ID); err != nil {
		logf("%s: export failed: %v", rec.ID, err)
	}
	_ = os.RemoveAll(filepath.Join(RecDir(rec.ID), "work"))
	return "done", nil
}

type runner func(context.Context, *Recording, func(float64)) (string, error)

var runners = map[string]runner{"prepare": stagePrepare, "transcribe": stageTranscribe, "diarize": stageDiarize,
	"identify": stageIdentify, "merge": stageMerge, "notes": stageNotes, "index": stageIndex}

// MARK: - Queue

// Pipeline runs the queue in the background.
type Pipeline struct {
	ctx      context.Context
	cancel   context.CancelFunc
	wake     chan struct{}
	mu       sync.Mutex
	retryAt  map[string]time.Time
	lockFile *os.File
	started  bool
	workers  sync.WaitGroup
	// Only for a one-shot CLI run. Record claims before releasing the queue
	// lock so even a job completed before the first progress update counts.
	batch   map[string]bool
	scanErr error
}

// mediaMu keeps the heavy audio work (the queue's media stages, telling
// voices apart in old recordings) to one at a time.
var mediaMu sync.Mutex

// Queue is the library's processing queue.
var Queue = &Pipeline{wake: make(chan struct{}, 8), retryAt: map[string]time.Time{}}

// Start begins processing, unless another program already runs this library's queue.
func (p *Pipeline) Start() error { return p.start(false) }

// StartBatch scans once under the queue lock before any worker starts.
// The desktop instead scans periodically in the background.
func (p *Pipeline) StartBatch() error { return p.start(true) }

func (p *Pipeline) start(batch bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started {
		if batch {
			return i18n.Error("另一个 ActaViva 正在处理录音")
		}
		return nil
	}
	f, err := os.OpenFile(filepath.Join(Home, ".pipeline.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		return i18n.Error("另一个 ActaViva 正在处理录音")
	}
	if _, err = DB.X("UPDATE recordings SET status='queued' WHERE status='processing'"); err == nil {
		_, err = DB.X("UPDATE recordings SET notes_status='none' WHERE notes_status='running'")
	}
	if err != nil {
		f.Close()
		return err
	}
	p.batch, p.scanErr = nil, nil
	p.retryAt = map[string]time.Time{}
	if batch {
		p.batch = map[string]bool{}
		_, p.scanErr = p.scan(map[string]string{})
	}
	p.lockFile = f
	p.started = true
	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.workers.Go(func() { p.loop(true) })
	p.workers.Go(func() { p.loop(false) })
	p.workers.Go(func() { p.loop(false) })
	if !batch {
		p.workers.Go(p.watch)
	}
	return nil
}

// Stop cancels the running stages; they resume on the next start.
func (p *Pipeline) Stop() {
	p.mu.Lock()
	if !p.started {
		p.mu.Unlock()
		return
	}
	p.cancel()
	p.mu.Unlock()
	p.workers.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.lockFile != nil {
		p.lockFile.Close()
		p.lockFile = nil
	}
	p.started = false
}

// BatchFailures includes usable transcripts whose notes failed, without
// attributing a previous run's failures to an empty queue.
func (p *Pipeline) BatchFailures() ([]*Recording, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var failed []*Recording
	for _, r := range AllRecs("WHERE status='failed' OR notes_status='failed' ORDER BY created_at") {
		if p.batch[r.ID] {
			failed = append(failed, r)
		}
	}
	return failed, p.scanErr
}

// Kick wakes the workers.
func (p *Pipeline) Kick() {
	for i := 0; i < 3; i++ {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}
}

func (p *Pipeline) claim(media bool) *Recording {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, rec := range AllRecs("WHERE status='queued' ORDER BY created_at") {
		if t, ok := p.retryAt[rec.ID]; ok && time.Now().Before(t) {
			continue
		}
		st := NextStage(rec)
		if st == "" {
			if p.batch != nil {
				p.batch[rec.ID] = true
			}
			_ = UpdateRec(rec.ID, F{"status": "ready", "stage": "", "progress": 1})
			continue
		}
		if mediaStage[st] != media {
			continue
		}
		res, err := DB.X("UPDATE recordings SET status='processing', stage=?, progress=0, error='', updated_at=? WHERE id=? AND status='queued'",
			st, NowISO(), rec.ID)
		if err != nil || res.Changes == 0 {
			continue
		}
		if p.batch != nil {
			p.batch[rec.ID] = true
		}
		changed(rec.ID)
		return GetRec(rec.ID)
	}
	return nil
}

func (p *Pipeline) loop(media bool) {
	for {
		if p.ctx.Err() != nil {
			return
		}
		rec := p.claim(media)
		if rec == nil {
			select {
			case <-p.wake:
			case <-time.After(3 * time.Second):
			case <-p.ctx.Done():
				return
			}
			continue
		}
		p.process(rec.ID, media)
	}
}

func (p *Pipeline) process(id string, media bool) {
	for {
		rec := GetRec(id)
		if rec == nil {
			return
		}
		st := NextStage(rec)
		if st == "" {
			_ = UpdateRec(id, F{"status": "ready", "stage": "", "progress": 1})
			logf("%s: ready", id)
			if OnReady != nil {
				OnReady(GetRec(id))
			}
			return
		}
		if mediaStage[st] != media {
			_ = UpdateRec(id, F{"status": "queued", "stage": st, "progress": 0})
			p.Kick()
			return
		}
		_ = UpdateRec(id, F{"status": "processing", "stage": st, "progress": 0})
		started := time.Now()
		last := time.Time{}
		progress := func(x float64) {
			if time.Since(last) < 300*time.Millisecond && x < 1 {
				return
			}
			last = time.Now()
			_ = UpdateRec(id, F{"progress": float64(int(min(1, max(0, x))*1000)) / 1000})
		}
		if media {
			mediaMu.Lock()
		}
		state, err := runners[st](p.ctx, rec, progress)
		if media {
			mediaMu.Unlock()
		}
		if err != nil {
			var w *waiting
			switch {
			case p.ctx.Err() != nil:
				_ = UpdateRec(id, F{"status": "queued"})
			case errors.As(err, &w):
				p.mu.Lock()
				p.retryAt[id] = time.Now().Add(time.Minute)
				p.mu.Unlock()
				_ = UpdateRec(id, F{"status": "queued", "stage": st, "progress": 0, "error": w.msg})
				logf("%s: %s waiting: %s", id, st, w.msg)
			default:
				_ = UpdateRec(id, F{"status": "failed", "error": failureText(st, err)})
				logf("%s: %s failed: %v", id, st, err)
			}
			return
		}
		MarkStage(id, st, state)
		logf("%s: %s %s in %.1fs", id, st, state, time.Since(started).Seconds())
	}
}

// stageTrouble is what a step that failed says when its error is a program's
// (an exit status, a stack of output); the details are in the log.
var stageTrouble = map[string]string{"prepare": "无法读取此文件的音频", "transcribe": "转写失败", "diarize": "无法区分说话人",
	"identify": "说话人识别失败", "merge": "原文整理失败", "notes": "纪要生成失败", "index": "索引建立失败"}

// failureText is what a failed step shows: its own words when they're words
// (the AI service's reason, a missing file), otherwise a line for the step.
func failureText(st string, err error) string {
	msg := err.Error()
	var le *LLMError
	var own *i18n.Text
	plain := errors.As(err, &le) || (errors.As(err, &own) && nameLen(msg) <= 40 &&
		!strings.ContainsAny(msg, "/\\{}<>") && !strings.Contains(strings.ToLower(msg), "exit status") && !strings.Contains(strings.ToLower(msg), "error"))
	if !plain {
		return tr(cmp.Or(stageTrouble[st], "处理失败"))
	}
	if strings.HasPrefix(msg, StageName(st)) {
		return msg
	}
	return tr("%s失败：%s", StageName(st), msg)
}

func (p *Pipeline) scan(refused map[string]string) (time.Duration, error) {
	var problems []error
	s := LoadSettings()
	folders := []string{InboxDir()}
	home, _ := os.UserHomeDir()
	for _, f := range s.Watch.Folders {
		if f = strings.TrimSpace(f); f != "" {
			if strings.HasPrefix(f, "~/") {
				f = filepath.Join(home, f[2:])
			}
			folders = append(folders, f)
		}
	}
	for _, folder := range folders {
		entries, err := os.ReadDir(folder)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || strings.HasPrefix(name, ".") || !MediaExts[strings.ToLower(filepath.Ext(name))] {
				continue
			}
			path := filepath.Join(folder, name)
			info, err := e.Info()
			if err != nil {
				problems = append(problems, err)
				continue
			}
			if time.Since(info.ModTime()) < 15*time.Second {
				continue
			}
			inbox := folder == InboxDir()
			if !inbox {
				if r, _ := DB.Q1("SELECT 1 AS x FROM recordings WHERE source_path=?", path); r != nil {
					continue
				}
			}
			// A file nothing here reads isn't tried again until it changes
			// or the app restarts.
			stamp := info.ModTime().String()
			if refused[path] == stamp {
				continue
			}
			if id, err := AddMedia(path, "auto", "", inbox, 0); err == nil {
				logf("watch: queued %s as %s", name, id)
				p.Kick()
			} else {
				problems = append(problems, i18n.Error("%s：%s", name, err))
				refused[path] = stamp
				logf("watch: %s: %v", name, err)
			}
		}
	}
	return time.Duration(max(10, s.Watch.Interval)) * time.Second, errors.Join(problems...)
}

func (p *Pipeline) watch() {
	refused := map[string]string{}
	for {
		interval, _ := p.scan(refused)
		select {
		case <-time.After(interval):
		case <-p.ctx.Done():
			return
		}
	}
}

// Requeue runs a recording again from a stage.
func Requeue(id, from string) error {
	if _, ok := StageLabel[from]; !ok {
		return i18n.Error("未知的处理阶段：%s", from)
	}
	rec := GetRec(id)
	if rec == nil {
		return i18n.Error("录音不存在")
	}
	retranscribe := from == "transcribe" && rec.Stages[from] == "imported"
	if mediaStage[from] && rec.Stages[from] == "imported" &&
		(!retranscribe || recordingAudio(rec) == "") {
		return i18n.Error("导入的原文没有音频，无法转写")
	}
	keep := true
	for _, s := range Stages {
		if s == from {
			keep = false
		}
		if !keep && (retranscribe || rec.Stages[s] != "imported") {
			delete(rec.Stages, s)
		}
	}
	if err := UpdateRec(id, F{"stages": rec.Stages, "status": "queued", "stage": from, "progress": 0, "error": ""}); err != nil {
		return err
	}
	Queue.Kick()
	return nil
}

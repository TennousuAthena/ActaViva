package core

// The processing queue: media stages on one goroutine, AI stages on two.
//
//	prepare → transcribe → diarize → identify → merge   (media, selected or offline ASR, Core ML, voiceprints)
//	notes → index                                        (the AI service, search index, export)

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
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"actaviva/internal/sqlite"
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

// OnProgress updates a meter without reloading the transcript. Other
// clients still receive the usual OnChange.
var OnProgress func(id, stage string, progress float64)

type stageError struct{ msg string }

func (e *stageError) Error() string { return e.msg }

// waiting means the stage can't run yet (oMLX is closed): keep the recording queued.
type waiting struct{ msg string }

func (e *waiting) Error() string { return e.msg }

func logf(format string, a ...any) { log.Printf(format, a...) }

// NextStage is the first stage not yet finished, or "".
func NextStage(rec *Recording) string {
	for _, s := range Stages {
		if rec.IsSilentSample() && mediaStage[s] {
			continue
		}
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
	cmd := program(ctx, name, argv...)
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

// Locate requires one literal filename match. It supplies a candidate,
// never proof of identity. Do not follow directory symlinks during a scan.
func Locate(name string) string {
	// An app in a sandbox has nowhere else to look.
	if !Programs || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return ""
	}
	want := norm.NFC.String(name)
	hits := map[string]string{}
	add := func(p string) {
		if p == "" || norm.NFC.String(filepath.Base(p)) != want {
			return
		}
		key := sourceKey(p)
		if strings.HasPrefix(key, sourceKey(Home)+string(os.PathSeparator)) {
			return
		}
		if st, e := os.Stat(p); e == nil && st.Mode().IsRegular() {
			hits[key] = p
		}
	}
	if runtime.GOOS == "darwin" {
		if out, e := program(context.Background(), "mdfind", "-name", name).Output(); e == nil {
			for _, p := range strings.Split(string(out), "\n") {
				add(p)
			}
		}
	}
	home, _ := os.UserHomeDir()
	var walk func(string, int)
	walk = func(dir string, depth int) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if len(hits) > 1 {
				return
			}
			if e.IsDir() {
				if depth > 0 && !strings.HasPrefix(e.Name(), ".") {
					walk(filepath.Join(dir, e.Name()), depth-1)
				}
			} else if norm.NFC.String(e.Name()) == want {
				add(filepath.Join(dir, e.Name()))
			}
		}
	}
	if home != "" {
		for _, root := range searchRoots {
			walk(filepath.Join(home, root), 4)
		}
	}
	if len(hits) == 1 {
		for _, p := range hits {
			return p
		}
	}
	return ""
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

// A media-only app can finish a recording without a speech engine. Keep
// imported transcripts, and leave configured services and desktops alone.
func audioOnly(ctx context.Context, rec *Recording) bool {
	if Programs || Media == nil || !needsASR(rec) {
		return false
	}
	s := LoadSettings()
	if s.ASR.Provider != "builtin" {
		return false
	}
	if TinySelected(s.ASR) {
		lang := cmp.Or(rec.Language, s.Language, AutoLanguage)
		if TinyReady(lang) || (tinyPreviewAvailable() && NormalizeLanguage(lang) != "") {
			return false
		}
		if !s.ASR.DisableSystem && SystemASR != nil {
			check, cancel := context.WithTimeout(ctx, 12*time.Second)
			state, err := SystemASR.Status(check, SystemLocale(lang), false)
			cancel()
			if err == nil && state == "ready" {
				return false
			}
		}
		return true
	}
	if _, ok := Speech.(OfflineSpeech); ok {
		return !HasOfflineASR(ctx, cmp.Or(rec.Language, s.Language, AutoLanguage))
	}
	return Speech == nil && SystemASR == nil
}

func stagePrepare(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if transcriptOnly(rec) {
		return "skipped", nil
	}
	src := rec.SourcePath
	if !isFile(src) && rec.SourceHash != "" {
		src = Locate(cmp.Or(rec.SourceName, filepath.Base(src)))
	}
	if !isFile(src) {
		if !needsASR(rec) {
			return "skipped", nil
		}
		return "", errLocateSource
	}
	hash, err := fileHash(src)
	if err != nil {
		return "", err
	}
	if rec.SourceHash != "" && rec.SourceHash != hash {
		return "", errLocateSource
	}
	if err = os.MkdirAll(RecDir(rec.ID), 0700); err != nil {
		return "", err
	}
	fields := F{"source_hash": hash, "audio_file": "audio.m4a"}
	if src != rec.SourcePath {
		fields["source_path"] = src
	}
	if rec.RecordedAt == "" || strings.Contains(rec.RecordedAt, "T00:00:00") {
		info, e := probeMedia(ctx, src, rec.AudioTrack)
		if e != nil {
			return "", e
		}
		name := cmp.Or(rec.SourceName, filepath.Base(src))
		fields["recorded_at"] = guessRecordedAt(name, src, "", &info)
	}
	audio := filepath.Join(RecDir(rec.ID), "audio.m4a")
	duration := usablePlayback(audio, rec.AudioHash)
	if duration <= 0 {
		if progress != nil {
			progress(.1)
		}
		err = renderAudio(ctx, audio, func(tmp string) error { return trackM4A(ctx, src, tmp, 64, rec.AudioTrack) }, func(tmp string) bool { duration = usablePlayback(tmp, ""); return duration > 0 })
		if err != nil {
			return "", err
		}
	}
	audioHash, e := fileHash(audio)
	if e != nil {
		return "", e
	}
	fields["audio_hash"] = audioHash
	fields["duration"] = duration
	if rec.Stages["transcribe"] == "imported" {
		fields["duration"] = max(rec.Duration, duration)
	}
	if (needsASR(rec) || !finished(rec.Stages["diarize"])) && !audioOnly(ctx, rec) {
		if progress != nil {
			progress(.6)
		}
		if _, err = prepareWAV(ctx, rec.ID, src, rec.AudioTrack); err != nil {
			return "", err
		}
	}
	return "done", UpdateRec(rec.ID, fields)
}

var errLocateSource = i18n.Error("无法确认原文件，请重新选择音频")

// RelinkSource follows a deliberate file choice. A known fingerprint cannot
// be overridden by an unrelated file with the same name.
func RelinkSource(ctx context.Context, id, path string) error {
	rec := GetRec(id)
	if rec == nil {
		return errNoRec
	}
	if rec.IsSilentSample() {
		return ErrSilentSample
	}
	if rec.Status == "processing" {
		return errBusy
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := probeMedia(ctx, path, rec.AudioTrack)
	if err != nil {
		return err
	}
	hash, err := fileHash(path)
	if err != nil {
		return err
	}
	if rec.SourceHash != "" && hash != rec.SourceHash {
		return i18n.Error("所选音频与原文件不符")
	}
	// Attaching or repairing playback does not request a new transcript.
	// Keep completed and imported stages, including any edited transcript.
	err = DB.Tx(func(tx *sqlite.Tx) error {
		current, err := recordingTx(tx, id)
		if err != nil {
			return err
		}
		if current.Status == "processing" || current.SourcePath != rec.SourcePath || current.SourceHash != rec.SourceHash {
			return errBusy
		}
		delete(current.Stages, "prepare")
		return updateRec(tx, id, F{"source_path": path, "source_name": filepath.Base(path), "source_hash": hash,
			"track_count": info.Tracks, "stages": current.Stages, "status": "queued", "stage": "prepare", "progress": 0, "error": ""})
	})
	if err == nil {
		changed(id)
		Queue.Kick()
	}
	return err
}

func usablePlayback(path, expected string) float64 {
	st, err := os.Stat(path)
	if err != nil || st.Size() == 0 || !st.Mode().IsRegular() {
		return 0
	}
	if expected != "" {
		if hash, e := fileHash(path); e != nil || hash != expected {
			return 0
		}
	}
	return ProbeDuration(path)
}

// Render next to the destination. Failed, interrupted and unplayable output
// must never replace the last usable file.
func renderAudio(ctx context.Context, dst string, render func(string) error, valid func(string) bool) error {
	dir, err := os.MkdirTemp(filepath.Dir(dst), ".audio-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, filepath.Base(dst))
	if err = render(tmp); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if !valid(tmp) {
		return i18n.Error("音频损坏或无法解码")
	}
	return os.Rename(tmp, dst)
}
func usableWAV(path string) bool {
	w, e := openWAV(path)
	if e != nil {
		return false
	}
	defer w.f.Close()
	st, e := w.f.Stat()
	return e == nil && w.frames > 0 && w.offset+2*w.frames <= st.Size()
}
func prepareWAV(ctx context.Context, id, src string, track int) (string, error) {
	wav := filepath.Join(workDir(id), "audio16k.wav")
	if usableWAV(wav) {
		return wav, nil
	}
	err := renderAudio(ctx, wav, func(tmp string) error { return trackWAV(ctx, src, tmp, 16000, 0, 0, track) }, usableWAV)
	return wav, err
}

// Reprocessing after index cleanup uses only a verified source or the
// library's playback track. The latter always has just one stream.
func wav16k(ctx context.Context, rec *Recording) (string, error) {
	if WaveQueue && rec.AudioFile == "audio.m4a" {
		return ArchivedWave(ctx, rec, 0)
	}
	if WaveQueue && rec.AudioFile == "audio.wav" {
		return waveSource(rec)
	}
	wav := filepath.Join(workDir(rec.ID), "audio16k.wav")
	if usableWAV(wav) {
		return wav, nil
	}
	src, track := rec.SourcePath, rec.AudioTrack
	if !trustedSource(rec) {
		src, track = filepath.Join(RecDir(rec.ID), "audio.m4a"), 0
		if usablePlayback(src, rec.AudioHash) <= 0 {
			return "", errLocateSource
		}
	}
	return prepareWAV(ctx, rec.ID, src, track)
}
func trustedSource(rec *Recording) bool {
	if transcriptOnly(rec) || !isFile(rec.SourcePath) {
		return false
	}
	if rec.SourceHash == "" {
		return true
	}
	hash, err := fileHash(rec.SourcePath)
	return err == nil && hash == rec.SourceHash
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
		if err := program(ctx, "open", "-g", "-a", "oMLX").Run(); err != nil {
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

// TestASR transcribes a short spoken clip using only the selected service.
func TestASR(ctx context.Context, a ASRSettings) (float64, string, error) {
	tmp, err := os.MkdirTemp("", "actaviva-asr-")
	if err != nil {
		return 0, "", err
	}
	defer os.RemoveAll(tmp)
	wav := filepath.Join(tmp, "test.wav")
	lang := "English"
	if runtime.GOOS == "darwin" && program(ctx, "say", "-o", wav, "--data-format=LEI16@16000", "-v", "Tingting", "你好，这是一段转写测试。").Run() == nil { // i18n:off
		lang = "Chinese"
	} else if err := os.WriteFile(wav, testSpeech, 0o600); err != nil {
		return 0, "", i18n.Error("无法生成测试录音")
	}
	start := time.Now()
	// A successful backup must never make a broken service pass its test.
	t, err := primaryTranscript(once(ctx), a, wav, lang, nil)
	if err != nil {
		return 0, "", err
	}
	var parts []string
	for _, segment := range t.Segments {
		parts = append(parts, segment.Text)
	}
	return time.Since(start).Seconds(), strings.TrimSpace(strings.Join(parts, "\n")), nil
}

func stageTranscribe(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if audioOnly(ctx, rec) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// Index the title and release the mix after checking the AAC. An
		// explicit Requeue from transcribe will clear these skipped stages.
		for _, stage := range []string{"diarize", "identify", "merge", "notes"} {
			if !finished(rec.Stages[stage]) {
				rec.Stages[stage] = "skipped"
			}
		}
		return "skipped", UpdateRec(rec.ID, F{"stages": rec.Stages})
	}
	if rec.Stages["transcribe"] == "imported" {
		return "imported", nil
	}
	a := LoadSettings().ASR
	if WaveQueue && rec.Stages["waveLocal"] == TinyModel {
		if !WaveTiny(a) {
			return "", i18n.Error("设置已变化，请重试")
		}
	} else if WaveQueue && (a.Notice().Accepted(a.Consent) == "" || a.Consent != rec.Stages["waveAudio"] || !AllowedWaveURL(a.BaseURL) || (a.Provider != "custom" && !strings.HasPrefix(a.BaseURL, "https://"))) {
		return "", i18n.Error("请确认录音的发送范围")
	}
	wav, err := wav16k(ctx, rec)
	if err != nil {
		return "", err
	}
	lang := cmp.Or(rec.Language, LoadSettings().Language, AutoLanguage)
	t, err := recordingTranscript(withTinyRec(ctx, rec.ID), a, wav, lang, progress)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	out := filepath.Join(RecDir(rec.ID), "asr")
	// Storage errors are not recognition failures. Write only the winning
	// result, so an empty reply cannot overwrite the previous transcript.
	stem := asrStem(wav, out)
	if WaveQueue {
		stem = "audio16k"
	}
	if err := WriteTranscript(out, stem, t); err != nil {
		return "", err
	}
	return "done", saveASRGaps(rec.ID, t.Gaps)
}

// diarizeFetchStallTimeout caps how long diarization may spend waiting for or
// downloading a model without progress before skipping speaker separation so
// the transcript still appears. Model loading and inference are never timed out.
var diarizeFetchStallTimeout = 90 * time.Second

func stageDiarize(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if rec.Stages["diarize"] == "imported" {
		return "imported", nil
	}
	if Speech == nil {
		return "skipped", nil
	}
	if host, ok := Speech.(OfflineSpeech); ok && !host.Available(ctx, "separation", "") {
		return "skipped", ctx.Err()
	}
	wav, err := wav16k(ctx, rec)
	if err != nil {
		return "", err
	}
	target := filepath.Join(RecDir(rec.ID), "diarization.json")
	var (
		raw     []byte
		stalled atomic.Bool
		timeout = diarizeFetchStallTimeout
	)
	if sd, ok := Speech.(StagedDiarizer); ok {
		dctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var (
			timerMu sync.Mutex
			timer   *time.Timer
			armed   bool
			done    bool
		)
		arm := func() {
			if timeout <= 0 {
				return
			}
			timerMu.Lock()
			defer timerMu.Unlock()
			if done || stalled.Load() {
				return
			}
			armed = true
			if timer == nil {
				timer = time.AfterFunc(timeout, func() {
					timerMu.Lock()
					if !armed || done {
						timerMu.Unlock()
						return
					}
					armed = false
					stalled.Store(true)
					timerMu.Unlock()
					cancel()
				})
			} else {
				timer.Reset(timeout)
			}
		}
		disarm := func() {
			timerMu.Lock()
			armed = false
			if timer != nil {
				timer.Stop()
			}
			timerMu.Unlock()
		}
		finish := func() {
			timerMu.Lock()
			done = true
			armed = false
			if timer != nil {
				timer.Stop()
			}
			timerMu.Unlock()
		}
		defer finish()
		// Start armed so waiting on a download gate or probing hubs before the
		// first progress callback cannot stall indefinitely. When the model is
		// already local, the engine reports DiarizeLoading immediately and disarms.
		arm()
		raw, err = sd.DiarizeStaged(dctx, wav, rec.NumSpeakers, func(stage DiarizeStage, fraction float64) {
			switch stage {
			case DiarizeFetching:
				arm()
			case DiarizeLoading:
				disarm()
			case DiarizeRunning:
				disarm()
				if progress != nil && fraction >= 0 {
					progress(fraction)
				}
			}
		})
		finish()
	} else {
		raw, err = Speech.Diarize(ctx, wav, rec.NumSpeakers, progress)
	}
	if err == nil {
		err = os.WriteFile(target, raw, 0o644)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if stalled.Load() {
			logf("%s: diarization model download stalled without progress for %s, keeping one voice", rec.ID, timeout)
		} else {
			logf("%s: diarization failed, keeping one voice: %v", rec.ID, err)
		}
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
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := ReplaceLines(rec.ID, lines); err != nil {
		return "", err
	}
	if n := AutoFix(rec.ID); n > 0 {
		logf("%s: the word list fixed %d lines", rec.ID, n)
	}
	// A cancellation before the index stage must not leave stale auto-exports.
	if rec.Notes != nil {
		_, _ = WriteFolder(rec.ID)
	}
	return "done", nil
}

// ApplyNotes stores new notes and what they say about the recording.
func ApplyNotes(id string, n *Notes) error {
	return applyNotes(id, n, -1)
}
func applyNotes(id string, n *Notes, version int64) error {
	err := DB.Tx(func(tx *sqlite.Tx) error {
		rec, err := recordingTx(tx, id)
		if err != nil {
			return err
		}
		if version >= 0 && rec.TranscriptVersion != version {
			return errStale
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
		return updateRec(tx, id, f)
	})
	if err == nil {
		changed(id)
	}
	return err
}

func stageNotes(ctx context.Context, rec *Recording, progress func(float64)) (string, error) {
	if WaveQueue && rec.Stages["waveNotes"] != LoadSettings().waveNotesScope() {
		return "", i18n.Error("设置已变化，请重试")
	}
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
		if WaveQueue {
			_ = UpdateRec(rec.ID, F{"notes_status": "failed"})
			return "", err
		}
		_ = UpdateRec(rec.ID, F{"notes_status": "failed", "error": tr("纪要生成失败：%s", err)})
		return "skipped", nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return "done", applyNotes(rec.ID, n, rec.TranscriptVersion)
}

// IndexNotes rebuilds the search index of a recording's notes.
func IndexNotes(id string) error {
	return DB.Tx(func(tx *sqlite.Tx) error {
		rec, err := recordingTx(tx, id)
		if err != nil {
			return err
		}
		return indexNotes(tx, id, rec.Notes)
	})
}
func indexNotes(tx *sqlite.Tx, id string, n *Notes) error {
	type entry struct {
		field, text string
		t           *float64
	}
	rows := []entry{}
	if n != nil {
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
}

// SyncTodos keeps the to-do list in step with the notes, keeping what was ticked.
func SyncTodos(id string) error {
	return DB.Tx(func(tx *sqlite.Tx) error {
		rec, err := recordingTx(tx, id)
		if err != nil {
			return err
		}
		return syncTodos(tx, id, rec.Notes)
	})
}
func syncTodos(tx *sqlite.Tx, id string, n *Notes) error {
	var items []Item
	if n != nil {
		items = n.Todos
	}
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
	if archivePending(rec) {
		if err := archiveWave(ctx, rec); err != nil {
			return "", err
		}
	}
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

type memStall struct {
	frame int64
	count int
}

var (
	tinyMemoryRetryDelay = 15 * time.Second
	maxTinyMemoryStalls  = 3
)

// Pipeline runs the queue in the background.
type Pipeline struct {
	ctx       context.Context
	cancel    context.CancelFunc
	wake      chan struct{}
	mu        sync.Mutex
	retryAt   map[string]time.Time
	memStalls map[string]memStall
	lockFile  *os.File
	started   bool
	workers   sync.WaitGroup
	// Only for a one-shot CLI run. Record claims before releasing the queue
	// lock so even a job completed before the first progress update counts.
	batch   map[string]bool
	scanErr error
}

// mediaMu keeps the heavy audio work (the queue's media stages, telling
// voices apart in old recordings) to one at a time.
var mediaMu sync.Mutex

// Queue is the library's processing queue.
var Queue = &Pipeline{wake: make(chan struct{}, 8), retryAt: map[string]time.Time{}, memStalls: map[string]memStall{}}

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
			return i18n.Error("录音库正在使用，请退出桌面应用或等待其他处理完成后重试")
		}
		return nil
	}
	f, err := os.OpenFile(filepath.Join(Home, ".pipeline.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		return i18n.Error("录音库正在使用，请退出桌面应用或等待其他处理完成后重试")
	}
	if WaveQueue {
		if err = recoverWavePosts(); err != nil {
			f.Close()
			return err
		}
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
	p.memStalls = map[string]memStall{}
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
	if !batch && !WaveQueue {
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
		if waveBlocked(rec, st) {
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
		if mediaStage[st] != media || waveBlocked(rec, st) {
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
			value := float64(int(min(1, max(0, x))*1000)) / 1000
			if OnProgress == nil {
				_ = UpdateRec(id, F{"progress": value})
			} else if err := writeRec(id, F{"progress": value}); err == nil {
				OnProgress(id, st, value)
			}
		}
		if media {
			mediaMu.Lock()
		}
		runCtx := p.ctx
		remote := WaveQueue && (st == "transcribe" || st == "notes")
		if remote {
			// A lost response is not proof that the provider rejected a POST.
			runCtx = once(context.WithValue(runCtx, postMarker{}, &waveRun{id: id, stage: st, kind: waveWork(rec, st)}))
		}
		state, err := runners[st](runCtx, rec, progress)
		if media {
			mediaMu.Unlock()
		}
		if err != nil {
			var w *waiting
			switch {
			case remote && errors.Is(err, errJobPaused) && waveStopped(id):
				_ = UpdateRec(id, F{"status": "failed"})
			case errors.Is(err, errTinyMemory):
				frame := tinyCheckpointFrame(id)
				p.mu.Lock()
				prev := p.memStalls[id]
				count := 1
				if frame <= prev.frame {
					count = prev.count + 1
				}
				p.memStalls[id] = memStall{frame: frame, count: count}
				if count >= maxTinyMemoryStalls {
					delete(p.retryAt, id)
					p.mu.Unlock()
					_ = UpdateRec(id, F{"status": "failed", "stage": st, "error": tr("内存不足，转写已暂停，请稍后重试")})
					logf("%s: %s stopped after %d memory warnings without progress (frame %d)", id, st, count, frame)
				} else {
					p.retryAt[id] = time.Now().Add(tinyMemoryRetryDelay)
					p.mu.Unlock()
					_ = UpdateRec(id, F{"status": "queued", "stage": st})
					time.AfterFunc(tinyMemoryRetryDelay, p.Kick)
					logf("%s: %s paused for memory warning (%d/%d, frame %d), will resume", id, st, count, maxTinyMemoryStalls, frame)
				}
			case p.ctx.Err() != nil || errors.Is(err, errJobPaused) || (remote && waveBlocked(rec, st) && !isFile(markerPath(id, st))):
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
		if remote {
			// Don't clear the send marker until the stage is durably complete.
			latest := GetRec(id)
			if latest == nil {
				return
			}
			latest.Stages[st] = state
			if st == "notes" {
				delete(latest.Stages, "waveAudio")
				delete(latest.Stages, "waveLocal")
				delete(latest.Stages, "waveNotes")
			}
			if err := UpdateRec(id, F{"stages": latest.Stages}); err != nil {
				return
			}
			_ = os.Remove(markerPath(id, st))
			if st == "transcribe" {
				_ = os.Remove(wavePartsPath(id))
				_ = os.Remove(tinyPositionPath(id))
			} else if st == "notes" {
				_ = os.Remove(notePartsPath(id))
			}
		} else {
			MarkStage(id, st, state)
			if st == "transcribe" {
				p.mu.Lock()
				delete(p.memStalls, id)
				p.mu.Unlock()
				_ = os.Remove(tinyPositionPath(id))
			}
		}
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
	var failure *backupFailure
	if errors.As(err, &failure) {
		// Only the system recognizer's own messages are safe to append.
		var detail *i18n.Text
		if errors.As(failure.backup, &detail) {
			return tr("%s。%s", failureText(st, failure.primary), detail)
		}
		return failureText(st, failure.primary)
	}
	// Pack notices contain only catalog names. Keep the download instruction
	// even when the translated sentence exceeds the generic length limit.
	var pack *tinyMissing
	if errors.As(err, &pack) {
		return pack.Error()
	}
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
				if KnownMedia(path) != "" {
					continue
				}
				if r, _ := DB.Q1("SELECT stamp FROM ignored_sources WHERE source_key=?", sourceKey(path)); r.S("stamp") == fileStamp(info) {
					continue
				}
			}
			// A file nothing here reads isn't tried again until it changes
			// or the app restarts.
			stamp := fileStamp(info)
			if refused[path] == stamp {
				continue
			}
			if id, err := AddMedia(path, "auto", "", inbox, 0); err == nil {
				logf("watch: queued %s as %s", name, id)
				p.Kick()
			} else {
				problems = append(problems, i18n.Error("%s：%s", name, err))
				if !inbox {
					refused[path] = stamp
				}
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
	if rec.IsSilentSample() && mediaStage[from] {
		return ErrSilentSample
	}
	Queue.mu.Lock()
	delete(Queue.memStalls, id)
	delete(Queue.retryAt, id)
	Queue.mu.Unlock()
	// Keep pending-tiny.json when retrying a failed transcribe so a memory-warning
	// retry resumes from completed windows (pack changes invalidate it automatically).
	if from == "prepare" || (from == "transcribe" && (rec.Status != "failed" || rec.Stage != "transcribe")) {
		_ = os.Remove(tinyPositionPath(id))
	}
	if WaveQueue {
		if rec.Status == "processing" || rec.Status == "queued" {
			return i18n.Error("正在处理，完成后可修改原文")
		}
		for _, st := range []string{"transcribe", "notes"} {
			_ = os.Remove(markerPath(id, st))
		}
		waveStops.Delete(id)
		if rec.Stages == nil {
			rec.Stages = map[string]string{}
		}
		settings := LoadSettings()
		if from == "transcribe" {
			_ = os.Remove(tinyPositionPath(id))
		}
		if from == "transcribe" && (rec.Status != "failed" || rec.Stage != "transcribe" || rec.Stages["waveAudio"] != settings.ASR.Consent || rec.Language != CanonicalLanguage(settings.Language)) {
			if err := os.Remove(wavePartsPath(id)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if from == "transcribe" || (from == "notes" && (rec.Status != "failed" || rec.Stages["waveNotes"] != settings.waveNotesScope())) {
			if err := os.Remove(notePartsPath(id)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		pinWave(rec.Stages, settings)
		if rec.AudioFile == "audio.wav" {
			rec.Stages["prepare"] = "done"
		}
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
	fields := F{"stages": rec.Stages, "status": "queued", "stage": from, "progress": 0, "error": ""}
	if (from == "prepare" || from == "transcribe") && rec.Stages["transcribe"] == "" {
		fields["language"] = CanonicalLanguage(LoadSettings().Language)
	}
	if err := UpdateRec(id, fields); err != nil {
		return err
	}
	Queue.Kick()
	return nil
}

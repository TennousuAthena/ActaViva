package core

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var importedStages = map[string]string{"transcribe": "imported", "diarize": "imported", "identify": "imported", "merge": "imported"}

func localISO(t time.Time) string { return t.Local().Format("2006-01-02T15:04:05-07:00") }

// ProbeDuration is a media file's length in seconds, or 0.
func ProbeDuration(path string) float64 { return mediaInfo(path).Seconds }

// RecordingStart is when a recording started. Recorders disagree on what the
// file's creation time means: iPhone Voice Memos write the start, the
// HarmonyOS recorder writes the end (the file is saved, and usually sent on,
// seconds later). Compare it with the file's modification time to tell which,
// and fall back to modification time minus duration.
func RecordingStart(path string) (time.Time, bool) {
	return recordingStart(path, mediaInfo(path))
}
func recordingStart(path string, info MediaInfo) (time.Time, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}
	mtime := st.ModTime()
	duration := info.Seconds
	if tagged := info.Created; !tagged.IsZero() {
		gap := mtime.Sub(tagged).Seconds()
		if duration > 0 && gap >= -300 && gap <= 300 {
			return tagged.Add(-time.Duration(duration * float64(time.Second))), true
		}
		return tagged, true
	}
	if duration > 0 {
		return mtime.Add(-time.Duration(duration * float64(time.Second))), true
	}
	return mtime, true
}

var stampRe = regexp.MustCompile(`(20\d{2})[-_.]?(\d{2})[-_.]?(\d{2})[ _T-]?(\d{2})[:_.-]?(\d{2})[:_.-]?(\d{2})`)
var monthDayRe = regexp.MustCompile(`(\d{1,2})月(\d{1,2})日`) // i18n:off

// GuessRecordedAt reads when a recording was made from its name or its file.
func GuessRecordedAt(name, media, fallback string) string {
	return guessRecordedAt(name, media, fallback, nil)
}
func guessRecordedAt(name, media, fallback string, info *MediaInfo) string {
	if m := stampRe.FindStringSubmatch(name); m != nil {
		n := make([]int, 6)
		for i := range n {
			n[i], _ = strconv.Atoi(m[i+1])
		}
		if n[1] >= 1 && n[1] <= 12 && n[2] >= 1 && n[2] <= 31 && n[3] < 24 && n[4] < 60 && n[5] < 60 {
			t := time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], 0, time.Local)
			if t.Day() == n[2] && t.Hour() == n[3] {
				return localISO(t)
			}
		}
	}
	var when time.Time
	have := false
	if media != "" {
		if _, err := os.Stat(media); err == nil {
			if info == nil {
				when, have = RecordingStart(media)
			} else {
				when, have = recordingStart(media, *info)
			}
		}
	}
	if !have && fallback != "" {
		if st, err := os.Stat(fallback); err == nil {
			when, have = st.ModTime(), true
		}
	}
	if m := monthDayRe.FindStringSubmatch(name); m != nil {
		base := time.Now()
		if have {
			base = when.Local()
		}
		month, _ := strconv.Atoi(m[1])
		day, _ := strconv.Atoi(m[2])
		if month >= 1 && month <= 12 && day >= 1 && day <= 31 {
			year := base.Year()
			if month > int(base.Month())+1 {
				year--
			}
			h, mi := 0, 0
			if have && int(when.Local().Month()) == month && when.Local().Day() == day {
				h, mi = when.Local().Hour(), when.Local().Minute()
			}
			t := time.Date(year, time.Month(month), day, h, mi, 0, 0, time.Local)
			if t.Day() == day {
				return localISO(t)
			}
		}
	}
	if !have {
		when = time.Now()
	}
	return localISO(when)
}

// KnownMedia is the recording already made from a file, or "".
func KnownMedia(path string) string { return KnownMediaTrack(path, 0) }

// KnownMediaTrack looks up one audio stream in a source.
func KnownMediaTrack(path string, track int) string { id, _ := knownTrack(path, track); return id }

// AddMedia references an external file or retains a private copy. Only an
// inbox delivery is consumed; live capture removes its own inputs on commit.
func AddMedia(path, kind, title string, copyIn bool, numSpeakers int) (string, error) {
	return AddMediaTrack(path, kind, title, copyIn, numSpeakers, 0)
}

// AddMediaTrack selects a zero-based audio stream for playback and ASR.
func AddMediaTrack(path, kind, title string, copyIn bool, numSpeakers, track int) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	inbox := copyIn && filepath.Dir(abs) == filepath.Clean(InboxDir())
	if inbox {
		lock, e := libraryLock("inbox")
		if e != nil {
			return "", e
		}
		defer lock.Close()
		if e = DB.finishInbox(); e != nil {
			return "", e
		}
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return "", i18n.Error("找不到文件：%s", path)
	}
	ext := strings.ToLower(filepath.Ext(abs))
	if !MediaExts[ext] {
		return "", i18n.Error("不支持的文件类型：%s", ext)
	}
	if !copyIn {
		if id, e := knownTrack(abs, track); id != "" || e != nil {
			return id, e
		}
	}
	info, err := probeMedia(context.Background(), abs, track)
	if err != nil {
		return "", err
	}
	hash, err := fileHash(abs)
	if err != nil {
		return "", err
	}
	if kind == "" || (kind != "auto" && KindName(kind) == "") {
		kind = "auto"
	}
	id, err := reserveRecording()
	if err != nil {
		return "", err
	}
	committed := false
	defer func() {
		if !committed && !inbox {
			_ = os.RemoveAll(RecDir(id))
		}
	}()
	source := abs
	if inbox {
		raw, _ := json.Marshal(inboxCopy{id, filepath.Base(abs), fileStamp(st), hash})
		if err = replaceExport(inboxJournal(), raw); err != nil {
			_ = os.Remove(RecDir(id))
			return "", err
		}
		defer func() {
			if !committed {
				_ = DB.finishInbox()
			}
		}()
	}
	if copyIn {
		source = filepath.Join(RecDir(id), "source"+ext)
		if err = copyFile(abs, source); err != nil {
			return "", err
		}
		if copied, e := fileHash(source); e != nil || copied != hash {
			return "", i18n.Error("原文件已变化，请重新导入")
		}
	}
	if now, e := os.Stat(abs); e != nil || !os.SameFile(st, now) || fileStamp(st) != fileStamp(now) {
		return "", i18n.Error("原文件已变化，请重新导入")
	}
	f := F{"id": id, "title": strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs)), "title_locked": 0, "kind": kind,
		"status": "queued", "source_path": source, "source_name": filepath.Base(abs), "duration": info.Seconds, "source_hash": hash, "audio_track": track, "track_count": info.Tracks,
		"language": CanonicalLanguage(LoadSettings().Language), "recorded_at": guessRecordedAt(filepath.Base(abs), abs, "", &info)}
	if title != "" {
		f["title"], f["title_locked"] = title, 1
	}
	if numSpeakers > 0 {
		f["num_speakers"] = numSpeakers
	}
	if _, err = InsertRec(f); err != nil {
		if !copyIn {
			if known, _ := knownTrack(abs, track); known != "" {
				return known, nil
			}
		}
		return "", err
	}
	committed = true
	if inbox {
		if err = DB.finishInbox(); err != nil {
			return id, err
		}
	}
	return id, nil
}

func ImportSiblingTrack(rec *Recording, track int) (string, error) {
	if !trustedSource(rec) {
		return "", errLocateSource
	}
	if known, err := knownTrack(rec.SourcePath, track); known != "" || err != nil {
		return known, err
	}
	// An inbox source lives under another recording. Keep a separate copy
	// so deleting that recording cannot remove the selected track's source.
	copyIn := filepath.Dir(rec.SourcePath) == RecDir(rec.ID)
	if copyIn && rec.SourceHash != "" {
		// A private sibling has its own path, so resolve it by content.
		r, err := DB.Q1("SELECT id FROM recordings WHERE source_hash=? AND audio_track=? ORDER BY rowid LIMIT 1", rec.SourceHash, track)
		if err != nil || r != nil {
			return r.S("id"), err
		}
	}
	title := tr("%s（音轨 %d）", strings.TrimSuffix(rec.SourceName, filepath.Ext(rec.SourceName)), track+1)
	id, err := AddMediaTrack(rec.SourcePath, rec.Kind, title, copyIn, rec.NumSpeakers, track)
	if err == nil {
		FileNew([]string{id}, rec.Folder)
		Queue.Kick()
	}
	return id, err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err = out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

type transcriptFile struct {
	SourceFile  string            `json:"source_file"`
	SourceName  string            `json:"source_name"`
	Language    string            `json:"language"`
	DurationSec float64           `json:"duration_sec"`
	Engine      any               `json:"engine"`
	Speakers    map[string]string `json:"speakers"`
	Segments    []struct {
		Start       float64 `json:"start"`
		End         float64 `json:"end"`
		Text        string  `json:"text"`
		Speaker     *int    `json:"speaker"`
		SpeakerConf float64 `json:"speaker_conf"`
	} `json:"segments"`
}

// AddTranscript imports a transcript made by the mlx-audio-transcription
// skill (.speakers.json or .json); "" when it is already in the library.
func AddTranscript(path, kind string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var t transcriptFile
	if err := json.Unmarshal(raw, &t); err != nil {
		return "", i18n.Error("转写文件格式无效：%v", err)
	}
	if t.DurationSec < 0 {
		return "", i18n.Error("转写时间无效")
	}
	lines := []Line{}
	for _, s := range t.Segments {
		if s.Start < 0 || s.End < s.Start {
			return "", i18n.Error("转写时间无效")
		}
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		sp := -1
		if s.Speaker != nil {
			sp = *s.Speaker
		}
		t.DurationSec = max(t.DurationSec, s.End)
		lines = append(lines, Line{Start: s.Start, End: s.End, Speaker: sp, Conf: s.SpeakerConf, Text: text})
	}
	if len(lines) == 0 {
		return "", i18n.Error("转写文件不含有效文字")
	}
	t.SourceFile = strings.TrimSpace(t.SourceFile)
	if t.SourceFile != "" && !filepath.IsAbs(t.SourceFile) {
		t.SourceFile = filepath.Join(filepath.Dir(path), t.SourceFile)
	}
	// Keep the JSON path as the source for deduplication and Reveal in
	// Finder. Only an actual media source goes through audio preparation.
	key := t.SourceFile
	if key == "" {
		key = path
	}
	key = filepath.Clean(key)
	if existing, err := knownTrack(key, 0); err != nil || existing != "" {
		return "", err
	}
	name := t.SourceName
	if name == "" {
		name = strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), ".speakers")
	}
	owner := LoadSettings().OwnerName
	speakers := map[string]string{}
	for k, v := range t.Speakers {
		if k == "-1" || v == "" || v == "未知" { // i18n:off
			continue
		}
		if v == "用户" || v == "user" { // i18n:off
			v = owner
		}
		speakers[k] = v
	}
	stages := map[string]string{}
	for k, v := range importedStages {
		stages[k] = v
	}
	if t.SourceFile == "" || strings.EqualFold(filepath.Ext(key), ".json") {
		stages["prepare"] = "skipped"
		t.SourceFile = ""
	}
	if !hasVoices(lines) {
		stages["diarize"], stages["identify"] = "skipped", "skipped"
	}
	language := t.Language
	if language == "" {
		language = "Chinese"
	}
	sourceName := filepath.Base(path)
	if t.SourceFile != "" {
		sourceName = filepath.Base(t.SourceFile)
	}
	if kind == "" {
		kind = "auto"
	}
	hash := ""
	if t.SourceFile != "" && isFile(key) {
		hash, err = fileHash(key)
		if err != nil {
			return "", err
		}
	}
	id, err := reserveRecording()
	if err != nil {
		return "", err
	}
	d := filepath.Join(RecDir(id), "asr")
	if err = os.Mkdir(d, 0o755); err == nil {
		err = os.WriteFile(filepath.Join(d, filepath.Base(path)), raw, 0600)
	}
	if err == nil {
		_, err = insertRec(F{"id": id, "title": name, "kind": kind, "status": "queued", "source_path": key, "source_name": sourceName,
			"source_hash": hash, "duration": t.DurationSec, "language": language, "recorded_at": GuessRecordedAt(name, t.SourceFile, path),
			"speakers": speakers, "stages": stages}, lines)
	}
	if err != nil {
		_ = os.RemoveAll(RecDir(id))
		if existing, _ := knownTrack(key, 0); existing != "" {
			return "", nil
		}
		return "", err
	}
	return id, nil
}

// ScanTranscripts picks one transcript per recording in a folder, preferring
// <stem>.speakers.json over <stem>.json.
func ScanTranscripts(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	// Parse in AddTranscript so invalid or empty files are reported by name.
	var out []string
	picks := map[string]int{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.EqualFold(filepath.Ext(e.Name()), ".json") {
			continue
		}
		p := filepath.Join(folder, e.Name())
		base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		stem := strings.TrimSuffix(base, ".speakers")
		if i, ok := picks[stem]; ok {
			if stem != base {
				out[i] = p
			}
			continue
		}
		picks[stem] = len(out)
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, i18n.Error("未找到 JSON 转写文件")
	}
	return out, nil
}

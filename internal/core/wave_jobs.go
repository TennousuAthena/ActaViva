package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"actaviva/internal/i18n"
)

// Only the Android host requires a JobService grant for each long stage.
// Short local stages such as SQLite indexing never need a network grant.
var waveGrants, waveStops sync.Map
var waveManaged bool
var errJobPaused = errors.New("Android job paused")

func ManageWaveJobs(managed bool) {
	waveGrants.Clear()
	waveStops.Clear()
	waveManaged = managed
}

func waveStopped(id string) bool { _, ok := waveStops.Load(id); return ok }
func waveWork(r *Recording, stage string) string {
	switch stage {
	case "index":
		if archivePending(r) {
			return "archive"
		}
	case "transcribe":
		if r.Stages["waveLocal"] == TinyModel {
			return "local"
		}
		return "upload"
	case "notes":
		if r.Stages["waveNotes"] != "" {
			return "notes"
		}
	}
	return ""
}

func waveBlocked(r *Recording, stage string) bool {
	if !WaveQueue {
		return false
	}
	work := waveWork(r, stage)
	if work == "" {
		return false
	}
	if work != "archive" && work != "local" && waveOffline.Load() {
		return true
	}
	if !waveManaged {
		return false
	}
	grant, ok := waveGrants.Load(r.ID)
	return !ok || grant != work
}

func WavePlan() []F {
	out := []F{}
	for _, r := range AllRecs("WHERE status IN ('queued','processing') ORDER BY created_at") {
		if work := waveWork(r, NextStage(r)); work != "" {
			out = append(out, F{"id": r.ID, "work": work, "bytes": int64(r.Duration * 32000), "progress": r.Progress})
		}
	}
	return out
}

func WaveGrant(id, work, reason string, active bool) error {
	if !waveManaged {
		return os.ErrInvalid
	}
	if active {
		waveStops.Delete(id)
		waveGrants.Store(id, work)
		Queue.Kick()
	} else if waveGrants.CompareAndDelete(id, work) && reason != "" {
		// Preserve the user's explanation while an in-flight answer is draining.
		msg := tr("系统暂停了任务，稍后继续。")
		switch reason {
		case "timeout":
			msg = tr("后台时间已用完，稍后从已完成的片段继续。")
		case "quota":
			msg = tr("后台配额已用完，稍后继续。")
		case "network":
			msg = tr("网络已断开，联网后继续。")
		case "user":
			waveStops.Store(id, true)
			msg = tr("任务已停止")
		}
		if r := GetRec(id); r != nil && (r.Status == "queued" || r.Status == "processing") && waveWork(r, NextStage(r)) == work {
			if reason == "user" && r.Status == "queued" {
				return UpdateRec(id, F{"status": "failed", "error": msg})
			}
			return UpdateRec(id, F{"error": msg})
		}
	}
	return nil
}

// The marker is written before the POST. The answer and its sequence number
// are committed in one rename before removing the marker. A crash between the
// two operations therefore cannot force a completed segment to be resent.
type savedAnswer struct {
	Text     string
	Segments []Segment
}
type waveParts struct {
	Scope, Language, Source string
	Answers                 []savedAnswer
}

func wavePartsPath(id string) string { return filepath.Join(RecDir(id), "pending-answers.json") }
func commitPart(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

type waveRun struct {
	id, stage, kind string
	part            int
}

func (j *waveRun) paused() bool {
	if j == nil || !waveManaged {
		return false
	}
	work, ok := waveGrants.Load(j.id)
	return !ok || work != j.kind || (work != "local" && waveOffline.Load())
}

func waveRunOf(ctx context.Context) *waveRun { j, _ := ctx.Value(postMarker{}).(*waveRun); return j }
func (j *waveRun) load(path string, a ASRSettings, lang string, total int) (*waveParts, error) {
	if j == nil {
		return nil, nil
	}
	hash, err := fileHash(path)
	if err != nil {
		return nil, err
	}
	parts := &waveParts{Scope: a.Consent, Language: lang, Source: hash}
	data, err := os.ReadFile(wavePartsPath(j.id))
	if os.IsNotExist(err) {
		return parts, nil
	}
	if err != nil {
		return nil, err
	}
	var old waveParts
	if json.Unmarshal(data, &old) != nil || len(old.Answers) > total {
		return nil, i18n.Error("上次发送未确认，请核对后重试。")
	}
	if old.Scope != a.Consent || old.Language != lang || old.Source != hash {
		return nil, i18n.Error("设置已变化，请重试")
	}
	return &old, nil
}
func notePartsPath(id string) string { return filepath.Join(RecDir(id), "pending-notes.json") }

type noteParts struct {
	Scope   string
	Version int64
	Ranges  [][2]int
	Answers []map[string]any
}

func partCommitted(id, stage string) bool {
	marker, _ := os.ReadFile(markerPath(id, stage))
	n, err := strconv.Atoi(string(marker))
	if err != nil || n < 1 {
		return false
	}
	if stage == "notes" {
		data, err := os.ReadFile(notePartsPath(id))
		var parts noteParts
		return err == nil && json.Unmarshal(data, &parts) == nil && len(parts.Answers) >= n
	}
	data, err := os.ReadFile(wavePartsPath(id))
	var p waveParts
	return err == nil && json.Unmarshal(data, &p) == nil && len(p.Answers) >= n
}

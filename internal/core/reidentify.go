package core

// 在旧录音里认人: matching the voices of recordings against the voiceprints
// again, after the library learned new voices. Voices a recording has
// already named keep their names; the rest take the names of the voices they
// match. A recording whose voices were never told apart is diarized first,
// and each line takes the voice that speaks most of it.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"actaviva/internal/sqlite"
)

// VoiceJob is how far 在旧录音里认人 has come.
type VoiceJob struct {
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Found   int    `json:"found"`
	Current string `json:"current"`
	Error   string `json:"error"`
}

// OnVoiceJob, when set, hears about every step of the job.
var OnVoiceJob func(VoiceJob)

var voiceJob struct {
	sync.Mutex
	state  VoiceJob
	cancel context.CancelFunc
}

// VoiceJobState is the job now.
func VoiceJobState() VoiceJob {
	voiceJob.Lock()
	defer voiceJob.Unlock()
	return voiceJob.state
}

func setJob(fn func(j *VoiceJob)) {
	voiceJob.Lock()
	fn(&voiceJob.state)
	s := voiceJob.state
	voiceJob.Unlock()
	if OnVoiceJob != nil {
		OnVoiceJob(s)
	}
}

// Reidentifiable are the recordings 认人 can work on: finished, with audio.
func Reidentifiable() []string {
	ids := []string{}
	for _, rec := range AllRecs("WHERE status='ready' ORDER BY recorded_at DESC") {
		if !rec.IsSilentSample() && isFile(filepath.Join(RecDir(rec.ID), "audio.m4a")) {
			ids = append(ids, rec.ID)
		}
	}
	return ids
}

// StartReidentify matches the voices of recordings (all of them for none)
// against the voiceprints, in the background.
func StartReidentify(ids []string) error {
	for _, id := range ids {
		if GetRec(id).IsSilentSample() {
			return ErrSilentSample
		}
	}
	if len(VoiceIDs()) == 0 {
		return i18n.Error("声纹库为空")
	}
	if len(ids) == 0 {
		ids = Reidentifiable()
	}
	if len(ids) == 0 {
		return i18n.Error("没有可识别的录音")
	}
	voiceJob.Lock()
	if voiceJob.state.Running {
		voiceJob.Unlock()
		return i18n.Error("识别正在进行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	voiceJob.cancel = cancel
	voiceJob.Unlock()
	setJob(func(j *VoiceJob) { *j = VoiceJob{Running: true, Total: len(ids)} })
	go func() {
		defer cancel()
		for _, id := range ids {
			if ctx.Err() != nil {
				break
			}
			rec := GetRec(id)
			if rec == nil {
				setJob(func(j *VoiceJob) { j.Done++ })
				continue
			}
			setJob(func(j *VoiceJob) { j.Current = rec.Title })
			mediaMu.Lock()
			n, err := Reidentify(ctx, rec)
			mediaMu.Unlock()
			if err != nil && ctx.Err() == nil {
				logf("%s: telling who speaks failed: %v", id, err)
				setJob(func(j *VoiceJob) { j.Error = labeled(rec.Title, truncate(err.Error(), 200)) })
			}
			setJob(func(j *VoiceJob) { j.Done++; j.Found += n })
		}
		setJob(func(j *VoiceJob) { j.Running, j.Current = false, "" })
	}()
	return nil
}

// StopReidentify stops the job after the recording it is on.
func StopReidentify() {
	voiceJob.Lock()
	defer voiceJob.Unlock()
	if voiceJob.cancel != nil {
		voiceJob.cancel()
	}
}

type segment struct {
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Speaker  int     `json:"speaker"`
	Duration float64 `json:"duration"`
}

// segmentsOf reads a diarization: JSON after whatever the CLI printed first.
func segmentsOf(raw []byte) []segment {
	a := strings.Index(string(raw), "{")
	if a < 0 {
		return nil
	}
	var d struct {
		Segments []segment `json:"segments"`
	}
	if json.Unmarshal(raw[a:], &d) != nil {
		return nil
	}
	for i := range d.Segments {
		if d.Segments[i].Duration == 0 {
			d.Segments[i].Duration = d.Segments[i].End - d.Segments[i].Start
		}
	}
	return d.Segments
}

// segmentsFromLines stands lines that name their voices in for a diarization.
func segmentsFromLines(lines []Line) []segment {
	out := []segment{}
	for _, l := range lines {
		if l.Speaker < 0 || l.End <= l.Start {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Speaker == l.Speaker && l.Start-out[n-1].End < 1 {
			out[n-1].End = l.End
			out[n-1].Duration = out[n-1].End - out[n-1].Start
			continue
		}
		out = append(out, segment{Start: l.Start, End: l.End, Speaker: l.Speaker, Duration: l.End - l.Start})
	}
	return out
}

// assignSpeakers gives each line the voice that speaks most of it, or the
// nearest one within a second; it returns the lines that change.
func assignSpeakers(lines []Line, segs []segment) map[int]int {
	out := map[int]int{}
	for _, l := range lines {
		best, most := -1, 0.0
		for _, s := range segs {
			if o := math.Min(l.End, s.End) - math.Max(l.Start, s.Start); o > most {
				best, most = s.Speaker, o
			}
		}
		if best < 0 {
			near := 1.0
			for _, s := range segs {
				d := math.Min(math.Abs(s.Start-l.End), math.Abs(l.Start-s.End))
				if d < near {
					best, near = s.Speaker, d
				}
			}
		}
		if best != l.Speaker {
			out[l.Idx] = best
		}
	}
	return out
}

// SetLineSpeakers changes the voice of lines.
func SetLineSpeakers(id string, by map[int]int) error {
	if len(by) == 0 {
		return nil
	}
	err := DB.Tx(func(tx *sqlite.Tx) error {
		for idx, sp := range by {
			if _, err := tx.Execute("UPDATE lines SET speaker=? WHERE rec_id=? AND idx=?", sp, id, idx); err != nil {
				return err
			}
		}
		return nil
	})
	changed(id)
	return err
}

// Reidentify matches one recording's voices against the voiceprints and
// returns how many voices it named.
func Reidentify(ctx context.Context, rec *Recording) (int, error) {
	if rec.IsSilentSample() {
		return 0, ErrSilentSample
	}
	audio := filepath.Join(RecDir(rec.ID), "audio.m4a")
	if !isFile(audio) || len(VoiceIDs()) == 0 {
		return 0, nil
	}
	tmp, err := os.MkdirTemp("", "actaviva-identify")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	wav := filepath.Join(tmp, "audio16k.wav")
	if err := toWAV(ctx, audio, wav, 16000, 0, 0); err != nil {
		return 0, err
	}
	lines := GetLines(rec.ID)
	diar := filepath.Join(RecDir(rec.ID), "diarization.json")
	var segs []segment
	if !hasVoices(lines) {
		if !isFile(diar) {
			if Speech == nil {
				return 0, errNoSpeech
			}
			raw, err := Speech.Diarize(ctx, wav, 0, nil)
			if err == nil {
				err = os.WriteFile(diar, raw, 0o644)
			}
			if err != nil {
				_ = os.Remove(diar)
				return 0, err
			}
		}
		raw, _ := os.ReadFile(diar)
		if segs = segmentsOf(raw); len(segs) == 0 {
			return 0, nil
		}
		if err := SetLineSpeakers(rec.ID, assignSpeakers(lines, segs)); err != nil {
			return 0, err
		}
		MarkStage(rec.ID, "diarize", "done")
	} else if isFile(diar) {
		raw, _ := os.ReadFile(diar)
		segs = segmentsOf(raw)
	} else {
		segs = segmentsFromLines(lines)
	}
	matches, err := IdentifySpeakers(ctx, wav, segs, VoiceprintDir, EmbedSpeaker)
	if err != nil {
		return 0, err
	}
	// The rules below edit each voice's result as JSON does.
	result := map[string]any{}
	if raw, err := json.Marshal(matches); err != nil || json.Unmarshal(raw, &result) != nil {
		return 0, i18n.Error("无法读取识别结果")
	}
	rec = GetRec(rec.ID)
	// Voices merged into another have no lines left; they get no name back.
	present := map[string]bool{}
	for _, l := range GetLines(rec.ID) {
		if l.Speaker >= 0 {
			present[strconv.Itoa(l.Speaker)] = true
		}
	}
	owner := LoadSettings().OwnerName
	speakers := map[string]string{}
	for k, v := range rec.Speakers {
		speakers[k] = v
	}
	voices := map[string]any{}
	for k, v := range rec.Voices {
		voices[k] = v
	}
	notes, found := rec.Notes, 0
	for sp, v := range result {
		m, ok := v.(map[string]any)
		if !ok || !present[sp] {
			continue
		}
		if prev, ok := rec.Voices[sp].(map[string]any); ok {
			// A voice the user said is not someone stays not them.
			if no, _ := prev["rejected"].(string); no != "" {
				m["rejected"] = no
				if name, _ := m["name"].(string); name == no {
					m["name"], m["accepted"] = nil, false
				}
			}
		}
		voices[sp] = m
		vid, _ := m["name"].(string)
		if vid == "" {
			continue
		}
		n, _ := strconv.Atoi(sp)
		cur := SpeakerLabel(n, speakers, owner)
		if _, named := speakers[sp]; named && !isNobody(speakers[sp]) {
			continue
		}
		name := VoiceName(vid)
		speakers[sp] = name
		found++
		if runeLen(cur) >= 2 && cur != name {
			notes = replaceInNotes(notes, cur, name)
			_, _ = DB.X("UPDATE todos SET owner=? WHERE rec_id=? AND owner=?", name, rec.ID, cur)
		}
	}
	if err := UpdateRec(rec.ID, notesFields(F{"speakers": speakers, "voices": voices}, notes)); err != nil {
		return found, err
	}
	if rec.Stages["identify"] != "imported" {
		MarkStage(rec.ID, "identify", "done")
	}
	Refresh(rec.ID)
	return found, nil
}

// RejectVoice says a voice of a recording is not the person its voiceprint
// named: it goes back to having no name, and 认人 won't name it so again.
func RejectVoice(recID string, speaker int) error {
	rec := GetRec(recID)
	if rec == nil {
		return i18n.Error("录音不存在")
	}
	sp := strconv.Itoa(speaker)
	v, _ := rec.Voices[sp].(map[string]any)
	if v == nil {
		v = map[string]any{}
	}
	if vid, _ := v["name"].(string); vid != "" {
		v["rejected"] = vid
	} else if vid := VoiceOf(SpeakerLabel(speaker, rec.Speakers, LoadSettings().OwnerName)); vid != "" {
		v["rejected"] = vid
	}
	v["name"], v["accepted"] = nil, false
	voices := map[string]any{}
	for k, x := range rec.Voices {
		voices[k] = x
	}
	voices[sp] = v
	delete(rec.Speakers, sp)
	if err := UpdateRec(recID, F{"speakers": rec.Speakers, "voices": voices}); err != nil {
		return err
	}
	Refresh(recID)
	return nil
}

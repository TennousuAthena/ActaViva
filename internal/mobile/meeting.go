//go:build harmony || mobile

package mobile

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// ArkUI owns the per-session speaker bank. Only read closed sample ranges
// inside a currently pending recording, never a caller-supplied file.
func liveTurn(ctx context.Context, r request) (any, error) {
	if len(r.Turns) == 0 || !slices.Contains(core.PendingLive(""), r.Value) {
		return nil, os.ErrInvalid
	}
	line := r.Turns[len(r.Turns)-1]
	if line.Start < 0 || line.End < line.Start || line.End > 86400*7 {
		return nil, os.ErrInvalid
	}
	off := int64(max(line.Start, line.End-12)*16000) * 2
	raw := make([]byte, int64(line.End*16000)*2-off)
	b := make([]byte, len(raw))
	for _, track := range []string{"mic.pcm", "system.pcm"} {
		f, err := os.Open(filepath.Join(r.Value, track))
		if err != nil {
			continue
		}
		n, _ := f.ReadAt(b, off)
		f.Close()
		for i := 0; i+1 < n; i += 2 {
			x := int(int16(binary.LittleEndian.Uint16(raw[i:]))) + int(int16(binary.LittleEndian.Uint16(b[i:])))
			binary.LittleEndian.PutUint16(raw[i:], uint16(max(-32768, min(32767, x))))
		}
	}
	known, _ := voiceSamples()
	_, offline := core.Speech.(core.OfflineSpeech)
	speaker, name := r.Voices.Identify(ctx, raw, offline && core.CanEmbed(ctx), known)
	return core.F{"speaker": speaker, "name": name, "voices": r.Voices, "topics": core.LiveOutline(r.Turns)}, nil
}
func finishMeeting(ctx context.Context, dir string, r request) (string, error) {
	// Stage confirmed turns before FinishLive exposes the row to the queue.
	if core.Media != nil {
		if len(r.Turns) > 0 {
			if err := core.StageLiveTurns(dir, r.Turns, r.Enabled); err != nil {
				return "", err
			}
		}
		return core.FinishLive(ctx, dir, nil)
	}
	id, err := core.FinishLive(ctx, dir, nil)
	if err != nil || id == "" || len(r.Turns) == 0 {
		return id, err
	}
	if len(r.Topics) == 0 {
		r.Topics = core.LiveOutline(r.Turns)
	}
	if err = core.SaveLiveOutline(id, r.Topics); err != nil {
		return id, err
	}
	// A failed/interrupted preview must not prevent full recognition afterwards.
	if !r.Enabled || len(core.GetLines(id)) > 0 {
		return id, nil
	}
	rec := core.GetRec(id)
	if rec == nil {
		return id, os.ErrNotExist
	}
	var lines []core.Line
	names := map[string]string{}
	for _, t := range r.Turns {
		lines = append(lines, core.Line{Start: t.Start, End: t.End, Text: t.Text, Speaker: t.Speaker})
		if t.Speaker >= 0 && t.Name != "" {
			names[strconv.Itoa(t.Speaker)] = t.Name
		}
	}
	if err = saveLines(id, validLines(lines, rec.Duration)); err != nil {
		return id, err
	}
	return id, core.UpdateRec(id, core.F{"speakers": names})
}

func voiceSamples() (core.LiveVoices, error) {
	var voices core.LiveVoices
	data, err := os.ReadFile(filepath.Join(core.Home, "live-voices.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(data, &voices)
	return voices, err
}

// Voice samples are opt-in. Keep only acoustic features, in the app sandbox.
func voiceAction(method string, r request) (any, error) {
	bank, err := voiceSamples()
	if err != nil {
		return nil, err
	}
	if method != "voiceList" {
		name := strings.TrimSpace(r.Value)
		if name == "" {
			return nil, os.ErrInvalid
		}
		bank = slices.DeleteFunc(bank, func(v core.LiveVoice) bool { return v.Name == name })
		if method == "voiceAdd" {
			rec := core.GetRec(r.ID)
			if rec.IsSilentSample() {
				return nil, core.ErrSilentSample
			}
			if rec == nil || (rec.AudioFile != "audio.wav" && rec.AudioFile != "audio.m4a") {
				return nil, os.ErrInvalid
			}
			path := filepath.Join(core.RecDir(rec.ID), "audio.wav")
			if rec.AudioFile == "audio.m4a" {
				path, err = core.ArchivedWave(context.Background(), rec, 20)
				if err != nil {
					return nil, err
				}
				defer os.Remove(path)
			}
			f, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			pcm := make([]byte, 32000*20)
			n, _ := f.ReadAt(pcm, 44)
			vec := core.LiveSignature(pcm[:n])
			if n < 48000 || len(vec) == 0 {
				return nil, i18n.Error("录音中未识别到语音")
			}
			bank = append(bank, core.LiveVoice{Vector: vec, Count: 1, Name: name})
		}
		if err = saveLiveVoices(bank); err != nil {
			return nil, err
		}
	}
	names := []string{}
	for _, v := range bank {
		names = append(names, v.Name)
	}
	people := append([]core.Person{}, core.PeopleList()...)
	minutes := map[string]string{}
	for _, person := range people {
		minutes[person.Name] = core.Minutes(person.Seconds)
	}
	return core.F{"names": names, "people": people, "minutes": minutes}, nil
}

func saveLiveVoices(bank core.LiveVoices) error {
	data, err := json.Marshal(bank)
	if err != nil {
		return err
	}
	path := filepath.Join(core.Home, "live-voices.json")
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// Keep only the last removed signature in the session. It never crosses the
// UI bridge and undo must not replace a subsequently enrolled signature.
func (s *Session) liveVoice(method string, r request) (any, error) {
	if method == "voiceAdd" {
		if !r.Enabled {
			return nil, i18n.Error("录入后将自动识别此人，请先征得对方同意。")
		}
		result, err := voiceAction(method, r)
		if err == nil {
			s.removedVoice = nil
		}
		return result, err
	}
	bank, err := voiceSamples()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(bank, func(v core.LiveVoice) bool { return v.Name == r.Value })
	if method == "voiceDelete" && i >= 0 {
		removed := bank[i]
		if err = saveLiveVoices(slices.Delete(bank, i, i+1)); err != nil {
			return nil, err
		}
		s.removedVoice = &removed
	} else if method == "undoVoiceDelete" && i < 0 && s.removedVoice != nil && s.removedVoice.Name == r.Value {
		if err = saveLiveVoices(append(bank, *s.removedVoice)); err != nil {
			return nil, err
		}
		s.removedVoice = nil
	} else {
		return nil, os.ErrInvalid
	}
	return voiceAction("voiceList", request{})
}

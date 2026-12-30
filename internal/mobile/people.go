//go:build harmony || mobile

package mobile

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// Use the desktop voiceprint store. The live speaker bank on HarmonyOS is
// independent of this opt-in library of named samples.
func people() core.F {
	samples := map[string][]core.F{}
	for _, vid := range core.VoiceIDs() {
		if v := core.Voice(vid, nil); v != nil {
			for _, clip := range v.Samples {
				path := core.SamplePath(clip.ID)
				if clip.Source == "legacy" && clip.ID == "" {
					path = filepath.Join(core.VoiceprintDir, vid+".wav")
				}
				samples[vid] = append(samples[vid], core.F{"id": clip.ID, "label": clip.Label, "seconds": clip.Seconds, "path": path})
			}
		}
	}
	return core.F{"people": core.PeopleList(), "samples": samples, "suggestions": append([]core.Suggestion{}, core.MergeSuggestions()...), "available": core.CanEmbed(context.Background())}
}

func changePeople(method string, r request) (any, error) {
	a, b := strings.TrimSpace(r.Was), strings.TrimSpace(r.Value)
	switch method {
	case "forgetVoice":
		if b == "" || !slices.Contains(core.VoiceIDs(), b) || core.VoiceName(b) != a {
			return nil, os.ErrInvalid
		}
		return core.DeleteVoice(b)
	case "restoreVoice":
		if b == "" {
			return nil, os.ErrInvalid
		}
		return true, core.RestoreVoice(b)
	case "ignorePair":
		return true, core.DismissMerge(a, b)
	case "mergePerson", "mergePeople":
		// The PC client confirms the merge in its own dialog. A session must
		// also pass explicit confirmation, including through the legacy name.
		if a == b || (!r.Enabled && (method != "mergePerson" || Current() != nil)) {
			return nil, os.ErrInvalid
		}
		bank, err := voiceSamples()
		if err != nil {
			return nil, err
		}
		from, into := false, false
		for _, p := range core.PeopleList() {
			if p.Name == a && !p.Me {
				from = true
			}
			if p.Name == b {
				into = true
			}
		}
		if !from || !into || slices.ContainsFunc(bank, func(v core.LiveVoice) bool { return v.Name == a }) {
			return nil, i18n.Error("请选择其他人")
		}
		if !core.CanEmbed(context.Background()) && core.VoiceOf(a) != "" && core.VoiceOf(b) != "" {
			return nil, i18n.Error("此设备暂不支持")
		}
		result, err := core.MergePeople(a, b)
		if err == nil && method == "mergePerson" {
			return voiceAction("voiceList", request{})
		}
		return result, err
	}
	return nil, os.ErrInvalid
}

func changeSpeaker(method string, r request, rec *core.Recording) (any, error) {
	lines := core.GetLines(rec.ID)
	if !slices.ContainsFunc(lines, func(l core.Line) bool { return l.Speaker == r.Index }) {
		return nil, i18n.Error("原文已变化，请重试")
	}
	if method == "enroll" {
		if rec.IsSilentSample() {
			return nil, core.ErrSilentSample
		}
		if !r.Enabled {
			return nil, i18n.Error("录入后将自动识别此人，请先征得对方同意。")
		}
		if !core.CanEmbed(context.Background()) {
			return nil, i18n.Error("此设备暂不支持")
		}
		return core.AddVoiceFromSpeaker(r.Value, rec.ID, r.Index)
	}
	return core.RenameSpeaker(rec.ID, r.Index, r.Value)
}

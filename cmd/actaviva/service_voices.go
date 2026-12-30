package main

// People and the voiceprint library, for the 声纹 page and the voices of a
// recording.

import (
	"actaviva/internal/i18n"
	"context"
	"encoding/base64"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

// PeopleChanged is sent when people, their avatars or voiceprints change.
var PeopleChanged = mygo.NewEvent[string]("people:changed")

// VoiceJobChanged is sent at every step of 在旧录音里认人.
var VoiceJobChanged = mygo.NewEvent[core.VoiceJob]("voices:job")

func peopleChanged() { _ = PeopleChanged.Broadcast("") }

// People lists everyone heard in the library and everyone whose voice is remembered.
func (Library) People() []core.Person { return core.PeopleList() }

// Person is everything about one person: their recordings, voiceprint and its clips.
func (Library) Person(name string) (core.PersonDetail, error) { return core.PersonInfo(name) }

// RenamePerson renames someone in every recording, note and to-do; a name
// someone else has merges the two.
func (Library) RenamePerson(old, new string) (int, error) {
	n, err := core.RenamePerson(old, new)
	peopleChanged()
	return n, err
}

// MergeSuggestions are people who may be one person.
func (Library) MergeSuggestions() []core.Suggestion { return core.MergeSuggestions() }

// DismissMerge says two people are not one, so they aren't suggested again.
func (Library) DismissMerge(a, b string) error {
	err := core.DismissMerge(a, b)
	peopleChanged()
	return err
}

// MergePeople makes from and into one person, called into: one voiceprint
// of both their clips, and into's name everywhere.
func (Library) MergePeople(from, into string) (core.MergeResult, error) {
	res, err := core.MergePeople(from, into)
	peopleChanged()
	return res, err
}

// consent asks before a new voice joins the shared voiceprint library.
func consent(ctx context.Context, name string) (bool, error) {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: mygo.CallerWindow(ctx), Message: tr("录入「%s」的声纹？", name),
		Detail: tr("录入后将自动识别此人，请先征得对方同意。"), Buttons: []string{tr("取消"), tr("录入")}})
	return err == nil && res.Button == 1, err
}

// SpeakerRow is one voice of a recording, to remember it by.
type SpeakerRow struct {
	RecID      string  `json:"rec_id"`
	Title      string  `json:"title"`
	RecordedAt string  `json:"recorded_at"`
	Speaker    int     `json:"speaker"`
	Name       string  `json:"name"`
	Seconds    float64 `json:"seconds"`
}

// Speakers are the voices of recordings with audio that speak 20 seconds or
// more, the newest recording first and its most talkative voice first.
func (Library) Speakers() []SpeakerRow {
	owner := core.LoadSettings().OwnerName
	talk := map[string]map[int]float64{}
	rows, _ := core.DB.Q("SELECT rec_id, speaker, sum(end-start) AS s FROM lines WHERE speaker>=0 GROUP BY rec_id, speaker")
	for _, r := range rows {
		if talk[r.S("rec_id")] == nil {
			talk[r.S("rec_id")] = map[int]float64{}
		}
		talk[r.S("rec_id")][int(r.I("speaker"))] = r.F("s")
	}
	out := []SpeakerRow{}
	for _, rec := range core.AllRecs("ORDER BY recorded_at DESC") {
		if rec.IsSilentSample() || !fileExists(filepath.Join(core.RecDir(rec.ID), "audio.m4a")) {
			continue
		}
		voices := []SpeakerRow{}
		for sp, secs := range talk[rec.ID] {
			if secs >= 20 {
				voices = append(voices, SpeakerRow{RecID: rec.ID, Title: rec.Title, RecordedAt: rec.RecordedAt, Speaker: sp,
					Name: core.SpeakerLabel(sp, rec.Speakers, owner), Seconds: secs})
			}
		}
		sort.Slice(voices, func(i, j int) bool { return voices[i].Seconds > voices[j].Seconds })
		out = append(out, voices...)
	}
	return out
}

// RememberVoice remembers a voice of a recording as name's: a new voiceprint
// (after asking), or one more clip of theirs.
func (Library) RememberVoice(ctx context.Context, recID string, speaker int, name string) (core.VoiceResult, error) {
	if core.VoiceOf(name) == "" {
		if ok, err := consent(ctx, name); !ok {
			return core.VoiceResult{}, err
		}
	}
	res, err := core.AddVoiceFromSpeaker(name, recID, speaker)
	peopleChanged()
	return res, err
}

// RememberVoiceFile remembers name's voice from an audio file of them alone,
// which the user picks; nothing when they cancel.
func (Library) RememberVoiceFile(ctx context.Context, name string) (core.VoiceResult, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: tr("选择仅有「%s」发言的录音", name),
		ButtonLabel: tr("选择"), Filters: []mygo.FileFilter{{Name: tr("录音和视频"), MIMETypes: []string{"audio/*", "video/*"}}}})
	if err != nil || len(paths) == 0 {
		return core.VoiceResult{}, err
	}
	if core.VoiceOf(name) == "" {
		if ok, err := consent(ctx, name); !ok {
			return core.VoiceResult{}, err
		}
	}
	res, err := core.AddVoiceFromFile(name, paths[0])
	peopleChanged()
	return res, err
}

// RemoveSample takes a clip off its voiceprint; it returns the voiceprint's length.
func (Library) RemoveSample(id string) (float64, error) {
	secs, err := core.RemoveSample(id)
	peopleChanged()
	return secs, err
}

// DeleteVoice moves someone's voiceprint to the trash; the token puts it back.
func (Library) DeleteVoice(name string) (string, error) {
	vid := core.VoiceOf(name)
	if vid == "" {
		return "", i18n.Error("「%s」尚未录入声纹", name)
	}
	token, err := core.DeleteVoice(vid)
	peopleChanged()
	return token, err
}

// RestoreVoice puts back a deleted voiceprint.
func (Library) RestoreVoice(token string) error {
	err := core.RestoreVoice(token)
	peopleChanged()
	return err
}

// CheckVoice tells how well someone's voiceprint tells them apart.
func (Library) CheckVoice(name string) (core.VoiceCheck, error) {
	vid := core.VoiceOf(name)
	if vid == "" {
		return core.VoiceCheck{}, i18n.Error("「%s」尚未录入声纹", name)
	}
	return core.CheckVoice(vid)
}

// Reidentify matches the voices of recordings (all for none) against the
// voiceprints in the background; VoiceJobChanged tells how it goes.
func (Library) Reidentify(ids []string) error { return core.StartReidentify(ids) }

// StopReidentify stops 认人 after the recording it is on.
func (Library) StopReidentify() { core.StopReidentify() }

// VoiceJob is how far 认人 has come.
func (Library) VoiceJob() core.VoiceJob { return core.VoiceJobState() }

// ConfirmVoice is 是 TA: the voice takes the name, and when the person has a
// voiceprint, this voice becomes one more clip of it.
func (Library) ConfirmVoice(recID string, speaker int, name string) (core.VoiceResult, error) {
	if _, err := core.RenameSpeaker(recID, speaker, name); err != nil {
		return core.VoiceResult{}, err
	}
	defer peopleChanged()
	if core.VoiceOf(name) == "" {
		return core.VoiceResult{Name: name}, nil
	}
	res, err := core.AddVoiceFromSpeaker(name, recID, speaker)
	if err != nil {
		// Too little clean speech for a clip: the name is enough.
		return core.VoiceResult{Name: name}, nil
	}
	return res, nil
}

// RejectVoice is 不是 TA: the voice loses the name its voiceprint gave it.
func (Library) RejectVoice(recID string, speaker int) error {
	err := core.RejectVoice(recID, speaker)
	peopleChanged()
	return err
}

// SetAvatar keeps someone's avatar ("" for the default).
func (Library) SetAvatar(name, avatar string) error {
	err := core.SetAvatar(name, avatar)
	peopleChanged()
	return err
}

// ChooseAvatarPhoto asks for a picture and keeps it for an avatar; it
// returns the photo's file name, "" when canceled.
func (Library) ChooseAvatarPhoto(ctx context.Context) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.CallerWindow(ctx), Title: tr("选择头像"), ButtonLabel: tr("选择"),
		Filters: []mygo.FileFilter{{Name: tr("图片"), MIMETypes: []string{"image/*"}}}})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return core.SaveAvatarPhoto(paths[0])
}

var mediaID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Loudness is how loud a recording ("rec"), a voice clip ("sample") or a
// voiceprint's own sound ("voice") is, core.LoudRate times a second, in
// base64: the page moves the speaker's mouth by it.
func (Library) Loudness(kind, id string) (string, error) {
	if !mediaID.MatchString(id) {
		return "", i18n.Error("声音样本不存在")
	}
	var src, cache string
	switch kind {
	case "rec":
		rec := core.GetRec(id)
		if rec.IsSilentSample() {
			return "", nil
		}
		src, cache = filepath.Join(core.RecDir(id), playbackFile(rec)), filepath.Join(core.RecDir(id), "loudness.bin")
	case "sample":
		src = core.SamplePath(id)
	case "voice":
		src = filepath.Join(core.VoiceprintDir, id+".wav")
	default:
		return "", i18n.Error("声音样本不存在")
	}
	levels, err := core.Loudness(src, cache)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(levels), nil
}

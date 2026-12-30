package core

// A new library's first run: a sample recording to try things on, the
// transcription this computer already has, and the guide's state (the page
// shows the guide, src/guide.ts).

import (
	"actaviva/internal/i18n"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// FreshLibrary says whether nothing was ever kept or set here. Ask it after
// Open.
func FreshLibrary() bool {
	if _, err := os.Stat(SettingsPath()); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	row, err := DB.Q1("SELECT count(*) AS n FROM recordings")
	return err == nil && row != nil && row.I("n") == 0
}

// BeginGuide marks a new library's guide as not seen yet.
func BeginGuide() error {
	_, err := UpdateSettings(func(s *Settings) { s.Guide = "new" })
	return err
}

// EndGuide keeps the guide from showing again by itself.
func EndGuide() error {
	_, err := UpdateSettings(func(s *Settings) { s.Guide = "done" })
	return err
}

// PreferOMLX has a new library transcribe with the user's oMLX when it runs
// here with a speech model; otherwise the engine in the app stays. A choice
// made meanwhile stays too.
func PreferOMLX(ctx context.Context) {
	f := detectOne(ctx, ProviderOf("omlx"))
	if !f.Up || len(f.Models.ASR) == 0 {
		return
	}
	model := f.Models.ASR[0].ID
	for _, m := range f.Models.ASR {
		if strings.HasSuffix(m.ID, ProviderOf("omlx").ASRModels[0]) {
			model = m.ID
		}
	}
	_, _ = UpdateSettings(func(s *Settings) {
		if s.Guide == "new" && (s.ASR == (ASRSettings{Provider: "builtin"}) || s.ASR == (ASRSettings{Provider: "builtin", Model: TinyModel})) {
			s.ASR = ASRSettings{Provider: "omlx", BaseURL: defaultASRBase, Model: model}
		}
	})
}

// WriteMissingNotes queues the notes of recordings that were transcribed
// while no AI service was chosen, and says how many there are.
func WriteMissingNotes() int {
	n := 0
	for _, r := range AllRecs("WHERE status='ready' AND notes_status='none'") {
		if r.Notes == nil && len(GetLines(r.ID)) > 0 && Requeue(r.ID, "notes") == nil {
			n++
		}
	}
	return n
}

// MARK: - The sample

// SampleTag is the tag the sample recording has.
const SampleTag = "示例"

// Unlike the title and tags, this source name survives edits and moves.
// Keep it extensionless so it cannot match an imported audio filename.
const sampleSource = "ActaViva-silent-sample"

// IsSilentSample distinguishes the text example from older spoken samples.
func (r *Recording) IsSilentSample() bool {
	return r != nil && r.SourceName == sampleSource
}

// ErrSilentSample protects the text when an action requires actual speech.
var ErrSilentSample = i18n.Error("示例录音无声")

var sampleNames = []string{"", "嘉慧", "浩然"} // the first is the user

var sampleScript = [...]struct {
	speaker int
	text    string
}{
	{0, "好，人齐了。今天周会咱们就定两件事儿。新官网哪天上，还有，首页那个视频，到底放不放？"},
	{1, "我这边设计稿昨天就改完了。你们看，手机上这两个按钮，现在也能排在一行了。"},
	{2, "嗯，页面做了差不多八成吧。就差那个报名表单了，我下周三能做完。"},
	{0, "那就下周五上线吧。周四咱们留一整天，从头到尾走一遍。"},
	{1, "哎，首页那个视频，我还是有点担心。昨天我在地铁上点开，等了半天。"},
	{2, "对，我特意关了无线网试了一下。用手机流量的话，放视频得多等三秒。"},
	{0, "三秒啊？那这次先不放了，换张大图吧。嘉慧，图你来挑？"},
	{1, "行啊，我下周二之前挑三张，发到群里，大家投个票。"},
	{2, "诶，还有个事儿。人家填完报名表，那个确认短信，谁来发呀？"},
	{0, "这个我去问问客服，下周一给你个准信儿。"},
	{1, "好，那视频呢？等上线以后再看？"},
	{0, "对，先跑两周，看看数据再决定。行，今天就到这儿。"},
}

// sampleNotes are the notes of the sample, its times those of the lines.
func sampleNotes(lines []Line, now time.Time, lang, owner string) *Notes {
	tr := func(text string, a ...any) string { return i18n.In(lang, text, a...) }
	at := func(i int) *float64 { t := lines[i].Start; return &t }
	point := func(text string, i int) Point { return Point{Text: tr(text), Ev: []int{i}, T: at(i)} }
	item := func(text string, ev ...int) Item { return Item{Text: tr(text), Ev: ev, T: at(ev[0])} }
	// 下周一 is the Monday after today; 下周二 and the rest follow it.
	monday := now.AddDate(0, 0, (7-int(now.Weekday()))%7+1)
	todo := func(text, who, said string, day, i int) Item {
		it := item(text, i)
		it.Owner, it.Due = who, tr("%s（%s）", tr(said), monday.AddDate(0, 0, day).Format("2006-01-02"))
		return it
	}
	return &Notes{
		Title: tr("官网上线周会"), Kind: "meeting",
		Summary: tr("定下新官网下周五上线，周四留一天检查。首页这次不放视频，换成一张大图，上线两周后看数据再决定。"),
		Topics: []Topic{
			{Start: lines[0].Start, Title: tr("上线时间"), Summary: tr("下周五上线，前一天专门检查。"), Ev: []int{0, 1, 2, 3},
				Points: []Point{point("设计稿和手机上的排版都改完了", 1), point("页面做了八成，还差报名表单", 2)}},
			{Start: lines[4].Start, Title: tr("首页放不放视频"), Summary: tr("视频会让首页打开变慢，这次先换成大图。"), Ev: []int{4, 5, 6, 7, 10, 11},
				Points: []Point{point("用手机流量打开，要多等三秒", 5), point("上线两周后看数据，再决定放不放", 11)}},
			{Start: lines[8].Start, Title: tr("报名的确认短信"), Summary: tr("还没定谁来发，先问客服。"), Ev: []int{8, 9}, Points: []Point{}},
		},
		Conclusions: []Item{item("新官网下周五上线，周四检查", 3), item("首页不放视频，用一张大图", 6)},
		Todos: []Item{
			todo("问客服，确认短信谁来发", owner, "下周一", 0, 9),
			todo("选三张首页大图，发到群里投票", tr(sampleNames[1]), "下周二之前", 1, 7),
			todo("做完报名表单", tr(sampleNames[2]), "下周三", 2, 2),
		},
		Questions: []Item{item("上线以后首页要不要放视频？", 10, 11)},
		Terms:     []Term{}, Model: SampleTag, At: NowISO(),
	}
}

// Estimate reading time in whole milliseconds so every boundary lands on
// a 16 kHz frame. Allow a short pause between speakers, none after the end.
func sampleLines(lang string) ([]Line, int) {
	lines := make([]Line, len(sampleScript))
	end := 0
	for i, turn := range sampleScript {
		text := i18n.In(lang, turn.text)
		start := end
		if i > 0 {
			start += 300
		}
		ms := 0
		if lang == i18n.En {
			ms = len(strings.Fields(text)) * 400
		} else {
			for _, c := range text {
				if unicode.IsLetter(c) || unicode.IsDigit(c) {
					ms += 200
				}
			}
		}
		end = start + max(ms, 1000)
		lines[i] = Line{Idx: i, Start: float64(start) / 1000, End: float64(end) / 1000, Speaker: turn.speaker, Conf: 1, Text: text}
	}
	return lines, end
}

// AddSample imports the chosen example once. The library lock also covers
// another process opening this library during an import.
func AddSample(ctx context.Context) (string, error) {
	lock, err := libraryLock("sample")
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if id, err := sampleID(); err != nil || id != "" {
		return id, err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	lang := i18n.Lang()
	lines, durationMS := sampleLines(lang)
	id, err := reserveRecording()
	if err != nil {
		return "", err
	}
	dir := RecDir(id)
	audio := filepath.Join(dir, "audio.wav")
	if err := saveWAV(audio, make([]byte, durationMS*16*2)); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	now := time.Now()
	owner := LoadSettings().OwnerName
	notes := sampleNotes(lines, now, lang, owner)
	speakers := map[string]string{"0": owner}
	for i := 1; i < len(sampleNames); i++ {
		speakers[fmt.Sprint(i)] = i18n.In(lang, sampleNames[i])
	}
	stages := map[string]string{}
	for _, stage := range Stages {
		stages[stage] = "done"
	}
	language := "Chinese"
	if lang == i18n.En {
		language = "English"
	}
	f := F{"id": id, "title": notes.Title, "title_locked": 1, "kind": "meeting", "status": "ready", "language": language,
		"source_name": sampleSource, "source_path": audio, "audio_file": "audio.wav", "duration": lines[len(lines)-1].End, "recorded_at": localISO(now),
		"speakers": speakers, "num_speakers": len(speakers), "stages": stages, "tags": []string{i18n.In(lang, SampleTag)},
		"notes": notes, "notes_status": "final", "notes_model": notes.Model, "notes_at": notes.At, "summary": notes.Summary}
	if err = ctx.Err(); err == nil {
		_, err = insertRec(f, lines)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	_, _ = WriteFolder(id)
	return id, nil
}

// SampleID also finds a legacy sample, including one without audio.
func SampleID() string {
	id, _ := sampleID()
	return id
}

func sampleID() (string, error) {
	row, err := DB.Q1("SELECT id FROM recordings WHERE notes_model=? OR source_name=? ORDER BY created_at LIMIT 1", SampleTag, sampleSource)
	return row.S("id"), err
}

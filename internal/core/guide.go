package core

// A new library's first run: a sample recording to try things on, the
// transcription this computer already has, and the guide's state (the page
// shows the guide, src/guide.ts).

import (
	"actaviva/internal/i18n"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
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

// The sample is a made-up weekly meeting. Its voices are the user's own
// Mac's, spoken when it is made: Apple licenses the system's voices for use
// on the Mac they came with, not to be shipped as recordings.
var sampleVoices = [][]string{
	{"Reed (Chinese (China mainland))", "Eddy (Chinese (China mainland))", "Tingting"},
	{"Tingting", "Shelley (Chinese (China mainland))"},
	{"Rocko (Chinese (China mainland))", "Grandpa (Chinese (China mainland))", "Tingting"},
}

// In English other voices read other words.
var sampleVoicesEN = [][]string{
	{"Samantha", "Reed (English (US))"},
	{"Flo (English (US))", "Karen", "Samantha"},
	{"Daniel", "Eddy (English (US))", "Samantha"},
}

var sampleNames = []string{"", "嘉慧", "浩然"} // the first is the user

var sampleScript = []struct {
	speaker int
	text    string
}{
	{0, "人都到了，我们开始吧。今天定两件事：新官网哪天上线，还有首页要不要放视频。"},
	{1, "设计稿昨天改完了，手机上的排版也调好了。"},
	{2, "页面我做了八成，还差报名表单，下周三能做完。"},
	{0, "那就定下周五上线，周四留一天专门检查。"},
	{1, "首页的视频我有点担心，放上去，打开会变慢。"},
	{2, "我测过，用手机流量打开，要多等三秒。"},
	{0, "那这次先不放，换成一张大图。嘉慧，图你来选？"},
	{1, "可以，我下周二之前选三张，发到群里大家投票。"},
	{2, "还有个问题，报名的人多了，确认短信谁来发？"},
	{0, "这个我去问一下客服，下周一给你答复。"},
	{1, "好，那视频等上线以后再说？"},
	{0, "对，上线两周以后看看数据，再决定放不放。今天就到这。"},
}

// sampleNotes are the notes of the sample, its times those of the lines.
func sampleNotes(lines []Line, now time.Time) *Notes {
	at := func(i int) *float64 { t := lines[i].Start; return &t }
	point := func(text string, i int) Point { return Point{Text: tr(text), Ev: []int{i}, T: at(i)} }
	item := func(text string, ev ...int) Item { return Item{Text: tr(text), Ev: ev, T: at(ev[0])} }
	owner := LoadSettings().OwnerName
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
			{Start: lines[4].Start, Title: tr("首页放不放视频"), Summary: tr("视频会让首页打开变慢，这次先换成大图。"), Ev: []int{4, 5, 6, 10, 11},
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

const sampleRate, sampleGap = 22050, 0.45

// speakSample speaks the script with the Mac's voices, and returns the
// joined samples and where each line is; no samples where there is no voice.
func speakSample(ctx context.Context) ([]byte, []Line) {
	pieces := make([][]byte, len(sampleScript))
	voices := sampleVoices
	if i18n.Lang() == i18n.En {
		voices = sampleVoicesEN
	}
	if tmp, err := os.MkdirTemp("", "actaviva-sample"); err == nil && runtime.GOOS == "darwin" {
		defer os.RemoveAll(tmp)
		var wg sync.WaitGroup
		slots := make(chan struct{}, 4)
		for i, l := range sampleScript {
			wg.Add(1)
			go func() {
				defer wg.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				path := filepath.Join(tmp, fmt.Sprintf("%d.wav", i))
				for _, voice := range voices[l.speaker] {
					if exec.CommandContext(ctx, "say", "-v", voice, "-o", path, fmt.Sprintf("--data-format=LEI16@%d", sampleRate), tr(l.text)).Run() != nil {
						continue
					}
					w, err := openPCM(path)
					if err != nil {
						continue
					}
					b, err := w.read(0, w.frames)
					w.f.Close()
					// A voice that isn't there, or reads no Chinese, says next to nothing.
					if err == nil && len(b) > 2*sampleRate {
						pieces[i] = b
						return
					}
				}
			}()
		}
		wg.Wait()
	}
	silent := false
	for _, p := range pieces {
		silent = silent || p == nil
	}
	var joined []byte
	lines := make([]Line, len(sampleScript))
	at := 0.0
	for i, l := range sampleScript {
		length := float64(nameLen(tr(l.text))) * 0.2 // about how fast one talks
		if !silent {
			length = float64(len(pieces[i])/2) / sampleRate
			joined = append(joined, pieces[i]...)
			joined = append(joined, make([]byte, 2*int(math.Round(sampleGap*sampleRate)))...)
		}
		lines[i] = Line{Idx: i, Start: round3(at), End: round3(at + length), Speaker: l.speaker, Conf: 1, Text: tr(l.text)}
		at += length + sampleGap
	}
	return joined, lines
}

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

var sampleMu sync.Mutex

// AddSample adds the sample recording, unless it is there, and returns its id.
func AddSample(ctx context.Context) (string, error) {
	sampleMu.Lock()
	defer sampleMu.Unlock()
	if id := SampleID(); id != "" {
		return id, nil
	}
	sound, lines := speakSample(ctx)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	id, err := reserveRecording()
	if err != nil {
		return "", err
	}
	now := time.Now()
	dir := RecDir(id)
	notes := sampleNotes(lines, now)
	f := F{"id": id, "title": notes.Title, "title_locked": 1, "kind": "meeting", "status": "ready", "language": LoadSettings().Language,
		"source_name": notes.Title, "source_path": "", "duration": lines[len(lines)-1].End, "recorded_at": localISO(now), "num_speakers": len(sampleNames)}
	stages := map[string]string{}
	for _, s := range Stages {
		stages[s] = "done"
	}
	if len(sound) > 0 {
		wav := filepath.Join(dir, "sample.wav")
		defer os.Remove(wav)
		audio := filepath.Join(dir, "audio.m4a")
		err := os.WriteFile(wav, wavBytes(sound, sampleRate, 0, 0), 0o600)
		if err == nil {
			err = toM4A(ctx, wav, audio, 64)
		}
		if err != nil {
			logf("the sample has no sound: %v", err)
		} else {
			f["audio_file"], f["source_path"] = "audio.m4a", audio
		}
	}
	if f["source_path"] == "" {
		for _, s := range []string{"transcribe", "diarize", "identify", "merge"} {
			stages[s] = "imported"
		}
	}
	f["stages"] = stages
	fail := func(err error) (string, error) {
		_ = DeleteRec(id)
		return "", err
	}
	if _, err := InsertRec(f); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	if err := ReplaceLines(id, lines); err != nil {
		return fail(err)
	}
	speakers := map[string]string{"0": LoadSettings().OwnerName}
	for i := 1; i < len(sampleNames); i++ {
		speakers[fmt.Sprint(i)] = tr(sampleNames[i])
	}
	if err := UpdateRec(id, F{"speakers": speakers, "notes": notes, "notes_status": "final", "notes_model": notes.Model, "notes_at": notes.At, "summary": notes.Summary}); err != nil {
		return fail(err)
	}
	if err := errors.Join(IndexNotes(id), SyncTodos(id)); err != nil {
		return fail(err)
	}
	if _, err := SetTags(id, []string{tr(SampleTag)}); err != nil {
		return fail(err)
	}
	changed(id)
	return id, nil
}

// SampleID is the sample recording in the library, or "".
func SampleID() string {
	for _, r := range AllRecs("WHERE notes_model=? ORDER BY created_at LIMIT 1", SampleTag) {
		return r.ID
	}
	return ""
}

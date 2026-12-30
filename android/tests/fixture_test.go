//go:build mobile

package tests

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// This generates invented data and a test tone outside the APK. No bundled voices.
func TestAndroidFixture(t *testing.T) {
	dir := os.Getenv("ACTAVIVA_ANDROID_FIXTURE")
	if dir == "" {
		t.Skip("use android/tests/run.sh")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	core.Home = filepath.Join(dir, "library")
	core.VoiceprintDir = filepath.Join(core.Home, "voices")
	must(os.Mkdir(core.Home, 0700))
	i18n.Set(i18n.Hans)
	must(core.Open())
	defer core.Close()
	must(core.EndGuide())
	_, err := core.NewFolder("", "项目")
	must(err)
	now := time.Now().Add(-48 * time.Hour)
	pending, err := core.NewLive(core.LiveMeta{PCM16: true, Microphone: true, Title: "图书馆周末开放讨论", Folder: "项目", Started: now.Format(time.RFC3339)})
	must(err)
	raw := make([]byte, 32000*36)
	for i := 0; i < len(raw); i += 2 {
		binary.LittleEndian.PutUint16(raw[i:], uint16(int16(math.Sin(float64(i)*.03)*9000)))
	}
	must(os.WriteFile(filepath.Join(pending, "mic.pcm"), raw, 0600))
	id, err := core.FinishLive(context.Background(), pending, nil)
	must(err)
	sentences := []string{"今天先确认周末开放的时间，再讨论自习区的座位。", "周六延长到晚上九点，周日还是六点闭馆。", "靠窗那排可以增加十二个座位，留出两条通道。", "我会在周五前更新入口处的时间表。", "先试行两周，再看读者怎么反馈。"}
	var lines []core.Line
	for i, text := range sentences {
		lines = append(lines, core.Line{Idx: i, Start: float64(7 * i), End: float64(7*i + 6), Speaker: 1 + i%2, Text: text})
	}
	must(core.ReplaceLines(id, lines))
	notes := core.Notes{Summary: "周六开放至晚上九点，自习区增加十二个座位。试行两周后收集读者反馈。"}
	var mapItems []core.LiveBranch
	for i, title := range []string{"周末开放时间", "自习区调整", "试行与反馈"} {
		branch := core.LiveBranch{Title: title}
		topic := core.Topic{Title: title, Start: lines[2*i].Start, Ev: []int{2 * i}}
		for j := 2 * i; j < min(2*i+2, len(lines)); j++ {
			branch.Points = append(branch.Points, core.LivePoint{Index: j, Start: lines[j].Start, Text: lines[j].Text})
			topic.Points = append(topic.Points, core.Point{Text: lines[j].Text, Ev: []int{j}, T: &lines[j].Start})
		}
		notes.Topics = append(notes.Topics, topic)
		mapItems = append(mapItems, branch)
	}
	must(core.UpdateRec(id, core.F{"kind": "meeting", "summary": notes.Summary, "notes": notes, "notes_status": "final", "speakers": map[string]string{"1": "嘉慧", "2": "浩然"}}))
	must(core.SaveLiveOutline(id, mapItems))
	for i, rec := range [][3]string{{"城市声音采集", "lecture", "比较街巷和公园的声音，记录空间怎样改变听感。"}, {"读书会选题", "memo", "下一次读短篇集，每人分享一段喜欢的文字。"}, {"Studio 访谈", "interview", "从初稿到成片，聊聊剪辑和配音。"}, {"摄影课笔记", "lecture", "观察下午三点的光线，比较窗边的两组静物。"}, {"冬季展览筹备", "meeting", "周五之前确认展板和灯光的位置。"}, {"校园导览", "memo", "从东门沿小路经过操场，再到图书馆。"}} {
		when := now.AddDate(0, -1-i/4, -i)
		_, err = core.ImportLines(core.F{"title": rec[0], "kind": rec[1], "recorded_at": when.Format(time.RFC3339), "duration": 200 + i*101, "summary": rec[2], "status": "ready", "notes": core.Notes{Summary: rec[2]}}, []core.Line{{Text: rec[2], Speaker: -1, End: 6}})
		must(err)
	}
	must(os.WriteFile(filepath.Join(core.Home, ".home"), []byte(core.Home), 0600))
}

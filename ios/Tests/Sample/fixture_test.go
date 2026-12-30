//go:build mobile && darwin

// Package sample creates a disposable library for the simulator, never app resources.
package sample

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

func TestFixture(t *testing.T) {
	root := os.Getenv("ACTAVIVA_SAMPLE_DIR")
	if root == "" {
		t.Skip("run ios/Tests/Sample/run.sh to make the simulator fixture")
	}
	core.Home = filepath.Join(root, "Fixture")
	core.VoiceprintDir = filepath.Join(core.Home, "voiceprints")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.Mkdir(core.Home, 0700)) // never reuse an existing library
	i18n.Set(i18n.Hans)
	check(core.Open())
	defer core.Close()
	id, err := core.AddSample(context.Background())
	check(err)
	if rec := core.GetRec(id); rec == nil || !rec.IsSilentSample() || rec.AudioFile != "audio.wav" {
		t.Fatal("the silent sample has no playback audio")
	}
	_, err = core.NewFolder("", "项目")
	check(err)
	_, err = core.NewFolder("", "学习")
	check(err)
	items := []struct{ title, kind, summary string }{
		{"图书馆开放时间访谈", "interview", "读者希望周末延长开放时间，增加安静的自习座位。"},
		{"城市声音采集", "lecture", "比较街巷和公园的声音，记录空间怎样改变听感。"},
		{"读书会选题", "memo", "下次读书会选一本短篇集，每人分享一个喜欢的段落。"},
		{"冬季展览筹备", "meeting", "入口处留出休息区，周五前确认展板与灯光的位置。"},
		{"配音修改意见", "call", "开场的旁白慢一点，结尾多留两秒空白。"},
		{"设计评审", "meeting", "先看手机上的排版，下一版再调整平板的双栏阅读。"},
		{"摄影课笔记", "lecture", "观察不同时间窗边的光线，固定焦距拍摄同一组静物。"},
		{"播客剪辑", "memo", "保留开头的脚步声，删掉两段重复的提问。"},
		{"新书分享会", "meeting", "确定场地、座位和签到流程，预留十分钟提问。"},
		{"校园导览", "memo", "从东门出发，沿小路经过操场，最后到图书馆。"},
		{"校刊采访", "interview", "编辑分享了从收稿到印刷的全过程。"},
		{"速写课", "lecture", "先抓住轮廓，再描绘细节。"},
		{"场地预约", "call", "周六上午布置会场，下午两点开始。"},
		{"活动复盘", "meeting", "下次提前开放报名，给候补读者发送提醒。"},
	}
	for i, item := range items {
		date := time.Now().Add(-time.Duration(14+i*38) * time.Hour)
		if i >= 6 {
			date = date.AddDate(0, -1, 0)
		}
		fields := core.F{"title": item.title, "kind": item.kind, "summary": item.summary, "recorded_at": date.Format(time.RFC3339),
			"duration": 203 + i*171, "notes": core.Notes{Summary: item.summary}, "notes_status": "final", "status": "ready"}
		_, err := core.ImportLines(fields, []core.Line{{Speaker: -1, End: 6, Text: item.summary}})
		check(err)
	}
	check(os.WriteFile(filepath.Join(core.Home, ".home"), []byte(core.Home), 0600))
	core.Close()
	// Keep the confirmed home and notes fixtures unchanged. Use a separate
	// copy for map navigation, edits, and local-only model responses.
	for _, name := range []string{"Features", "Voices"} {
		core.Home = filepath.Join(root, name)
		core.VoiceprintDir = filepath.Join(core.Home, "voiceprints")
		check(os.CopyFS(core.Home, os.DirFS(filepath.Join(root, "Fixture"))))
		check(core.Open())
		if name == "Features" {
			lines := core.GetLines(id)
			var turns []core.LiveLine
			for _, line := range lines {
				turns = append(turns, core.LiveLine{Index: line.Idx, Start: line.Start, End: line.End, Speaker: line.Speaker, Text: line.Text})
			}
			turns[0].Text = "今天讨论一下官网上线。"
			turns[4].Text = "接下来讨论一下首页视频。"
			turns[8].Text = "接下来讨论一下确认短信。"
			check(core.SaveLiveOutline(id, core.LiveOutline(turns)))
		} else {
			// Create a non-sample synthetic recording with audible tones for enrollment;
			// the silent sample remains in the library so enrollment must exclude it.
			wav := filepath.Join(t.TempDir(), "voices.wav")
			b := make([]byte, 44+2*16000*60)
			copy(b, "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x00\x7d\x00\x00\x02\x00\x10\x00data\x00\x00\x00\x00")
			binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
			binary.LittleEndian.PutUint32(b[40:], uint32(len(b)-44))
			for i := 0; i < 16000*60; i++ {
				phase := float64(i) * 2 * math.Pi / 16000
				v := math.Sin(200*phase + 30*math.Sin(3*phase))
				binary.LittleEndian.PutUint16(b[44+i*2:], uint16(int16(v*10000)))
			}
			check(os.WriteFile(wav, b, 0600))
			voiceID, err := core.ImportWave(wav, "合成会议", "")
			check(err)
			check(core.UpdateRec(voiceID, core.F{"speakers": map[string]string{"1": "嘉慧", "2": "浩然"}}))
			check(core.ReplaceLines(voiceID, []core.Line{{Start: 0, End: 26, Speaker: 1, Text: "周五上线。"}, {Idx: 1, Start: 28, End: 56, Speaker: 2, Text: "周四检查。"}}))
		}
		core.Close()
	}
	core.Home = filepath.Join(root, "Long")
	core.VoiceprintDir = filepath.Join(core.Home, "voiceprints")
	check(os.Mkdir(core.Home, 0700))
	check(core.Open())
	lines := make([]core.Line, 2000)
	for i := range lines {
		lines[i] = core.Line{Speaker: i % 2, Start: float64(i) * 3.6, End: float64(i+1) * 3.6, Text: fmt.Sprintf("第 %d 段。周五开放报名，周四检查表单和确认短信。", i+1)}
	}
	_, err = core.ImportLines(core.F{"title": "两小时原文", "duration": 7200, "status": "ready"}, lines)
	check(err)
}

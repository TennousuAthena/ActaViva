//go:build harmony || mobile

package mobile

import (
	"actaviva/internal/core"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureKeepsOnlyCompleteTranscripts(t *testing.T) {
	a := launch(t, t.TempDir(), &app{mediaOnly: true})
	for _, mode := range []string{"complete", "failed", "gap", "recovered"} {
		var dir, id string
		a.call("start", core.F{"mic": true}, &dir)
		raw := make([]byte, 64000)
		for i := range raw {
			raw[i] = byte(i)
		}
		if err := os.WriteFile(filepath.Join(dir, "mic.pcm"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		turns := []core.LiveLine{{End: 1, Text: "Discuss the opening date", Name: "嘉慧"}, {Index: 1, Start: 1, End: 2, Text: "Open on Friday", Speaker: 1, Name: "浩然"}}
		if mode == "gap" {
			if err := os.WriteFile(filepath.Join(dir, "interruptions.json"), []byte("[{\"frame\":16000}]"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "recovered" {
			if err := core.StageLiveTurns(dir, turns, true); err != nil {
				t.Fatal(err)
			}
			a.call("finish", core.F{"value": dir}, &id)
		} else {
			a.call("finish", core.F{"value": dir, "turns": turns, "enabled": mode != "failed"}, &id)
		}
		got := a.until(id, "ready")
		rec := core.GetRec(id)
		var saved struct {
			Preview []core.LiveLine
			Topics  []core.LiveBranch
		}
		a.call("detail", core.F{"id": id}, &saved)
		if len(saved.Topics) == 0 || got.Audio == "" {
			t.Fatal(mode, "map or audio missing")
		}
		if mode == "failed" || mode == "gap" {
			if len(got.Lines) != 0 || len(saved.Preview) != 2 || !waitingForASR(rec) {
				t.Fatal(mode, "partial preview escaped into transcript", got, saved)
			}
		} else if len(got.Lines) != 2 || rec.Speakers["1"] != "浩然" || len(saved.Preview) != 0 || rec.Stages["transcribe"] != "imported" {
			t.Fatal(mode, "saved transcript lost", rec, got)
		}
	}
}

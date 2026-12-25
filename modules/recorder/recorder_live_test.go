package recorder

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestRecordsAProcess records afplay playing speech, kept off the speakers,
// as the system's track. It needs the permission to record other apps'
// sound, so it runs only with ACTAVIVA_RECORDER_LIVE=1.
func TestRecordsAProcess(t *testing.T) {
	if os.Getenv("ACTAVIVA_RECORDER_LIVE") == "" {
		t.Skip("set ACTAVIVA_RECORDER_LIVE=1 to record for real")
	}
	r, err := NewRecorder()
	if err != nil {
		t.Fatal(err)
	}
	logs := r.OnLog(func(line string) { t.Log(line) })
	defer logs.Close()
	if a := r.Access(); a.System != Granted {
		t.Skipf("may not record other apps here: %+v", a)
	}
	dir := t.TempDir()
	speech := filepath.Join(dir, "speech.aiff")
	clip := filepath.Join(dir, "clip.m4a")
	if out, err := exec.Command("say", "-o", speech, "今天的会先说发布时间，再说测试。").CombinedOutput(); err != nil {
		t.Fatalf("say: %v %s", err, out)
	}
	// Silence first: the tap mutes the player before it has anything to say.
	if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-i", speech, "-af", "adelay=1500:all=1", clip).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	player := exec.Command("afplay", clip)
	if err := player.Start(); err != nil {
		t.Fatal(err)
	}
	defer player.Process.Kill()
	time.Sleep(400 * time.Millisecond)

	folder := filepath.Join(dir, "rec")
	if err := r.Start(Options{Folder: folder, System: true, OnlyPIDs: []int{player.Process.Pid}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Start(Options{Folder: folder, System: true}); err == nil {
		t.Fatal("a second session started")
	}
	loudest := 0.0
	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) {
		s := r.State()
		if !s.Recording || !s.System.On {
			t.Fatalf("state %+v", s)
		}
		loudest = max(loudest, s.System.Level)
		time.Sleep(200 * time.Millisecond)
	}
	res, err := r.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Stop(); err == nil {
		t.Fatal("stopped twice")
	}
	t.Logf("result %+v, loudest %.3f", res, loudest)
	if keep := os.Getenv("ACTAVIVA_RECORDER_KEEP"); keep != "" {
		_ = exec.Command("cp", res.System, keep).Run()
	}
	if res.System == "" || !res.SystemHeard || loudest < 0.01 {
		t.Fatalf("heard nothing: %+v loudest %.3f", res, loudest)
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", res.System).Output()
	if err != nil {
		t.Fatal(err)
	}
	d, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if d < res.Seconds-1 || d > res.Seconds+1 {
		t.Fatalf("the file has %.2f s, the session %.2f s", d, res.Seconds)
	}
}

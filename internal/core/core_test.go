package core

import (
	"actaviva/internal/i18n"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func testLines(n int) []Line {
	out := make([]Line, n)
	for i := range out {
		out[i] = Line{Idx: i, Start: float64(i) * 10, End: float64(i)*10 + 8, Speaker: -1, Text: fmt.Sprintf("line %d", i+1)}
	}
	return out
}

func TestCiteSingleRecording(t *testing.T) {
	lines := testLines(30)
	text, refs := Cite("A [L3] B【L5-L7】 C [L3, L12] D [R1 L2] E [链接]", nil, func(string) []Line { return lines })
	want := "A [[cite:L3]] B[[cite:L5]] C [[cite:L3,L12]] D [R1 L2] E [链接]"
	if text != want {
		t.Fatalf("got %q", text)
	}
	if refs["L12"].T == nil || *refs["L12"].T != 110 {
		t.Fatalf("L12 time %+v", refs["L12"])
	}
}

func TestCiteLibraryAndBareAliases(t *testing.T) {
	lines := testLines(30)
	recs := map[string]*Recording{"R1": {ID: "a", Title: "T1"}, "R5": {ID: "b", Title: "T5"}}
	text := LinkBareAliases("上次（R5）说过，R1 也提到 [[cite:L3]]，ResNet R50 不算", recs)
	if text != "上次[R5]说过，[R1] 也提到 [[cite:L3]]，ResNet R50 不算" {
		t.Fatalf("bare aliases: %q", text)
	}
	out, refs := Cite(text, recs, func(string) []Line { return lines })
	if out != "上次[[cite:R5]]说过，[[cite:R1]] 也提到 [[cite:L3]]，ResNet R50 不算" || refs["R5"].RecID != "b" {
		t.Fatalf("got %q %+v", out, refs)
	}
}

func TestCiteFullWidthBrackets(t *testing.T) {
	lines := testLines(120)
	recs := map[string]*Recording{"R2": {ID: "b", Title: "T2"}}
	out, _ := Cite("答应了［R2 L6-L10］，还有［R2 L77-L78, L95］", recs, func(string) []Line { return lines })
	if out != "答应了[[cite:R2:L6]]，还有[[cite:R2:L77,R2:L95]]" {
		t.Fatalf("got %q", out)
	}
}

func TestEvidenceRangesAndBounds(t *testing.T) {
	if got := Evidence([]any{"L3", "L5-L7", "L99"}, 10); !reflect.DeepEqual(got, []int{2, 4, 5, 6}) {
		t.Fatalf("got %v", got)
	}
	if got := Evidence("L2", 10); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("got %v", got)
	}
	if got := Evidence([]any{float64(4)}, 10); !reflect.DeepEqual(got, []int{3}) {
		t.Fatalf("numbers: %v", got)
	}
}

func TestParseMapsEvidenceToTimes(t *testing.T) {
	times := []float64{0, 30, 60, 90}
	data := map[string]any{"title": "「组会」", "kind": "Meeting", "summary": "讨论了实验。",
		"topics": []any{map[string]any{"title": "实验", "summary": "s", "evidence": []any{"L3"},
			"points": []any{map[string]any{"text": "p", "evidence": []any{"L2"}}, "plain"}}},
		"todos": []any{map[string]any{"text": "跑实验", "owner": "我", "due": "null", "evidence": []any{"L4"}}}}
	n := ParseNotes(data, times, 0)
	if n == nil || n.Title != "组会" || n.Kind != "meeting" {
		t.Fatalf("parse: %+v", n)
	}
	if n.Topics[0].Start != 30 || len(n.Topics[0].Points) != 2 || n.Topics[0].Points[1].T != nil {
		t.Fatalf("topic: %+v", n.Topics[0])
	}
	if *n.Todos[0].T != 90 || n.Todos[0].Due != "" || n.Todos[0].Owner != "我" {
		t.Fatalf("todo: %+v", n.Todos[0])
	}
	if ParseNotes(map[string]any{"title": "x"}, times, 0) != nil {
		t.Fatal("notes without summary or topics should be dropped")
	}
}

func TestLongRecordingsSplitInParts(t *testing.T) {
	lines := make([]Line, 150)
	for i := range lines {
		lines[i] = Line{Start: float64(i) * 60, End: float64(i)*60 + 50}
	}
	parts := Parts(lines, 100, 60)
	if len(parts) != 3 || parts[0][0] != 0 || parts[2][1] != 150 {
		t.Fatalf("parts %v", parts)
	}
	if got := Parts(lines[:90], 100, 60); len(got) != 1 {
		t.Fatalf("short recording split: %v", got)
	}
}

func TestThinnedJoinsShortestNeighbours(t *testing.T) {
	topics := []Topic{{Start: 0, Title: "a"}, {Start: 100, Title: "b"}, {Start: 110, Title: "c"}, {Start: 400, Title: "d"}}
	out := thinned(topics, 3, 600)
	if len(out) != 3 || out[0].Title != "a / b" {
		t.Fatalf("thinned %+v", out)
	}
}

func TestPinyinAndHomophones(t *testing.T) {
	if got := PinyinKey("Jiahui 说的"); got != "jiahuishuode" {
		t.Fatalf("got %q", got)
	}
	if PinyinKey("嘉慧") != PinyinKey("家辉") || PinyinKey("嘉慧") != "jiahui" {
		t.Fatal("homophones should share a key")
	}
	if got := HomophoneSpans("你最终家辉，哎", PinyinKey("嘉慧")); !reflect.DeepEqual(got, []Span{{3, 5}}) {
		t.Fatalf("spans %v", got)
	}
	if got := TextSpans("Ground truth 和 ground", "ground"); !reflect.DeepEqual(got, []Span{{0, 6}, {15, 21}}) {
		t.Fatalf("text spans %v", got)
	}
}

func TestExpandKnownForms(t *testing.T) {
	groups := [][]string{{"浩然", "好然", "昊然"}, {"nnU-Net", "N U Net"}}
	if got := Expand("浩然", groups); !reflect.DeepEqual(got, []string{"浩然", "好然", "昊然"}) {
		t.Fatalf("got %v", got)
	}
	if got := Expand("5090", nil); !reflect.DeepEqual(got, []string{"5090", "五零九零"}) {
		t.Fatalf("digits %v", got)
	}
}

func TestSafeFilename(t *testing.T) {
	if got := SafeFilename(`a/b:c*?"<>|#^[]  d.`); got != "a b c d" {
		t.Fatalf("got %q", got)
	}
}

func TestReplaceNameKeepsLongerLabels(t *testing.T) {
	got := replaceName("说话人1和说话人12，说话人1。", "说话人1", "老周")
	if got != "老周和说话人12，老周。" {
		t.Fatalf("got %q", got)
	}
	if got := replaceName("Kai 和 Kais", "Kai", "凯"); got != "凯 和 凯s" {
		t.Fatalf("names without a number replace as before: %q", got)
	}
}

func TestTodoSpot(t *testing.T) {
	at := 20.04
	if todoSpot(&at, "[3,4]") != "20.0|[3,4]" || todoSpot(nil, "[]") != "-|[]" {
		t.Fatalf("spots %q %q", todoSpot(&at, "[3,4]"), todoSpot(nil, "[]"))
	}
}

func TestUnquoteMe(t *testing.T) {
	n := UnquoteMe(&Notes{Summary: "Kai、浩然和‘我’讨论，“我”下周给出想法", Todos: []Item{{Text: `把链接发给"我"`}}})
	if n.Summary != "Kai、浩然和我讨论，我下周给出想法" || n.Todos[0].Text != "把链接发给我" {
		t.Fatalf("got %q / %q", n.Summary, n.Todos[0].Text)
	}
	if UnquoteMeIn("随后“我”介绍") != "随后我介绍" {
		t.Fatal("text")
	}
}

func TestFailureText(t *testing.T) {
	if got := failureText("transcribe", fmt.Errorf("运行 transcribe.py 失败：exit status 1\nTraceback ...")); got != "转写失败" {
		t.Fatalf("program output: %q", got)
	}
	if got := failureText("notes", &LLMError{"大模型的 API Key 无效"}); got != "生成纪要失败：大模型的 API Key 无效" {
		t.Fatalf("ai reason: %q", got)
	}
	if got := failureText("prepare", i18n.Error("找不到原文件")); got != "准备音频失败：找不到原文件" {
		t.Fatalf("plain words: %q", got)
	}
	if got := failureText("transcribe", i18n.Error("录音中未识别到语音")); got != "转写失败：录音中未识别到语音" {
		t.Fatalf("a step's own words: %q", got)
	}
	if got := failureText("transcribe", i18n.Error("转写失败：%s", asrReason("transcription request failed: HTTP 401 from the service: {}"))); got != "转写失败：API Key 无效" {
		t.Fatalf("a service's status: %q", got)
	}
	i18n.Set(i18n.En)
	defer i18n.Set(i18n.Hans)
	if got := failureText("transcribe", i18n.Error("录音中未识别到语音")); got != "Transcribing failed: No speech was found in the recording" {
		t.Fatalf("in English: %q", got)
	}
}

// What a library keeps doesn't change with the language: a voice named in
// one is found by what another calls it.
func TestNamesInOtherLanguages(t *testing.T) {
	i18n.Set(i18n.En)
	defer i18n.Set(i18n.Hans)
	if got := SpeakerLabel(2, nil, "Me"); got != "Speaker 3" {
		t.Fatalf("label %q", got)
	}
	for _, name := range []string{"Speaker 3", "说话人3", "說話者3", "未识别", "未知", ""} {
		if !isNobody(name) {
			t.Errorf("%q is taken for a person", name)
		}
	}
	if !isCalled("说话人3", 2, nil, "Me") || isCalled("说话人2", 2, nil, "Me") || !isCalled("Emma", 1, map[string]string{"1": "Emma"}, "Me") {
		t.Error("a voice isn't found by its label in another language")
	}
	if KindName("meeting") != "Meeting" || kindID("Meeting") != "meeting" {
		t.Errorf("kind %q %q", KindName("meeting"), kindID("Meeting"))
	}
}

func TestMixTracksAndSound(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	gen := func(name, src string) string {
		p := filepath.Join(dir, name)
		if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", src, "-ac", "1", "-c:a", "aac", p).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		return p
	}
	system := gen("system.aac", "sine=frequency=440:duration=3:sample_rate=48000")
	mic := gen("mic.aac", "sine=frequency=880:duration=2:sample_rate=16000")
	quiet := gen("quiet.aac", "anullsrc=r=48000:cl=mono:d=2")
	ctx := context.Background()
	if !hasSound(ctx, system) || hasSound(ctx, quiet) {
		t.Fatal("sound told wrong")
	}
	out := filepath.Join(dir, "录音 12月25日 10:00.m4a")
	if err := mixTracks(ctx, []string{system, mic}, out); err != nil {
		t.Fatal(err)
	}
	if d := ProbeDuration(out); d < 2.9 || d > 3.2 || !hasSound(ctx, out) {
		t.Fatalf("mixed: %.2f s", d)
	}
	one := filepath.Join(dir, "one.m4a")
	if err := mixTracks(ctx, []string{mic}, one); err != nil || ProbeDuration(one) < 1.9 {
		t.Fatalf("one track: %v %.2f", err, ProbeDuration(one))
	}
	if got := LiveTitle(time.Date(2026, 12, 25, 9, 5, 0, 0, time.Local)); got != "录音 12月25日 09:05" {
		t.Fatalf("title %q", got)
	}
}

// Localized titles may include a slash. The file must still be saved in
// the live folder and the title may still be replaced by the notes.
func TestFinishLiveEnglishDate(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	library(t)
	defer i18n.Set(i18n.Lang())
	i18n.Set(i18n.En)
	started := time.Date(2026, 12, 25, 9, 5, 0, 0, time.Local)
	dir, err := NewLive(LiveMeta{Started: localISO(started), Microphone: true})
	if err != nil {
		t.Fatal(err)
	}
	mic := filepath.Join(dir, "mic.aac")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-i", "asr-test.wav", "-c:a", "aac", mic).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	id, err := FinishLive(t.Context(), dir, map[string]bool{"mic": true})
	if err != nil {
		t.Fatal(err)
	}
	rec := GetRec(id)
	if rec == nil || rec.Title != LiveTitle(started) || rec.TitleLocked || rec.SourceName != filepath.Base(rec.SourceName) || rec.Duration < 1 {
		t.Fatalf("saved recording: %+v", rec)
	}
}

func TestWeeksAround(t *testing.T) {
	for at, want := range map[string]string{
		"2026-12-27T14:10:00+08:00": "this week is 2026-12-21 to 2026-12-27, next week 2026-12-28 to 2027-01-03", // a Sunday
		"2026-12-28T09:00:00+08:00": "this week is 2026-12-28 to 2027-01-03, next week 2027-01-04 to 2027-01-10", // a Monday
	} {
		if got := weeksAround(&Recording{RecordedAt: at}); got != "Weeks start on Monday: "+want {
			t.Errorf("%s: %s", at, got)
		}
	}
	if weeksAround(&Recording{}) != "" {
		t.Error("no date, yet weeks")
	}
}

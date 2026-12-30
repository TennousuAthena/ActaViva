package core

// The expected values here are what the mlx-audio-transcription skill's own
// functions (scripts/omlx_transcribe.py) give for the same inputs.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// pcmOf makes 16 kHz samples from (loud, seconds) spans: loud is ±1000,
// quiet ±326, just under silencedetect's -40 dB.
func pcmOf(spans ...[2]float64) []byte {
	var out []byte
	n := 0
	for _, s := range spans {
		a := 326
		if s[0] == 1 {
			a = 1000
		}
		for range int(s[1]*16000 + 0.5) {
			x := a
			if n%2 == 1 {
				x = -a
			}
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(x)))
			n++
		}
	}
	return out
}

func writeWAV(t *testing.T, pcm []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "audio16k.wav")
	if err := os.WriteFile(p, wavBytes(pcm, 16000, 0, 0), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A blip too short to keep, a gap short enough to merge, 70 s cut in two,
// and quiet to the end.
var planSpans = [][2]float64{{1, 0.1}, {0, 1.5}, {1, 3}, {0, 0.4}, {1, 2}, {0, 2}, {1, 70}, {0, 1.5}, {1, 1.5}, {0, 1.5}}

func TestChunkPlanOnSyntheticPCM(t *testing.T) {
	w, err := openWAV(writeWAV(t, pcmOf(planSpans...)))
	if err != nil {
		t.Fatal(err)
	}
	defer w.f.Close()
	if d := w.duration(); d != 83.5 {
		t.Fatalf("duration %v", d)
	}
	runs, err := w.silences(vadQuiet, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if want := [][2]int64{{1600, 25600}, {112000, 144000}, {1264000, 1288000}, {1312000, 1336000}}; !reflect.DeepEqual(runs, want) {
		t.Fatalf("silences %v", runs)
	}
	sil := silenceSeconds(runs, 16000, w.duration())
	if want := [][2]float64{{0.1, 1.6}, {7, 9}, {79, 80.5}, {82, 83.5}}; !reflect.DeepEqual(sil, want) {
		t.Fatalf("silence seconds %v", sil)
	}
	chunks := buildChunks(w.duration(), sil, vadPad, vadMergeGap, vadMaxChunk, vadMinSpeech)
	if want := [][2]float64{{1.3, 7.3}, {8.7, 44}, {44, 79.3}, {80.2, 82.3}}; !reflect.DeepEqual(chunks, want) {
		t.Fatalf("chunks %v", chunks)
	}
	lengths := []float64{}
	tokens := []int{}
	for _, c := range chunks {
		lengths = append(lengths, c[1]-c[0])
		tokens = append(tokens, estimateMaxTokens(c[1]-c[0]))
	}
	if s := pySum(lengths); s != 78.69999999999999 {
		t.Errorf("speech %v", s)
	}
	if !reflect.DeepEqual(tokens, []int{160, 324, 324, 160}) {
		t.Errorf("max tokens %v", tokens)
	}
	// From int(1.3 × 16000) = 20800, in the quiet before the speech at 25600.
	frames, err := w.cut(1.3, 7.3)
	if err != nil || len(frames) != 2*96000 || int16(binary.LittleEndian.Uint16(frames)) != 326 ||
		int16(binary.LittleEndian.Uint16(frames[2*4800:])) != 1000 {
		t.Fatalf("cut: %d bytes, %v", len(frames), err)
	}
	padded := wavBytes(frames, 16000, 0.3, 0.2)
	if len(padded) != 44+2*(4800+96000+3200) || string(padded[:4]) != "RIFF" || string(padded[36:40]) != "data" ||
		binary.LittleEndian.Uint32(padded[40:]) != 2*(4800+96000+3200) || padded[44+2*4800-1] != 0 {
		t.Errorf("padded chunk header or length wrong")
	}
}

// Quiet is -327 < x < 327; a silence is minRun quiet samples or more, from
// its first quiet sample to the first loud one, or to the end.
func TestSilencesLikeSilencedetect(t *testing.T) {
	samples := []int16{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 500} // 11 quiet at the start
	samples = append(samples, 326, -326, 326, -326, 326, -326, 326, -326, 326, -326, 900)
	samples = append(samples, 327, -327, 327, -327, 327, -327, 327, -327, 327, -327, 327, 900) // ±327 is loud
	samples = append(samples, 0, 0, 0, 0, 0, 0, 0, 0, 0, 900)                                  // 9: one short
	samples = append(samples, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13)                       // to the end
	var pcm []byte
	for _, x := range samples {
		pcm = binary.LittleEndian.AppendUint16(pcm, uint16(x))
	}
	w, err := openWAV(writeWAV(t, pcm))
	if err != nil {
		t.Fatal(err)
	}
	defer w.f.Close()
	runs, err := w.silences(vadQuiet, 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := [][2]int64{{0, 11}, {12, 22}, {45, 58}}; !reflect.DeepEqual(runs, want) {
		t.Errorf("silences %v, want %v", runs, want)
	}
}

// The silences are ffmpeg's own, read as the skill reads them.
func TestSilencesMatchFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	p := writeWAV(t, pcmOf(planSpans...))
	out, _ := exec.Command("ffmpeg", "-v", "info", "-nostats", "-i", p, "-af", "silencedetect=noise=-40dB:d=1.0", "-f", "null", "-").CombinedOutput()
	w, err := openWAV(p)
	if err != nil {
		t.Fatal(err)
	}
	defer w.f.Close()
	d := w.duration()
	startRe, endRe := regexp.MustCompile(`silence_start:\s*(-?[\d.]+)`), regexp.MustCompile(`silence_end:\s*(-?[\d.]+)`)
	var ff [][2]float64
	current := -1.0
	for _, line := range strings.Split(string(out), "\n") {
		if m := startRe.FindStringSubmatch(line); m != nil {
			current, _ = strconv.ParseFloat(m[1], 64)
		} else if m := endRe.FindStringSubmatch(line); m != nil && current >= 0 {
			end, _ := strconv.ParseFloat(m[1], 64)
			ff = append(ff, [2]float64{pyRound(current, 3), pyRound(min(d, end), 3)})
			current = -1
		}
	}
	if current >= 0 {
		ff = append(ff, [2]float64{pyRound(current, 3), pyRound(d, 3)})
	}
	runs, _ := w.silences(vadQuiet, 16000)
	if got := silenceSeconds(runs, 16000, d); !reflect.DeepEqual(got, ff) {
		t.Errorf("silences %v, ffmpeg's %v", got, ff)
	}
	if probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "default=nw=1:nk=1", p).Output(); err == nil {
		if f, _ := strconv.ParseFloat(strings.TrimSpace(string(probe)), 64); f != d {
			t.Errorf("duration %v, ffprobe's %v", d, f)
		}
	}
}

func TestTextCleanupLikeTheSkill(t *testing.T) {
	for _, c := range []struct {
		in     string
		pieces []string
		clean  string
	}{
		{"你好。世界", []string{"你好。", "世界"}, "你好。世界"},
		{"真的吗？！太好了", []string{"真的吗？", "！", "太好了"}, "真的吗？！太好了"},
		{"Hello. World.  Again", []string{"Hello.", "World.", "Again"}, "Hello. World. Again"},
		{"圆周率是3.14，对吧。", []string{"圆周率是3.14，对吧。"}, "圆周率是3.14，对吧。"},
		{"end.", []string{"end."}, "end."},
		{"第一句。 第二句；第三句;fourth? fifth!", []string{"第一句。", "第二句；", "第三句;", "fourth?", "fifth!"}, "第一句。第二句；第三句; fourth? fifth!"},
		{"嗯。嗯。嗯。嗯。好的。", []string{"嗯。", "嗯。", "嗯。", "嗯。", "好的。"}, "嗯。好的。"},
		{"我们开始吧。我们开始吧。我们开始吧。然后呢？", []string{"我们开始吧。", "我们开始吧。", "我们开始吧。", "然后呢？"}, "我们开始吧。然后呢？"},
		{"这是一个很长很长很长很长的句子对吧。这是一个很长很长很长很长的句子对吧。结束。", []string{"这是一个很长很长很长很长的句子对吧。", "这是一个很长很长很长很长的句子对吧。", "结束。"}, "这是一个很长很长很长很长的句子对吧。结束。"},
		{"好!你好。你好。你好。", []string{"好!", "你好。", "你好。", "你好。"}, "好! 你好。"},
		{"甲。乙。甲。乙。甲。乙。丙。", []string{"甲。", "乙。", "甲。", "乙。", "甲。", "乙。", "丙。"}, "甲。乙。丙。"},
		{"这，咱俩，咱俩，咱俩，咱俩，咱俩，咱俩，咱俩，咱俩，就这样。", []string{"这，咱俩，咱俩，咱俩，咱俩，咱俩，咱俩，咱俩，咱俩，就这样。"}, "这，咱俩，就这样。"},
		{"哈哈哈哈哈哈哈哈", []string{"哈哈哈哈哈哈哈哈"}, "哈"},
		{"哈哈哈哈哈哈哈", []string{"哈哈哈哈哈哈哈"}, "哈哈哈哈哈哈哈"},
		{"对对对对对对对对对对，好的", []string{"对对对对对对对对对对，好的"}, "对，好的"},
		{"abababababababab!", []string{"abababababababab!"}, "ab!"},
		{"  前后有空格\u3000", []string{"前后有空格"}, "  前后有空格\u3000"},
	} {
		if got := splitSentences(c.in); !reflect.DeepEqual(got, c.pieces) {
			t.Errorf("split %q = %q, want %q", c.in, got, c.pieces)
		}
		if got := cleanChunkText(c.in); got != c.clean {
			t.Errorf("clean %q = %q, want %q", c.in, got, c.clean)
		}
	}
	for s, want := range map[string]bool{"嗯": true, "嗯。": true, "啊啊啊！": true, "呃…": true, "哦，嗯。": true,
		"好的": false, "": false} {
		if got := isFiller(s); got != want {
			t.Errorf("filler %q = %v", s, got)
		}
	}
}

func TestSentenceSegmentsLikeTheSkill(t *testing.T) {
	for _, c := range []struct {
		text           string
		offset, length float64
		want           []Segment
	}{
		{"第一句。第二句很长很长很长。短！", 10, 6, []Segment{{10, 11.5, "第一句。"}, {11.5, 15.25, "第二句很长很长很长。"}, {15.25, 16, "短！"}}},
		// at least 0.4 s each, so short chunks run over their end
		{"一。二。三。四。五。", 3.5, 1, []Segment{{3.5, 3.9, "一。"}, {3.9, 4.3, "二。"}, {4.3, 4.5, "三。"}, {4.7, 4.5, "四。"}, {5.1000000000000005, 4.5, "五。"}}},
		{"没有标点", 0, 2.5, []Segment{{0, 2.5, "没有标点"}}},
		{"A. B. C", 61.25, 12, []Segment{{61.25, 66.05, "A."}, {66.05, 70.85, "B."}, {70.85, 73.25, "C"}}},
	} {
		if got := sentenceSegments(c.text, c.offset, c.length); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %v, want %v", c.text, got, c.want)
		}
	}
	// The same sentence either side of a boundary is joined; fillers go.
	got := chunkSegments([][2]float64{{0, 2}, {2.5, 4}, {5, 6}}, []asrAnswer{{text: "好的。"}, {text: "好的。"}, {text: "嗯。"}})
	if want := []Segment{{0, 4, "好的。"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("chunk segments %v", got)
	}
}

func readOutputs(t *testing.T, dir, stem string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, ext := range []string{"txt", "srt", "md", "json"} {
		b, err := os.ReadFile(filepath.Join(dir, stem+"."+ext))
		if err != nil {
			t.Fatal(err)
		}
		out[ext] = string(b)
	}
	return out
}

func TestWriteTranscriptLikeTheSkill(t *testing.T) {
	const model = "mlx-community--Qwen3-ASR-1.7B-8bit"
	src := "/data/会议 2026-01-08.wav"
	dir := t.TempDir()
	stem := asrStem(src, dir)
	if stem != "会议_2026-01-08" || asrStem("/x/a b.wav", "/x") != "a b" || safeStem("._#") != "transcript" {
		t.Fatalf("stems %q", stem)
	}
	err := WriteTranscript(dir, stem, Transcript{SourceFile: src, Engine: "oMLX / " + model, Model: model, Language: "Chinese",
		Duration: 3725.4375, Speech: pySum([]float64{1.25, 3599.0, 0.875}), Chunks: 3,
		Segments: []Segment{{0.0625, 1.0625, "大家好。"}, {1.0625, 3.5, "今天讨论“发布”计划，\"引号\"和\\反斜杠\t。"},
			{3661.9995, 3663.2, "最后一句 English words."}},
		Errors: []string{"chunk 7: transcription request failed: HTTP 500 from oMLX: boom"}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"txt":  "大家好。\n今天讨论“发布”计划，\"引号\"和\\反斜杠\t。\n最后一句 English words.\n",
		"srt":  "1\n00:00:00,062 --> 00:00:01,062\n大家好。\n\n2\n00:00:01,062 --> 00:00:03,500\n今天讨论“发布”计划，\"引号\"和\\反斜杠\t。\n\n3\n01:01:02,000 --> 01:01:03,200\n最后一句 English words.\n",
		"md":   "# Transcript: 会议 2026-01-08\n\n- source: `/data/会议 2026-01-08.wav`\n- engine: `oMLX / mlx-community--Qwen3-ASR-1.7B-8bit`\n- language: `Chinese`\n- duration: `01:02:05`\n\n## Transcript\n\n**[00:00]** 大家好。\n\n**[00:01]** 今天讨论“发布”计划，\"引号\"和\\反斜杠\t。\n\n**[01:01:01]** 最后一句 English words.\n\n## Errors\n\n- chunk 7: transcription request failed: HTTP 500 from oMLX: boom\n",
		"json": "{\n  \"source_file\": \"/data/会议 2026-01-08.wav\",\n  \"engine\": \"oMLX / mlx-community--Qwen3-ASR-1.7B-8bit\",\n  \"model\": \"mlx-community--Qwen3-ASR-1.7B-8bit\",\n  \"language\": \"Chinese\",\n  \"duration_sec\": 3725.438,\n  \"speech_sec\": 3601.125,\n  \"chunk_count\": 3,\n  \"text\": \"大家好。\\n今天讨论“发布”计划，\\\"引号\\\"和\\\\反斜杠\\t。\\n最后一句 English words.\",\n  \"segments\": [\n    {\n      \"start\": 0.062,\n      \"end\": 1.062,\n      \"text\": \"大家好。\"\n    },\n    {\n      \"start\": 1.062,\n      \"end\": 3.5,\n      \"text\": \"今天讨论“发布”计划，\\\"引号\\\"和\\\\反斜杠\\t。\"\n    },\n    {\n      \"start\": 3661.999,\n      \"end\": 3663.2,\n      \"text\": \"最后一句 English words.\"\n    }\n  ],\n  \"errors\": [\n    \"chunk 7: transcription request failed: HTTP 500 from oMLX: boom\"\n  ]\n}\n",
	}
	if got := readOutputs(t, dir, stem); !reflect.DeepEqual(got, want) {
		for ext := range want {
			if got[ext] != want[ext] {
				t.Errorf(".%s:\n%s\nwant\n%s", ext, got[ext], want[ext])
			}
		}
	}

	// No speech: empty text files, the Markdown says so, speech_sec is 0.
	dir = t.TempDir()
	if err := WriteTranscript(dir, "silence", Transcript{SourceFile: "/data/silence.wav", Engine: "oMLX / " + model,
		Model: model, Duration: 12}); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{
		"txt":  "",
		"srt":  "",
		"md":   "# Transcript: silence\n\n- source: `/data/silence.wav`\n- engine: `oMLX / mlx-community--Qwen3-ASR-1.7B-8bit`\n- language: `auto`\n- duration: `00:12`\n\n## Transcript\n\n（未检测到语音 / no speech detected）\n",
		"json": "{\n  \"source_file\": \"/data/silence.wav\",\n  \"engine\": \"oMLX / mlx-community--Qwen3-ASR-1.7B-8bit\",\n  \"model\": \"mlx-community--Qwen3-ASR-1.7B-8bit\",\n  \"language\": \"auto\",\n  \"duration_sec\": 12.0,\n  \"speech_sec\": 0,\n  \"chunk_count\": 0,\n  \"text\": \"\",\n  \"segments\": [],\n  \"errors\": []\n}\n",
	}
	if got := readOutputs(t, dir, "silence"); !reflect.DeepEqual(got, want) {
		t.Errorf("no speech: %q", got)
	}
}

func TestPythonNumbers(t *testing.T) {
	for x, want := range map[float64]float64{1.0625: 1.062, 0.0625: 0.062, 2.0005: 2.001, 3661.9995: 3661.999, 1.0005: 1.0, 7.3: 7.3} {
		if got := pyRound(x, 3); got != want {
			t.Errorf("round(%v, 3) = %v, want %v", x, got, want)
		}
	}
	for x, want := range map[float64]string{0: "0.0", 12: "12.0", 3.5: "3.5", 0.001: "0.001", 1e-05: "1e-05", 1e16: "1e+16", 1234567890123456: "1234567890123456.0"} {
		if got := pyFloat(x); got != want {
			t.Errorf("repr(%v) = %q, want %q", x, got, want)
		}
	}
	if got := pyJSONString("a\"\\\n\r\t\b\f\x01\x7f“中”"); got != `"a\"\\\n\r\t\b\f\u0001`+"\x7f“中”\"" {
		t.Errorf("json string %s", got)
	}
	if got, want := srtTime(0.0625), "00:00:00,062"; got != want {
		t.Errorf("srt %s", got)
	}
	if asrClock(59.9) != "00:59" || asrClock(3600) != "01:00:00" || asrClock(-2) != "00:00" {
		t.Error("clock")
	}
	if normalizeLanguage(" ZH ") != "Chinese" || normalizeLanguage("Auto") != "" || normalizeLanguage("Thai") != "Thai" ||
		normalizeLanguage("粤语") != "Cantonese" {
		t.Error("languages")
	}
	if f, v := ASRLanguageParam(ASRSettings{Provider: "custom"}, "粤语"); f != "language" || v != "yue" {
		t.Errorf("custom Cantonese: %q=%q", f, v)
	}
}

func TestTranscriptionText(t *testing.T) {
	for body, want := range map[string]string{`{"text":"  你好。\n"}`: "你好。", `{"text":null}`: "", `{"language":"zh"}`: "",
		`{"text":"ok","segments":[{"start":0}]}`: "ok"} {
		if got, err := parseASRAnswer([]byte(body)); err != nil || got.text != want {
			t.Errorf("%s: %q, %v", body, got.text, err)
		}
	}
	for _, body := range []string{`["text"]`, `<html>`, ``} {
		if _, err := parseASRAnswer([]byte(body)); err == nil {
			t.Errorf("%s: no error", body)
		}
	}
	if endpointBase("http://127.0.0.1:8000/v1/audio/transcriptions/") != "http://127.0.0.1:8000" ||
		endpointBase("http://h:1/v1") != "http://h:1" || endpointBase("http://h:1/x/") != "http://h:1/x" {
		t.Error("endpoint base")
	}
}

// MARK: - Against a fake service

type asrRequest struct {
	Auth     string
	Fields   []string // name=value, in order
	WAV      []byte
	FileName string
	FileType string
}

func (r asrRequest) samples() int { return (len(r.WAV) - 44) / 2 }

// fakeASR is an OpenAI-compatible transcription service with oMLX's /health.
type fakeASR struct {
	mu       sync.Mutex
	health   string
	healthN  int
	requests []asrRequest
	answer   func(n int, r asrRequest) (int, string)
	failure  error
}

func (f *fakeASR) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/health":
		f.mu.Lock()
		f.healthN++
		f.mu.Unlock()
		if f.health == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, f.health)
	case "/v1/audio/transcriptions":
		req, err := parseASRRequest(r)
		f.mu.Lock()
		if err != nil && f.failure == nil {
			f.failure = err
		}
		n := len(f.requests)
		f.requests = append(f.requests, req)
		f.mu.Unlock()
		status, body := f.answer(n, req)
		w.WriteHeader(status)
		io.WriteString(w, body)
	default:
		http.NotFound(w, r)
	}
}

// parseASRRequest reads the form, checking it is laid out as the skill's.
func parseASRRequest(r *http.Request) (asrRequest, error) {
	req := asrRequest{Auth: r.Header.Get("Authorization")}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return req, err
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	boundary := params["boundary"]
	if err != nil || media != "multipart/form-data" || !regexp.MustCompile(`^----omlx-asr-[0-9a-f]{32}$`).MatchString(boundary) {
		return req, fmt.Errorf("content type %q", r.Header.Get("Content-Type"))
	}
	if r.ContentLength != int64(len(body)) || !bytes.HasPrefix(body, []byte("--"+boundary+"\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\n")) ||
		!bytes.HasSuffix(body, []byte("\r\n--"+boundary+"--\r\n")) {
		return req, errors.New("body not laid out as the skill's")
	}
	mr := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return req, nil
		}
		if err != nil {
			return req, err
		}
		b, _ := io.ReadAll(p)
		if p.FormName() == "file" {
			req.WAV, req.FileName, req.FileType = b, p.FileName(), p.Header.Get("Content-Type")
		} else {
			req.Fields = append(req.Fields, p.FormName()+"="+string(b))
		}
	}
}

func (f *fakeASR) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return srv.URL
}

// asrTestSetup shortens the waits and gives oMLX a key in a settings file of
// its own.
func asrTestSetup(t *testing.T, key string) {
	t.Helper()
	wait, timeout, settings := asrRetryWait, asrTimeout, OMLXSettings
	t.Cleanup(func() { asrRetryWait, asrTimeout, OMLXSettings = wait, timeout, settings })
	asrRetryWait, asrTimeout = time.Millisecond, 10*time.Second
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OMLX_API_KEY", "")
	OMLXSettings = filepath.Join(home, ".omlx", "settings.json")
	if key != "" {
		_ = os.MkdirAll(filepath.Dir(OMLXSettings), 0o755)
		raw, _ := json.Marshal(map[string]any{"auth": map[string]any{"api_key": key}, "server": map[string]any{"port": 8000}})
		if err := os.WriteFile(OMLXSettings, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Three stretches of speech, 1.5 s apart: chunks (0, 2.3), (3.2, 6.8) and (7.7, 12.3).
var threeSpans = [][2]float64{{1, 2}, {0, 1.5}, {1, 3}, {0, 1.5}, {1, 4}, {0, 1}}

func readTranscript(t *testing.T, path string) (transcriptFile, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var tf transcriptFile
	var all map[string]any
	if err := json.Unmarshal(raw, &tf); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(raw, &all)
	return tf, all
}

func TestTranscribeFileOMLX(t *testing.T) {
	asrTestSetup(t, "  test-key\n")
	loop := strings.Repeat("好的。", 40)
	f := &fakeASR{health: `{"status":"healthy","engine_pool":{}}`, answer: func(n int, r asrRequest) (int, string) {
		switch n {
		case 0:
			return 500, "model is loading"
		case 1:
			return 200, `{"text":"  大家好，今天开个短会。\n"}`
		case 2:
			return 200, `{"text":"` + loop + `"}`
		case 3:
			return 200, `{"text":"第一件事是发布。第二件事是测试！"}`
		}
		return 200, `{"text":"嗯。"}`
	}}
	url := f.start(t)
	wav := writeWAV(t, pcmOf(threeSpans...))
	out := filepath.Join(t.TempDir(), "asr")
	var progress [][2]int
	err := TranscribeFile(context.Background(), ASRSettings{Provider: "omlx", BaseURL: url + "/v1", APIKey: "test-key"}, wav, "zh", out,
		func(done, total int) { progress = append(progress, [2]int{done, total}) })
	if err != nil {
		t.Fatal(err)
	}
	if f.failure != nil {
		t.Fatal(f.failure)
	}
	if f.healthN != 1 || len(f.requests) != 5 {
		t.Fatalf("%d health checks, %d requests", f.healthN, len(f.requests))
	}
	r := f.requests[0]
	if r.Auth != "Bearer test-key" || r.FileName != "chunk.wav" || r.FileType != "audio/wav" ||
		!reflect.DeepEqual(r.Fields, []string{"model=mlx-community--Qwen3-ASR-1.7B-8bit", "max_tokens=160", "language=Chinese"}) {
		t.Errorf("request %+v", r)
	}
	if r.samples() != 36800 || f.requests[1].samples() != 36800 || string(r.WAV[:4]) != "RIFF" ||
		binary.LittleEndian.Uint32(r.WAV[24:]) != 16000 {
		t.Errorf("chunk 0 sent as %d samples, then %d", r.samples(), f.requests[1].samples())
	}
	// The loop is asked again with 0.3 s before and 0.2 s after; the chunk
	// is int((6.8 − 3.2) × 16000) = 57599 samples, as in Python.
	if a, b := f.requests[2].samples(), f.requests[3].samples(); a != 57599 || b != a+8000 {
		t.Errorf("chunk 1 sent as %d, then %d samples", a, b)
	}
	if !reflect.DeepEqual(progress, [][2]int{{1, 3}, {2, 3}, {3, 3}}) {
		t.Errorf("progress %v", progress)
	}

	tf, all := readTranscript(t, filepath.Join(out, "audio16k.json"))
	if tf.SourceFile != resolvePath(wav) || tf.Language != "Chinese" || tf.DurationSec != 13 || tf.Engine != "oMLX / mlx-community--Qwen3-ASR-1.7B-8bit" {
		t.Errorf("transcript %+v", tf)
	}
	keys := []string{}
	for k := range all {
		keys = append(keys, k)
	}
	if len(keys) != 10 || all["speech_sec"] != 10.5 || all["chunk_count"] != 3.0 || len(all["errors"].([]any)) != 0 {
		t.Errorf("payload %v", all)
	}
	type seg struct {
		Start, End float64
		Text       string
	}
	got := []seg{}
	for _, s := range tf.Segments {
		got = append(got, seg{s.Start, s.End, s.Text})
	}
	if want := []seg{{0, 2.3, "大家好，今天开个短会。"}, {3.2, 5, "第一件事是发布。"}, {5, 6.8, "第二件事是测试！"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("segments %v", got)
	}
	if txt, _ := os.ReadFile(filepath.Join(out, "audio16k.txt")); string(txt) != "大家好，今天开个短会。\n第一件事是发布。\n第二件事是测试！\n" {
		t.Errorf("txt %q", txt)
	}
}

func TestASRServerTimes(t *testing.T) {
	asrTestSetup(t, "")
	f := &fakeASR{answer: func(n int, r asrRequest) (int, string) {
		if !strings.Contains(strings.Join(r.Fields, " "), "response_format=verbose_json") {
			t.Error("not asking for segments")
		}
		if n == 2 {
			return 200, `{"text":"Third.","segments":[{"start":0,"text":"invalid"}]}`
		}
		return 200, `{"segments":[{"start":0.12,"end":0.55,"text":"First."},{"start":1.03,"end":1.9,"text":"Second."}]}`
	}}
	a := ASRSettings{Provider: "custom", BaseURL: f.start(t) + "/v1", Model: "whisper-1"}
	out := t.TempDir()
	if err := TranscribeFile(t.Context(), a, writeWAV(t, pcmOf(threeSpans...)), "English", out, nil); err != nil {
		t.Fatal(err)
	}
	tf, _ := readTranscript(t, filepath.Join(out, "audio16k.json"))
	want := []Segment{{.12, .55, "First."}, {1.03, 1.9, "Second."}, {3.32, 3.75, "First."}, {4.23, 5.1, "Second."}, {7.7, 12.3, "Third."}}
	if len(tf.Segments) != len(want) {
		t.Fatal(tf.Segments)
	}
	for i, s := range tf.Segments {
		if (Segment{s.Start, s.End, s.Text}) != want[i] {
			t.Errorf("%d: %+v", i, s)
		}
	}
}

func TestASRUnsupportedFormatAndEmptyText(t *testing.T) {
	asrTestSetup(t, "")
	t.Setenv("PATH", t.TempDir())
	f := &fakeASR{answer: func(n int, r asrRequest) (int, string) {
		if strings.Contains(strings.Join(r.Fields, " "), "verbose_json") {
			return 422, "unsupported format"
		}
		return 200, `{"text":"   "}`
	}}
	a := ASRSettings{Provider: "custom", BaseURL: f.start(t) + "/v1"}
	if _, _, err := TestASR(t.Context(), a); err == nil || err.Error() != tr("未识别到文字") || len(f.requests) != 2 {
		t.Errorf("%d requests, %v", len(f.requests), err)
	}
}

func TestASRRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect reached another service") }))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 307) }))
	defer redirect.Close()
	if _, err := ListModels(t.Context(), ProviderOf("custom"), redirect.URL, "stored"); err == nil {
		t.Error("accepted redirect")
	}
	job := asrJob{endpoint: redirect.URL, key: "stored", api: true}
	if _, err := job.request(once(t.Context()), []byte("clip"), 100); err == nil {
		t.Error("sent recording to redirect")
	}
}

func TestTranscribeFileAPI(t *testing.T) {
	asrTestSetup(t, "")
	f := &fakeASR{answer: func(n int, r asrRequest) (int, string) { return 200, `{"text":"好的。"}` }}
	url := f.start(t)
	wav := writeWAV(t, pcmOf(threeSpans...))
	out := t.TempDir()
	a := ASRSettings{Provider: "openai", BaseURL: url + "/v1", APIKey: " sk-test "}
	if err := TranscribeFile(context.Background(), a, wav, "Chinese", out, nil); err != nil {
		t.Fatal(err)
	}
	if f.failure != nil || f.healthN != 0 || len(f.requests) != 3 {
		t.Fatalf("%v, %d health checks, %d requests", f.failure, f.healthN, len(f.requests))
	}
	if r := f.requests[0]; r.Auth != "Bearer sk-test" ||
		!reflect.DeepEqual(r.Fields, []string{"model=gpt-4o-transcribe", "response_format=json", "language=zh"}) {
		t.Errorf("request %+v", r)
	}
	// "好的。" three times over, each within a second of the last: one line.
	if tf, _ := readTranscript(t, filepath.Join(out, "audio16k.json")); len(tf.Segments) != 1 || tf.Segments[0].End != 12.3 {
		t.Errorf("segments %+v", tf.Segments)
	}
	// No language: none sent.
	f.mu.Lock()
	f.requests = nil
	f.mu.Unlock()
	if err := TranscribeFile(context.Background(), a, wav, "auto", out, nil); err != nil || len(f.requests[0].Fields) != 2 {
		t.Errorf("auto: %v %v", err, f.requests)
	}
}

func TestASRWithService(t *testing.T) {
	for _, tc := range []struct {
		name, body, reply string
		status            int
	}{
		{"text", `{"text":"works"}`, "works", http.StatusOK},
		{"no speech", `{"text":""}`, "", http.StatusOK},
		{"rejected", `{"error":"invalid key"}`, "", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeASR{answer: func(int, asrRequest) (int, string) { return tc.status, tc.body }}
			a := ASRSettings{Provider: "custom", BaseURL: f.start(t) + "/v1", Model: "test"}
			_, got, err := TestASR(context.Background(), a)
			if got != tc.reply || (err == nil) != (tc.status == http.StatusOK && tc.reply != "") {
				t.Fatalf("got %q, %v", got, err)
			}
			if f.failure != nil || len(f.requests) == 0 {
				t.Fatalf("ASR was not sent audio: %v", f.failure)
			}
		})
	}
}

// A chunk that fails its three tries is left out and listed; the rest go on.
func TestTranscribeFileChunkFails(t *testing.T) {
	asrTestSetup(t, "k")
	detail := strings.Repeat("错", 350)
	f := &fakeASR{health: `{"status":"healthy"}`, answer: func(n int, r asrRequest) (int, string) {
		if n >= 1 && n <= 3 {
			return 503, detail
		}
		return 200, fmt.Sprintf(`{"text":"第%d段。"}`, n)
	}}
	url := f.start(t)
	out := t.TempDir()
	if err := TranscribeFile(context.Background(), ASRSettings{Provider: "omlx", BaseURL: url + "/v1"}, writeWAV(t, pcmOf(threeSpans...)), "Chinese", out, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 5 {
		t.Fatalf("%d requests", len(f.requests))
	}
	want := "chunk 1: transcription request failed: HTTP 503 from oMLX: " + strings.Repeat("错", 300)
	tf, all := readTranscript(t, filepath.Join(out, "audio16k.json"))
	if errs := all["errors"].([]any); len(errs) != 1 || errs[0] != want {
		t.Errorf("errors %v", errs)
	}
	if len(tf.Segments) != 2 || tf.Segments[0].Text != "第0段。" || tf.Segments[1].Text != "第4段。" {
		t.Errorf("segments %+v", tf.Segments)
	}
	if md, _ := os.ReadFile(filepath.Join(out, "audio16k.md")); !strings.HasSuffix(string(md), "## Errors\n\n- "+want+"\n") {
		t.Errorf("md %s", md)
	}
}

// Before any request: oMLX must have a key and say it is healthy. Nothing is
// written then, nor when the work is cancelled.
func TestTranscribeFileStops(t *testing.T) {
	omlx := func(url string) ASRSettings { return ASRSettings{Provider: "omlx", BaseURL: url + "/v1"} }
	asrTestSetup(t, "")
	f := &fakeASR{health: `{"status":"healthy"}`, answer: func(int, asrRequest) (int, string) { return 200, `{"text":"x"}` }}
	url := f.start(t)
	wav := writeWAV(t, pcmOf(threeSpans...))
	out := filepath.Join(t.TempDir(), "asr")
	if err := TranscribeFile(context.Background(), omlx(strings.TrimSuffix(defaultASRBase, "/v1")), wav, "zh", out, nil); err == nil || !strings.Contains(err.Error(), "no oMLX API key") || f.healthN != 0 {
		t.Errorf("no key: %v", err)
	}
	t.Setenv("OMLX_API_KEY", "from-env")
	f.health = `{"status":"loading"}`
	if err := TranscribeFile(context.Background(), omlx(url), wav, "zh", out, nil); err == nil || !strings.Contains(err.Error(), "not healthy at "+url) {
		t.Errorf("not healthy: %v", err)
	}
	if _, err := os.Stat(out); err == nil || len(f.requests) != 0 {
		t.Errorf("wrote %s or asked %d times", out, len(f.requests))
	}

	f.health = `{"status":"healthy"}`
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	f.answer = func(int, asrRequest) (int, string) {
		cancel()
		<-release
		return 200, `{"text":"x"}`
	}
	defer close(release)
	if err := TranscribeFile(ctx, omlx(url), wav, "zh", out, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if f.requests[0].Auth != "" {
		t.Errorf("key %q", f.requests[0].Auth)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("wrote %v", entries)
	}
}

// TestTranscribeLive transcribes a file with the oMLX app on this Mac, to
// compare with the skill:
//
//	ACTAVIVA_ASR_LIVE=<16 kHz wav> ACTAVIVA_ASR_OUT=<dir> go test -run TestTranscribeLive ./internal/core
func TestTranscribeLive(t *testing.T) {
	wav := os.Getenv("ACTAVIVA_ASR_LIVE")
	if wav == "" {
		t.Skip("set ACTAVIVA_ASR_LIVE to a 16 kHz mono WAV to transcribe it with oMLX")
	}
	out := cmp.Or(os.Getenv("ACTAVIVA_ASR_OUT"), t.TempDir())
	start := time.Now()
	err := TranscribeFile(context.Background(), ASRSettings{Provider: "omlx", BaseURL: defaultASRBase, Model: os.Getenv("ACTAVIVA_ASR_MODEL")},
		wav, cmp.Or(os.Getenv("ACTAVIVA_ASR_LANGUAGE"), "Chinese"), out, func(done, total int) { t.Logf("%d/%d chunks", done, total) })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("transcribed %s into %s in %.1fs", wav, out, time.Since(start).Seconds())
}

func TestWholeChunkTimestampStillSplitsSpeakers(t *testing.T) {
	const words = "Where is it? In the hall. Who has it? I brought it. Can we go? Let's start."
	for _, test := range []struct{ length, end float64 }{
		{37.923, 37.923}, {37.923, 37.92}, {37.923, 37.9}, {37.95, 37.9}, {37.951, 38},
	} {
		t.Run(fmt.Sprintf("%g-to-%g", test.length, test.end), func(t *testing.T) {
			chunks := [][2]float64{{3, 3 + test.length}}
			answer := asrAnswer{text: words, segments: []Segment{{0, test.end, words}}}
			parts := chunkSegments(chunks, []asrAnswer{answer})
			if len(parts) != 6 {
				t.Fatalf("got %d sentences", len(parts))
			}
			var lines []Line
			var diar []segment
			for i, p := range parts {
				lines = append(lines, Line{Start: p.Start, End: p.End, Text: p.Text})
				start := 3 + float64(i)*6.2
				diar = append(diar, segment{Start: start, End: start + 5.6, Speaker: i % 2})
			}
			for i, l := range MergeSpeakers(lines, diar) {
				if l.Speaker != i%2 {
					t.Fatalf("line %d: %+v", i, l)
				}
			}
		})
	}
	for _, timed := range [][]Segment{{{0, 37.86, words}}, {{0.2, 37.9, words}}, {{0.2, 34, words}}, {{0, 9, words}, {10, 37.923, "Done."}}} {
		got := chunkSegments([][2]float64{{0, 37.923}}, []asrAnswer{{text: words, segments: timed}})
		if !reflect.DeepEqual(got, timed) {
			t.Fatalf("service times changed: %+v", got)
		}
	}
}

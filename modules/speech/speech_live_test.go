package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

// A meeting made up for the test, in three of the Mac's Chinese voices.
var script = []struct{ voice, text string }{
	{"Tingting", "大家好，今天我们先过一下新版本的发布时间，然后再讨论测试安排。"},
	{"Reed (Chinese (China mainland))", "好的。我这边的接口已经基本完成了，下周三可以交给测试组。"},
	{"Shelley (Chinese (China mainland))", "测试组这周还在做回归测试，下周三开始接手应该没有问题。"},
	{"Tingting", "那我们把发布时间定在下个月十号，大家觉得怎么样？"},
	{"Reed (Chinese (China mainland))", "我觉得时间有点紧，最好再留出两天处理线上的问题。"},
	{"Shelley (Chinese (China mainland))", "同意，我建议发布之前再安排一次完整的压力测试。"},
	{"Tingting", "好，那就定在十二号发布。浩然负责接口文档，嘉慧负责测试报告。"},
	{"Reed (Chinese (China mainland))", "没问题，文档我周五之前整理好，发到群里。"},
	{"Shelley (Chinese (China mainland))", "测试报告我会在发布前两天发给大家。"},
	{"Tingting", "最后提醒一下，周四下午三点还有一个评审会，请大家准时参加。"},
}

const gap = 0.7 // seconds of silence between turns

type fixture struct {
	meeting string       // the whole meeting
	turns   [][2]float64 // where each line of the script is in it
	voice   string       // one speaker's three turns, 2 s and more
	short   string       // a second of speech
	seconds float64
}

// makeMeeting speaks the script, each line a 16 kHz mono WAV, and joins
// them with silence between.
func makeMeeting(t *testing.T, dir string) fixture {
	t.Helper()
	run := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
	}
	silence := filepath.Join(dir, "gap.wav")
	run("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", fmt.Sprint(gap), "-c:a", "pcm_s16le", silence)
	var f fixture
	var list, voice bytes.Buffer
	at := 0.0
	for i, l := range script {
		aiff := filepath.Join(dir, fmt.Sprintf("p%d.aiff", i))
		wav := filepath.Join(dir, fmt.Sprintf("p%d.wav", i))
		run("say", "-v", l.voice, "-o", aiff, l.text)
		run("ffmpeg", "-v", "error", "-y", "-i", aiff, "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", wav)
		d := duration(t, wav)
		if i > 0 {
			fmt.Fprintf(&list, "file '%s'\n", silence)
			at += gap
		}
		fmt.Fprintf(&list, "file '%s'\n", wav)
		f.turns = append(f.turns, [2]float64{at, at + d})
		at += d
		if l.voice == script[1].voice {
			if voice.Len() > 0 {
				fmt.Fprintf(&voice, "file '%s'\n", silence)
			}
			fmt.Fprintf(&voice, "file '%s'\n", wav)
		}
	}
	concat := func(name string, list []byte) string {
		lst := filepath.Join(dir, name+".txt")
		if err := os.WriteFile(lst, list, 0o600); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, name+".wav")
		run("ffmpeg", "-v", "error", "-y", "-f", "concat", "-safe", "0", "-i", lst, "-c:a", "pcm_s16le", out)
		return out
	}
	f.meeting = concat("meeting", list.Bytes())
	f.voice = concat("voice", voice.Bytes())
	f.short = filepath.Join(dir, "short.wav")
	run("ffmpeg", "-v", "error", "-y", "-i", filepath.Join(dir, "p1.wav"), "-t", "1", "-c:a", "pcm_s16le", f.short)
	f.seconds = duration(t, f.meeting)
	return f
}

func duration(t *testing.T, path string) float64 {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// speechCLI is the speech CLI this module stands in for, "" when this Mac
// has none.
func speechCLI() string {
	if p := os.Getenv("ACTAVIVA_SPEECH_CLI"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	p := filepath.Join(home, ".agents/tools/speech-swift/.build/release/speech")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// cli runs the speech CLI and returns the JSON it prints after its other
// lines, and how long it took.
func cli(t *testing.T, args ...string) ([]byte, time.Duration) {
	t.Helper()
	start := time.Now()
	out, err := exec.Command(speechCLI(), args...).Output()
	took := time.Since(start)
	if err != nil {
		t.Fatalf("speech %v: %v", args, err)
	}
	i := bytes.IndexByte(out, '{')
	if i < 0 {
		t.Fatalf("speech %v printed no JSON: %s", args, out)
	}
	return out[i:], took
}

type diarization struct {
	Segments []struct {
		Start    float64 `json:"start"`
		End      float64 `json:"end"`
		Duration float64 `json:"duration"`
		Speaker  int     `json:"speaker"`
	} `json:"segments"`
	NumSpeakers       int         `json:"num_speakers"`
	SpeakerEmbeddings [][]float64 `json:"speaker_embeddings"`
}

func keys(t *testing.T, raw []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var segs []map[string]json.RawMessage
	_ = json.Unmarshal(m["segments"], &segs)
	var out []string
	for k := range m {
		out = append(out, k)
	}
	if len(segs) > 0 {
		for k := range segs[0] {
			out = append(out, "segments."+k)
		}
	}
	sort.Strings(out)
	return out
}

func cosine[T float32 | float64, U float32 | float64](a []T, b []U) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	return dot / math.Sqrt(na*nb)
}

// TestLive runs the models on a meeting spoken by the Mac's voices and
// compares diarization and embeddings with the speech CLI's. It loads and
// may download models, so it runs only with ACTAVIVA_SPEECH_LIVE=1.
func TestLive(t *testing.T) {
	if os.Getenv("ACTAVIVA_SPEECH_LIVE") == "" {
		t.Skip("set ACTAVIVA_SPEECH_LIVE=1 to run the models")
	}
	eng, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	logs := eng.OnLog(func(line string) { t.Log(line) })
	defer logs.Close()
	var downloads []Downloading
	dl := eng.OnDownload(func(d Downloading) {
		if d.Done || d.Error != "" || len(downloads) == 0 || d.Fraction-downloads[len(downloads)-1].Fraction > 0.1 {
			t.Logf("download %s %.0f%% done=%v %s", d.Model, d.Fraction*100, d.Done, d.Error)
		}
		downloads = append(downloads, d)
	})
	defer dl.Close()
	ctx := context.Background()
	f := makeMeeting(t, t.TempDir())
	t.Logf("meeting: %.2f s, %d turns", f.seconds, len(f.turns))
	compare := speechCLI() != ""
	if !compare {
		t.Log("no speech CLI here: nothing to compare with")
	}

	t.Run("Diarize", func(t *testing.T) {
		for _, speakers := range []int{0, 3} {
			var stages []Stage
			last := -1.0
			start := time.Now()
			raw, err := eng.Diarize(ctx, f.meeting, speakers, func(p Progress) error {
				if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
					stages = append(stages, p.Stage)
				}
				if p.Stage == Running {
					if p.Fraction < last {
						t.Errorf("progress went back from %.3f to %.3f", last, p.Fraction)
					}
					last = p.Fraction
				}
				return nil
			})
			cold := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			start = time.Now()
			again, err := eng.Diarize(ctx, f.meeting, speakers, nil)
			warm := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(raw, again) {
				t.Error("a second diarization differs")
			}
			var got diarization
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("%v: %s", err, raw)
			}
			t.Logf("speakers=%d: %d speakers, %d segments, %.2f s first, %.2f s warm, stages %v, progress to %.2f",
				speakers, got.NumSpeakers, len(got.Segments), cold.Seconds(), warm.Seconds(), stages, last)
			if got.NumSpeakers < 2 || len(got.Segments) < 3 || last != 1 {
				t.Fatalf("diarization %s", raw)
			}
			if !compare {
				continue
			}
			args := []string{"diarize", f.meeting, "--engine", "community1", "--json"}
			if speakers > 0 {
				args = append(args, "--num-speakers", strconv.Itoa(speakers))
			}
			ref, took := cli(t, args...)
			var want diarization
			if err := json.Unmarshal(ref, &want); err != nil {
				t.Fatal(err)
			}
			t.Logf("speakers=%d: the CLI took %.2f s", speakers, took.Seconds())
			if k, w := keys(t, raw), keys(t, ref); strings.Join(k, ",") != strings.Join(w, ",") {
				t.Errorf("keys %v, the CLI's %v", k, w)
			}
			if got.NumSpeakers != want.NumSpeakers || len(got.Segments) != len(want.Segments) {
				t.Fatalf("%d speakers in %d segments, the CLI %d in %d", got.NumSpeakers, len(got.Segments), want.NumSpeakers, len(want.Segments))
			}
			worst := 0.0
			for i, s := range got.Segments {
				w := want.Segments[i]
				worst = max(worst, math.Abs(s.Start-w.Start), math.Abs(s.End-w.End), math.Abs(s.Duration-w.Duration))
				if s.Speaker != w.Speaker {
					t.Errorf("segment %d is speaker %d, the CLI's %d", i, s.Speaker, w.Speaker)
				}
			}
			if len(got.SpeakerEmbeddings) != len(want.SpeakerEmbeddings) {
				t.Fatalf("%d speaker embeddings, the CLI %d", len(got.SpeakerEmbeddings), len(want.SpeakerEmbeddings))
			}
			least := 1.0
			for i := range got.SpeakerEmbeddings {
				least = min(least, cosine(got.SpeakerEmbeddings[i], want.SpeakerEmbeddings[i]))
			}
			// The CLI's keys come in no order: the same JSON is the same values.
			var a, b any
			_ = json.Unmarshal(raw, &a)
			_ = json.Unmarshal(ref, &b)
			t.Logf("speakers=%d: largest boundary difference %.4f s, least speaker embedding cosine %.6f, the same values as the CLI's: %v",
				speakers, worst, least, reflect.DeepEqual(a, b))
			if worst > 0.1 || least < 0.999 {
				t.Errorf("differs from the CLI: %.4f s, cosine %.6f", worst, least)
			}
		}
	})

	t.Run("Embed", func(t *testing.T) {
		dims := map[Embedder]int{WeSpeaker: 256, ReDimNet2: 192, CAMPlusPlus: 192}
		for _, e := range []Embedder{WeSpeaker, ReDimNet2, CAMPlusPlus} {
			start := time.Now()
			v, err := eng.Embed(ctx, f.voice, e)
			cold := time.Since(start)
			if err != nil {
				t.Fatalf("%s: %v", e, err)
			}
			start = time.Now()
			again, err := eng.Embed(ctx, f.voice, e)
			warm := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			if len(v) != dims[e] || cosine(v, again) < 0.999999 {
				t.Fatalf("%s: %d numbers, again %.6f", e, len(v), cosine(v, again))
			}
			line := fmt.Sprintf("%s: %d numbers, %.3f s first, %.3f s warm", e, len(v), cold.Seconds(), warm.Seconds())
			if compare {
				ref, took := cli(t, "embed-speaker", f.voice, "--engine", string(e), "--json")
				var r struct {
					Embedding []float64 `json:"embedding"`
					Elapsed   float64   `json:"elapsed"`
				}
				if err := json.Unmarshal(ref, &r); err != nil {
					t.Fatal(err)
				}
				c := cosine(v, r.Embedding)
				line += fmt.Sprintf("; cosine with the CLI's %.7f (the CLI took %.2f s, %.3f s of it embedding)", c, took.Seconds(), r.Elapsed)
				if c < 0.999 {
					t.Errorf("%s: cosine with the CLI's %.6f", e, c)
				}
			}
			t.Log(line)
		}
		if _, err := eng.Embed(ctx, f.short, ReDimNet2); !errors.Is(err, ErrTooShort) {
			t.Errorf("a second for ReDimNet2: %v", err)
		}
		if _, err := eng.Embed(ctx, filepath.Join(t.TempDir(), "none.wav"), WeSpeaker); !errors.Is(err, ErrUnreadable) {
			t.Errorf("no file: %v", err)
		}
		if _, err := eng.Embed(ctx, f.voice, Embedder("nope")); err == nil {
			t.Error("an unknown embedder embedded")
		}
	})

	t.Run("Transcribe", func(t *testing.T) {
		for _, warm := range []bool{false, true} {
			var stages []Stage
			last, lastSeconds := -1.0, -1.0
			start := time.Now()
			// ACTAVIVA_SPEECH_MODEL tries another model than DefaultModel.
			opts := Options{Language: "Chinese", Model: os.Getenv("ACTAVIVA_SPEECH_MODEL")}
			tr, err := eng.Transcribe(ctx, f.meeting, opts, func(p Progress) error {
				if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
					stages = append(stages, p.Stage)
				}
				if p.Stage == Running {
					if p.Fraction < last || p.Seconds < lastSeconds {
						t.Errorf("progress went back: %+v", p)
					}
					last, lastSeconds = p.Fraction, p.Seconds
				}
				return nil
			})
			took := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("warm=%v: %d segments in %.2f s (%.1f× real time), model %s, language %q, stages %v, progress to %.2f (%.1f s)",
				warm, len(tr.Segments), took.Seconds(), f.seconds/took.Seconds(), tr.Model, tr.Language, stages, last, lastSeconds)
			if last != 1 || math.Abs(tr.Seconds-f.seconds) > 0.05 {
				t.Errorf("progress to %.2f, %.2f s of %.2f", last, tr.Seconds, f.seconds)
			}
			if warm {
				continue
			}
			var heard strings.Builder
			prev := 0.0
			for i, s := range tr.Segments {
				t.Logf("  [%6.2f – %6.2f] %s", s.Start, s.End, s.Text)
				if s.Start < prev-1e-9 || s.End <= s.Start || s.End > tr.Seconds+0.05 {
					t.Errorf("segment %d [%.3f, %.3f] after %.3f", i, s.Start, s.End, prev)
				}
				prev = s.End
				heard.WriteString(s.Text)
			}
			for i, turn := range f.turns {
				covered := 0.0
				for _, s := range tr.Segments {
					covered += max(0, min(s.End, turn[1])-max(s.Start, turn[0]))
				}
				if covered < 0.5*(turn[1]-turn[0]) {
					t.Errorf("turn %d [%.2f, %.2f] is %.2f s covered", i, turn[0], turn[1], covered)
				}
			}
			var said strings.Builder
			for _, l := range script {
				said.WriteString(l.text)
			}
			cer := errorRate(hanzi(said.String()), hanzi(heard.String()))
			t.Logf("character error rate %.3f (%d characters said)", cer, len(hanzi(said.String())))
			if cer > 0.15 {
				t.Errorf("character error rate %.3f", cer)
			}
		}
		if _, err := eng.Transcribe(ctx, f.meeting, Options{Model: "nope"}, nil); !errors.Is(err, ErrUnknownModel) {
			t.Errorf("an unknown model: %v", err)
		}
		canceled, cancel := context.WithCancel(ctx)
		go func() { time.Sleep(300 * time.Millisecond); cancel() }()
		start := time.Now()
		if _, err := eng.Transcribe(canceled, f.meeting, Options{Language: "zh"}, nil); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled: %v", err)
		}
		t.Logf("canceled after %.2f s", time.Since(start).Seconds())
	})

	t.Run("Models", func(t *testing.T) {
		for _, m := range eng.Models() {
			t.Logf("%-40s %-12s %-8s present=%-5v %7.1f MB (about %7.1f MB) %s", m.ID, m.Name, m.Use, m.Present, float64(m.Bytes)/1e6, float64(m.Size)/1e6, m.Dir)
			if m.Use != Recognition || m.Name == DefaultModel {
				if !m.Present || m.Bytes == 0 {
					t.Errorf("%s is missing after use", m.ID)
				}
			}
		}
		if err := eng.Download(ctx, DefaultModel); err != nil {
			t.Errorf("downloading what is there: %v", err)
		}
		for _, name := range []string{"nope", ""} {
			if err := eng.Download(ctx, name); !errors.Is(err, ErrUnknownModel) {
				t.Errorf("downloading %q: %v", name, err)
			}
			if err := eng.Load(ctx, name); !errors.Is(err, ErrUnknownModel) {
				t.Errorf("loading %q: %v", name, err)
			}
		}
		for _, name := range []string{"community1", string(WeSpeaker), string(ReDimNet2), string(CAMPlusPlus), DefaultModel} {
			start := time.Now()
			if err := eng.Load(ctx, name); err != nil {
				t.Errorf("loading %s: %v", name, err)
			}
			t.Logf("Load(%q), loaded already: %.3f s", name, time.Since(start).Seconds())
		}
	})
}

// hanzi keeps the letters and digits of s.
func hanzi(s string) []rune {
	var out []rune
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, r)
		}
	}
	return out
}

// errorRate is the edit distance from a to b over the length of a.
func errorRate(a, b []rune) float64 {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return float64(prev[len(b)]) / float64(max(1, len(a)))
}

// Models come from the mirror when Hugging Face can't be reached. Run it with
// an address nothing answers at and an empty cache, both set outside, where
// Swift reads them:
//
//	ACTAVIVA_SPEECH_HUB=1 HF_ENDPOINT=http://127.0.0.1:9 QWEN3_CACHE_DIR=$(mktemp -d) go test -run TestMirror -v ./modules/speech
func TestMirror(t *testing.T) {
	if os.Getenv("ACTAVIVA_SPEECH_HUB") == "" {
		t.Skip("set ACTAVIVA_SPEECH_HUB=1 to download two small models from the mirror")
	}
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer e.OnLog(func(line string) { t.Log(line) }).Close()
	present := func(id string) bool {
		for _, m := range e.Models() {
			if m.ID == id {
				return m.Present
			}
		}
		t.Fatalf("no model %s", id)
		return false
	}
	const vad, voice = "aufklarer/Silero-VAD-v6.2.1-MLX", "aufklarer/WeSpeaker-ResNet34-LM-CoreML"
	if present(vad) || present(voice) {
		t.Fatal("point QWEN3_CACHE_DIR at an empty folder")
	}
	e.SetHub(HubHuggingFace)
	if err := e.Download(t.Context(), vad); !errors.Is(err, ErrDownload) {
		t.Fatalf("Hugging Face alone, unreachable: %v, want ErrDownload", err)
	}
	e.SetHub(HubAuto)
	if err := e.Download(t.Context(), voice); err != nil || !present(voice) {
		t.Fatalf("auto: %v, present %v", err, present(voice))
	}
	e.SetHub(HubMirror)
	if err := e.Download(t.Context(), vad); err != nil || !present(vad) {
		t.Fatalf("mirror: %v, present %v", err, present(vad))
	}
}

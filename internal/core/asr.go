package core

// Transcribing a recording through a speech-to-text service: the oMLX app on
// this Mac (the default) or any OpenAI-compatible one. This is the Go form of
// the mlx-audio-transcription skill's HTTP backend (scripts/omlx_transcribe.py,
// as `transcribe.py --backend omlx --no-fallback` or `--backend api` runs it),
// kept step for step so the same answers make the same files:
//
//	silences  ffmpeg's silencedetect, -40 dB for a second, on the 16 kHz samples
//	chunks    the speech, gaps under 0.6 s merged, padded 0.3 s, 0.6 to 60 s long
//	requests  one POST per chunk, three tries each, and when the model
//	          loops, again with a little silence around the chunk
//	text      repetition loops collapsed, chunks of only fillers dropped, each
//	          server timings retained when supplied, sentences estimated otherwise
//	files     <stem>.json, .srt, .md and .txt, as the skill writes them
//
// Where Python's arithmetic decides a value (round, sum, int), it is done the
// same way here, so timestamps match to the millisecond.

import (
	"actaviva/internal/i18n"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The skill's model for oMLX when the settings name none.
const omlxASRModel = "mlx-community--Qwen3-ASR-1.7B-8bit"

// How the skill finds speech and cuts it (its defaults: silencedetect
// noise=-40dB:d=1.0, --merge-gap 0.6, --pad 0.3, --chunk-seconds 60,
// --min-speech 0.6).
const (
	// vadQuiet is -40 dB on 16-bit samples as silencedetect rounds it,
	// int16(0.01 × 32767): a sample is quiet when -327 < x < 327.
	vadQuiet      = 327
	vadMinSilence = 1.0
	vadMergeGap   = 0.6
	vadPad        = 0.3
	vadMaxChunk   = 60.0
	vadMinSpeech  = 0.6

	// oMLX automatic detection only: pass 1 splits at sentence pauses to probe
	// each sentence's language (filtering raw bursts shorter than omlxAutoMinRaw
	// before padding), then adjacent same-language sentences merge back into
	// baseline-style contextual chunks for pass 2.
	omlxAutoSilence    = 0.38
	omlxAutoPad        = 0.15
	omlxAutoMergeGap   = 0.04
	omlxAutoMinRaw     = 0.10
	omlxProbeMaxTokens = 6
	omlxGroundedMin    = 1.5
)

// loopPads are the silences (before, after) a chunk is sent with, tried in
// turn while the model's answer is a loop.
var loopPads = [][2]float64{{0, 0}, {0.3, 0.2}, {0.15, 0.2}, {0.45, 0.2}}

// The wait between a chunk's tries (2 s, then 4 s) and the time each try may
// take, as in the skill; tests shorten them.
var (
	asrRetryWait = 2 * time.Second
	asrTimeout   = 600 * time.Second
)

// Transcript is a transcription as the skill writes it to <stem>.json, what
// the importer and the merge stage read.
type Transcript struct {
	// SourceFile is the audio, an absolute path; the Markdown is titled by
	// its name.
	SourceFile string
	// Engine says who transcribed: "oMLX / <model>" for the skill's backend.
	Engine string
	Model  string
	// Language is the language asked for, "" for auto.
	Language string
	// Duration is the audio's length and Speech the part of it sent to the
	// model, in seconds.
	Duration float64
	Speech   float64
	// Chunks is how many pieces the speech went in.
	Chunks   int
	Segments []Segment
	Gaps     []ASRGap
	// Errors are the chunks that failed: "chunk <i>: <reason>".
	Errors []string
}

// Segment is a stretch of a transcript, its times in seconds.
type Segment struct {
	Start float64
	End   float64
	Text  string
}

// TranscribeFile transcribes wav, 16 kHz mono 16-bit PCM (the prepare stage's
// audio16k.wav), into outDir as <stem>.json, .srt, .md and .txt, the way the
// skill's transcribe.py does with the same settings: oMLX by default, checked
// first and asked with its own key, or else the OpenAI-compatible service a
// names, with a.APIKey. lang is a language's name or code, or "auto".
// progress, when set, hears after each chunk.
//
// A chunk that still fails after its tries is left out and listed under the
// transcript's errors, as the skill does. What fails before the requests (no
// oMLX key, oMLX not healthy, audio it can't read), a cancelled ctx and files
// that can't be written return an error, the files unwritten.
func TranscribeFile(ctx context.Context, a ASRSettings, wav, lang, outDir string, progress func(done, total int)) error {
	t, err := RecognizeService(ctx, a, wav, lang, true, progress)
	if err != nil {
		return err
	}
	if outDir == "" {
		outDir = filepath.Join(filepath.Dir(t.SourceFile), "transcripts")
	}
	return WriteTranscript(outDir, asrStem(t.SourceFile, outDir), t)
}

// RecognizeService does not write any files. A caller with a backup can
// stop at the first unrecoverable chunk instead of retrying a failed service
// for every minute of a meeting. The low-level exporter retains partials.
func RecognizeService(ctx context.Context, a ASRSettings, wav, lang string, allowPartial bool, progress func(done, total int)) (Transcript, error) {
	j, err := newASRJob(ctx, a)
	if err != nil {
		return Transcript{}, err
	}
	j.language = normalizeLanguage(lang)
	src := resolvePath(wav)
	w, err := openWAV(src)
	if err != nil {
		return Transcript{}, err
	}
	defer w.f.Close()
	duration := w.duration()
	if duration <= 0 {
		return Transcript{}, fmt.Errorf("%s: could not read duration", filepath.Base(src))
	}
	runs, err := w.silences(vadQuiet, int64(math.Round(vadMinSilence*float64(w.rate))))
	if err != nil {
		return Transcript{}, err
	}
	limit := vadMaxChunk
	if j.provider == "ling" || j.provider == "zhipu" {
		// Both reject files longer than 30 seconds. Reserve space for the
		// silence added on a repetition retry and for sample rounding.
		limit = 29
	}
	baseSilences := silenceSeconds(runs, w.rate, duration)
	var chunks [][2]float64
	var chunkLangs []string
	twoPass := j.provider == "omlx" && j.language == ""
	if twoPass {
		pauses, err := w.silences(vadQuiet, int64(math.Round(omlxAutoSilence*float64(w.rate))))
		if err != nil {
			return Transcript{}, err
		}
		sents := buildAutoChunks(duration, silenceSeconds(pauses, w.rate, duration), omlxAutoPad, omlxAutoMergeGap, limit, omlxAutoMinRaw)
		langs := make([]string, len(sents))
		for i, s := range sents {
			frames, err := w.cut(s[0], s[1])
			if err != nil {
				return Transcript{}, err
			}
			detected, err := j.probeLanguage(ctx, frames, w.rate)
			if err != nil {
				if ctx.Err() != nil {
					return Transcript{}, ctx.Err()
				}
				logf("transcribe: %s probe %d: %v", filepath.Base(src), i, err)
			} else {
				langs[i] = detected
			}
			if progress != nil && len(sents) > 0 {
				progress(200*(i+1)/len(sents), 1000)
			}
		}
		chunks, chunkLangs = mergeProbedChunks(duration, baseSilences, sents, langs, limit)
	} else {
		chunks = buildChunks(duration, baseSilences, vadPad, vadMergeGap, limit, vadMinSpeech)
	}
	lengths := make([]float64, len(chunks))
	for i, c := range chunks {
		lengths[i] = c[1] - c[0]
	}

	answers := make([]asrAnswer, len(chunks))
	run := waveRunOf(ctx)
	parts, err := run.load(src, a, j.language, len(chunks))
	if err != nil {
		return Transcript{}, err
	}
	var failed []string
	for i, c := range chunks {
		if run != nil {
			if i < len(parts.Answers) {
				saved := parts.Answers[i]
				answers[i] = asrAnswer{text: saved.Text, segments: saved.Segments}
				continue
			}
			if run.paused() {
				return Transcript{}, errJobPaused
			}
			run.part = i + 1
		}
		frames, err := w.cut(c[0], c[1])
		if err != nil {
			return Transcript{}, err
		}
		langOverride := j.language
		if twoPass {
			langOverride = chunkLangs[i]
		}
		text, err := j.transcribeWith(ctx, frames, w.rate, estimateMaxTokens(c[1]-c[0]), langOverride)
		if err != nil {
			if ctx.Err() != nil {
				return Transcript{}, ctx.Err()
			}
			if !allowPartial {
				return Transcript{}, i18n.Error("转写失败：%s", asrReason(err.Error()))
			}
			failed = append(failed, fmt.Sprintf("chunk %d: %v", i, err))
			logf("transcribe: %s chunk %d: %v", filepath.Base(src), i, err)
		}
		if run != nil {
			parts.Answers = append(parts.Answers, savedAnswer{text.text, text.segments})
			if err := commitPart(wavePartsPath(run.id), parts); err != nil {
				return Transcript{}, err
			}
			_ = os.Remove(markerPath(run.id, run.stage))
		}
		answers[i] = text
		if progress != nil {
			if twoPass {
				progress(200+800*(i+1)/len(chunks), 1000)
			} else {
				progress(i+1, len(chunks))
			}
		}
	}

	engine := "oMLX"
	if j.api {
		engine = ASRName(a)
	}
	return Transcript{
		SourceFile: src, Engine: engine + " / " + j.model, Model: j.model, Language: j.language,
		Duration: duration, Speech: pySum(lengths), Chunks: len(chunks),
		Segments: chunkSegments(chunks, answers), Errors: failed,
	}, nil
}

// MARK: - The service

// asrJob is where a transcription's requests go and what they say.
type asrJob struct {
	provider                       string
	settings                       ASRSettings
	endpoint, key, model, language string
	// External APIs have their own credentials and return JSON.
	api, verbose bool
}

func newASRJob(ctx context.Context, a ASRSettings) (*asrJob, error) {
	if a.Provider != "" && a.Provider != "omlx" {
		model := ASRModel(a)
		// Whisper can return timed segments. GPT transcription models and
		// providers with custom multipart schemas only accept plain JSON.
		// A custom gateway may support either.
		verbose := a.Provider != "elevenlabs" && a.Provider != "zhipu" && a.Provider != "siliconflow" && a.Provider != "qwen" && a.Provider != "ling" &&
			(strings.Contains(strings.ToLower(model), "whisper") || (a.Provider == "custom" && !strings.HasPrefix(model, "gpt-")))
		return &asrJob{provider: a.Provider, settings: a, endpoint: ASREndpoint(a), key: pyTrim(a.APIKey), model: model, api: true, verbose: verbose}, nil
	}
	a.Provider = "omlx"
	j := &asrJob{provider: "omlx", settings: a, endpoint: ASREndpoint(a), model: a.Model}
	if j.model == "" {
		j.model = omlxASRModel
	}
	j.key = pyTrim(a.APIKey)
	if j.key == "" && ProviderOf("omlx").AtDefault(a.BaseURL) {
		var err error
		if j.key, err = omlxASRKey(); err != nil {
			return nil, err
		}
	}
	if err := omlxHealthy(ctx, j.endpoint); err != nil {
		return nil, err
	}
	return j, nil
}

// omlxASRKey finds the oMLX app's key as the skill does: OMLX_API_KEY, then
// auth.api_key in its settings (OMLXSettings, then ~/.config/omlx/settings.json).
func omlxASRKey() (string, error) {
	if k := pyTrim(os.Getenv("OMLX_API_KEY")); k != "" {
		return k, nil
	}
	paths := []string{OMLXSettings}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".config", "omlx", "settings.json"))
	}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var v struct {
			Auth *struct {
				APIKey string `json:"api_key"`
			} `json:"auth"`
		}
		if json.Unmarshal(raw, &v) != nil || v.Auth == nil {
			continue
		}
		if k := pyTrim(v.Auth.APIKey); k != "" {
			return k, nil
		}
	}
	return "", errors.New("no oMLX API key found: start the oMLX app, or set OMLX_API_KEY " +
		"(the key is kept in ~/.omlx/settings.json under auth.api_key)")
}

// omlxHealthy asks oMLX's /health whether it is ready, as the skill does
// before it transcribes anything.
func omlxHealthy(ctx context.Context, endpoint string) error {
	base := endpointBase(endpoint)
	fail := func(why any) error { return fmt.Errorf("oMLX is not healthy at %s: %v", base, why) }
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := serviceClient.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fail(fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	var h struct {
		Status any `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&h); err != nil {
		return fail(err)
	}
	if h.Status != "healthy" {
		return fail("status != healthy")
	}
	return nil
}

// endpointBase turns .../v1/audio/transcriptions into the server's root.
func endpointBase(endpoint string) string {
	v := strings.TrimRight(endpoint, "/")
	for _, suffix := range []string{"/v1/audio/transcriptions", "/v1"} {
		if strings.HasSuffix(v, suffix) {
			v = strings.TrimSuffix(v, suffix)
			break
		}
	}
	return strings.TrimRight(v, "/")
}

type asrAnswer struct {
	text     string
	language string
	segments []Segment
}

// transcribeWith sends one chunk with an explicit language ("" for auto),
// again with silence around it while the answer is a loop (100 characters or
// more, over half of them repeats the cleanup takes out), and returns the
// cleaned text of the best answer: one that isn't a loop, else the longest.
func (j *asrJob) transcribeWith(ctx context.Context, frames []byte, rate, maxTokens int, lang string) (asrAnswer, error) {
	best, bestClean, bestLen := asrAnswer{}, -1, -1
	for _, p := range loopPads {
		raw, err := j.requestWith(ctx, wavBytes(frames, rate, p[0], p[1]), maxTokens, lang)
		if err != nil {
			return asrAnswer{}, err
		}
		cleaned := cleanChunkText(raw.text)
		n, m := runeLen(raw.text), runeLen(cleaned)
		severe := n >= 100 && float64(m) < 0.5*float64(n)
		clean := 1
		if severe {
			clean = 0
		}
		if clean > bestClean || (clean == bestClean && m > bestLen) {
			raw.text = cleaned
			if severe {
				raw.segments = nil
			}
			for i := range raw.segments {
				raw.segments[i].Start -= p[0]
				raw.segments[i].End -= p[0]
			}
			best, bestClean, bestLen = raw, clean, m
		}
		if !severe {
			break
		}
	}
	return best, nil
}

// probeLanguage asks oMLX for just enough tokens to identify a sentence's
// spoken language without decoding its full text.
func (j *asrJob) probeLanguage(ctx context.Context, frames []byte, rate int) (string, error) {
	ans, err := j.requestWith(ctx, wavBytes(frames, rate, 0, 0), omlxProbeMaxTokens, "")
	if err != nil {
		return "", err
	}
	return ans.language, nil
}

// request posts a chunk using j.language.
func (j *asrJob) request(ctx context.Context, audio []byte, maxTokens int) (asrAnswer, error) {
	return j.requestWith(ctx, audio, maxTokens, j.language)
}

// requestWith posts a chunk, three tries in all, or one for a test.
func (j *asrJob) requestWith(ctx context.Context, audio []byte, maxTokens int, lang string) (asrAnswer, error) {
	fields := [][2]string{{"model", j.model}}
	switch {
	case j.provider == "elevenlabs":
		fields = [][2]string{{"model_id", j.model}, {"timestamps_granularity", "word"}, {"tag_audio_events", "false"}}
		if field, val := ASRLanguageParam(j.settings, lang); field != "" {
			fields = append(fields, [2]string{field, val})
		}
	case j.provider == "zhipu":
		fields = append(fields, [2]string{"stream", "false"})
	case j.provider == "siliconflow":
		// SiliconFlow /v1/audio/transcriptions accepts only file and model.
	case j.provider == "qwen": // input_audio is sent as JSON in post.
	case j.api:
		format := "json"
		if j.verbose {
			format = "verbose_json"
		}
		fields = append(fields, [2]string{"response_format", format})
		if field, val := ASRLanguageParam(j.settings, lang); field != "" {
			fields = append(fields, [2]string{field, val})
		}
	default:
		tokens := max(64, maxTokens)
		if maxTokens > 0 && maxTokens < 64 {
			tokens = maxTokens
		}
		fields = append(fields, [2]string{"max_tokens", strconv.Itoa(tokens)})
		if field, val := ASRLanguageParam(j.settings, lang); field != "" {
			fields = append(fields, [2]string{field, val})
		}
	}
	var last error
	for attempt := 1; attempt <= tries(ctx); attempt++ {
		text, err := j.post(ctx, fields, audio, lang)
		if j.verbose && errors.Is(err, errASRFormat) {
			j.verbose = false
			fields[1][1] = "json"
			text, err = j.post(ctx, fields, audio, lang)
		}
		if err == nil {
			return text, nil
		}
		if ctx.Err() != nil {
			return asrAnswer{}, ctx.Err()
		}
		last = err
		if attempt < tries(ctx) {
			sleepCtx(ctx, time.Duration(attempt)*asrRetryWait)
			if ctx.Err() != nil {
				return asrAnswer{}, ctx.Err()
			}
		}
	}
	return asrAnswer{}, fmt.Errorf("transcription request failed: %v", last)
}

var errASRFormat = errors.New("unsupported transcription format")

func (j *asrJob) post(ctx context.Context, fields [][2]string, audio []byte, lang string) (asrAnswer, error) {
	var body []byte
	var contentType string
	if j.provider == "qwen" {
		contentType = "application/json"
		options := map[string]any{"enable_itn": false}
		if field, val := ASRLanguageParam(j.settings, lang); field != "" {
			options[field] = val
		}
		// Inline WAV only. No external file host or public recording URL.
		data := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(audio)
		body, _ = json.Marshal(F{"model": j.model, "stream": false, "asr_options": options,
			"messages": []F{{"role": "user", "content": []F{{"type": "input_audio", "input_audio": F{"data": data}}}}}})
	} else {
		body, contentType = asrMultipart(fields, audio)
	}
	ctx, cancel := context.WithTimeout(ctx, asrTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, j.endpoint, bytes.NewReader(body))
	if err != nil {
		return asrAnswer{}, err
	}
	if j.provider == "elevenlabs" {
		req.Header.Set("xi-api-key", j.key)
	} else if j.key != "" {
		req.Header.Set("Authorization", "Bearer "+j.key)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := serviceClient.Do(req)
	if err != nil {
		return asrAnswer{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return asrAnswer{}, err
	}
	if j.verbose && (resp.StatusCode == 400 || resp.StatusCode == 415 || resp.StatusCode == 422) {
		return asrAnswer{}, errASRFormat
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if j.api {
			// An upstream error may quote the request, including inline audio.
			return asrAnswer{}, fmt.Errorf("HTTP %d from the service", resp.StatusCode)
		}
		return asrAnswer{}, fmt.Errorf("HTTP %d from oMLX: %s", resp.StatusCode, firstRunes(string(raw), 300))
	}
	if j.provider == "qwen" {
		var result struct {
			Choices []struct {
				Finish  string `json:"finish_reason"`
				Message struct{ Content *string }
			}
		}
		if err := json.Unmarshal(raw, &result); err != nil || len(result.Choices) == 0 || result.Choices[0].Message.Content == nil ||
			(result.Choices[0].Finish != "" && result.Choices[0].Finish != "stop") {
			return asrAnswer{}, errors.New("invalid Qwen transcription response")
		}
		return asrAnswer{text: pyTrim(*result.Choices[0].Message.Content)}, nil
	}
	if j.provider == "elevenlabs" {
		return parseScribe(raw)
	}
	return parseASRAnswer(raw)
}

// Scribe returns words and separate spaces. Align the words against the
// full text so punctuation, whitespace and languages without spaces survive.
// A partial or mismatched alignment falls back to timing the complete text.
func parseScribe(raw []byte) (asrAnswer, error) {
	var response struct {
		Text  *string
		Words json.RawMessage
	}
	if err := json.Unmarshal(raw, &response); err != nil || response.Text == nil {
		return asrAnswer{}, errors.New("invalid Scribe transcription response")
	}
	answer := asrAnswer{text: pyTrim(*response.Text)}
	var words []struct {
		Text       string
		Start, End *float64
	}
	if json.Unmarshal(response.Words, &words) != nil {
		return answer, nil
	}
	rest := answer.text
	var parts []Segment
	var part Segment
	var previousStart float64
	for _, w := range words {
		word := pyTrim(w.Text)
		if word == "" {
			continue
		}
		trimmed := strings.TrimLeftFunc(rest, unicode.IsSpace)
		if !strings.HasPrefix(trimmed, word) || w.Start == nil || w.End == nil || *w.Start < previousStart || *w.End <= *w.Start || *w.End < part.End {
			return answer, nil
		}
		previousStart = *w.Start
		if part.Text != "" {
			last, _ := utf8.DecodeLastRuneInString(part.Text)
			if strings.ContainsRune(sentenceEnds+".", last) || *w.Start-part.End >= 1 || *w.Start-part.Start >= 15 {
				parts = append(parts, part)
				part = Segment{}
			}
		}
		if part.Text == "" {
			part.Start = *w.Start
		} else {
			part.Text += rest[:len(rest)-len(trimmed)]
		}
		part.End = *w.End
		part.Text += word
		rest = trimmed[len(word):]
	}
	if rest == "" && part.Text != "" {
		answer.segments = append(parts, part)
	}
	return answer, nil
}

// Some servers include segments even for JSON. If any timestamp is
// missing or malformed, keep the text and estimate times for that chunk.
func parseASRAnswer(raw []byte) (asrAnswer, error) {
	var payload *struct {
		Text     string
		Language string
		Segments json.RawMessage
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return asrAnswer{}, err
	}
	if payload == nil {
		return asrAnswer{}, errors.New("empty transcription response")
	}
	out := asrAnswer{text: pyTrim(payload.Text), language: NormalizeLanguage(payload.Language)}
	var parts []struct {
		Start, End *float64
		Text       string
	}
	if json.Unmarshal(payload.Segments, &parts) != nil {
		return out, nil
	}
	var words []string
	valid := true
	for _, part := range parts {
		text := pyTrim(part.Text)
		if text == "" {
			continue
		}
		words = append(words, text)
		if part.Start == nil || part.End == nil || *part.End <= *part.Start || *part.Start < 0 {
			valid = false
			continue
		}
		out.segments = append(out.segments, Segment{*part.Start, *part.End, text})
	}
	if !valid {
		out.segments = nil
	}
	if out.text == "" {
		out.text = strings.Join(words, " ")
	}
	return out, nil
}

// asrMultipart is the skill's form: the fields in order, then the chunk as
// file=chunk.wav.
func asrMultipart(fields [][2]string, audio []byte) ([]byte, string) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	boundary := "----omlx-asr-" + hex.EncodeToString(b)
	var body bytes.Buffer
	for _, f := range fields {
		fmt.Fprintf(&body, "--%s\r\nContent-Disposition: form-data; name=\"%s\"\r\n\r\n%s\r\n", boundary, f[0], f[1])
	}
	fmt.Fprintf(&body, "--%s\r\nContent-Disposition: form-data; name=\"file\"; filename=\"chunk.wav\"\r\n"+
		"Content-Type: audio/wav\r\n\r\n", boundary)
	body.Write(audio)
	fmt.Fprintf(&body, "\r\n--%s--\r\n", boundary)
	return body.Bytes(), "multipart/form-data; boundary=" + boundary
}

// estimateMaxTokens bounds what the model may write for a chunk, so a loop
// on music or noise can't run away: 7.5 a second and 60 more, 160 to 2000.
func estimateMaxTokens(seconds float64) int {
	return max(160, min(2000, int(seconds*7.5)+60))
}

// MARK: - Audio

// wavFile is mono 16-bit PCM, read where it lies.
type wavFile struct {
	f      *os.File
	rate   int
	offset int64 // where the samples start
	frames int64
}

func openWAV(path string) (*wavFile, error) {
	w, err := openPCM(path)
	if err == nil && w.rate != 16000 {
		w.f.Close()
		return nil, fmt.Errorf("%s: want 16 kHz, not %d Hz", filepath.Base(path), w.rate)
	}
	return w, err
}

// openPCM opens a mono 16-bit PCM WAV of any rate.
func openPCM(path string) (*wavFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	w, err := readWAVHeader(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return w, nil
}

func readWAVHeader(f *os.File) (*wavFile, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	head := make([]byte, 12)
	if _, err := f.ReadAt(head, 0); err != nil || string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return nil, errors.New("not a WAV file")
	}
	var format, channels, bits uint16
	var rate uint32
	haveFmt := false
	chunk := make([]byte, 8)
	for pos := int64(12); pos+8 <= size; {
		if _, err := f.ReadAt(chunk, pos); err != nil {
			return nil, err
		}
		id, n := string(chunk[:4]), int64(binary.LittleEndian.Uint32(chunk[4:]))
		body := pos + 8
		switch id {
		case "fmt ":
			if n < 16 {
				return nil, errors.New("bad fmt chunk")
			}
			fm := make([]byte, min(n, 40))
			if _, err := f.ReadAt(fm, body); err != nil {
				return nil, err
			}
			format, channels = binary.LittleEndian.Uint16(fm), binary.LittleEndian.Uint16(fm[2:])
			rate, bits = binary.LittleEndian.Uint32(fm[4:]), binary.LittleEndian.Uint16(fm[14:])
			if format == 0xFFFE && len(fm) >= 26 { // WAVE_FORMAT_EXTENSIBLE: the sub-format says
				format = binary.LittleEndian.Uint16(fm[24:])
			}
			haveFmt = true
		case "data":
			if !haveFmt {
				return nil, errors.New("no fmt chunk before the data")
			}
			if format != 1 || channels != 1 || bits != 16 || rate == 0 {
				return nil, fmt.Errorf("want mono 16-bit PCM, not format %d, %d Hz, %d channels, %d bits",
					format, rate, channels, bits)
			}
			// A header written while streaming may say more than is there.
			n = min(n, size-body)
			return &wavFile{f: f, rate: int(rate), offset: body, frames: n / 2}, nil
		}
		pos = body + n + n&1
	}
	return nil, errors.New("no audio data")
}

// duration is the length ffprobe reports for the file: its samples, to the
// microsecond (rounded as libavformat rescales).
func (w *wavFile) duration() float64 {
	us := (w.frames*1_000_000 + int64(w.rate)/2) / int64(w.rate)
	return float64(us) / 1e6
}

// silences finds what ffmpeg's silencedetect does: runs of at least minRun
// samples with -quiet < x < quiet, as [first quiet sample, first loud one),
// the last one ending with the audio.
func (w *wavFile) silences(quiet int16, minRun int64) ([][2]int64, error) {
	var out [][2]int64
	run, start := int64(0), int64(-1)
	r := io.NewSectionReader(w.f, w.offset, w.frames*2)
	buf := make([]byte, 64<<10)
	var i int64
	for {
		n, err := io.ReadFull(r, buf)
		for k := 0; k+1 < n; k += 2 {
			x := int16(binary.LittleEndian.Uint16(buf[k:]))
			if x < quiet && x > -quiet {
				if start < 0 {
					if run++; run >= minRun {
						start = i + 1 - minRun
					}
				}
			} else {
				if start >= 0 {
					out = append(out, [2]int64{start, i})
				}
				run, start = 0, -1
			}
			i++
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if start >= 0 {
		out = append(out, [2]int64{start, i})
	}
	return out, nil
}

// silenceSeconds turns sample runs into the skill's silences: seconds within
// the audio, rounded to the millisecond.
func silenceSeconds(runs [][2]int64, rate int, duration float64) [][2]float64 {
	var out [][2]float64
	for _, r := range runs {
		start := math.Max(0, float64(r[0])/float64(rate))
		end := math.Min(duration, float64(r[1])/float64(rate))
		if end > start {
			out = append(out, [2]float64{pyRound(start, 3), pyRound(end, 3)})
		}
	}
	return out
}

// buildChunks is what lies between the silences, gaps of at most mergeGap
// joined, padded, those shorter than minSpeech dropped and those longer than
// maxChunk cut into equal parts; rounded to the millisecond.
func buildChunks(duration float64, silences [][2]float64, pad, mergeGap, maxChunk, minSpeech float64) [][2]float64 {
	sorted := append([][2]float64(nil), silences...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i][0] != sorted[j][0] {
			return sorted[i][0] < sorted[j][0]
		}
		return sorted[i][1] < sorted[j][1]
	})
	var speech [][2]float64
	cursor := 0.0
	for _, s := range sorted {
		if s[0] > cursor {
			speech = append(speech, [2]float64{cursor, math.Min(s[0], duration)})
		}
		cursor = math.Max(cursor, s[1])
	}
	if cursor < duration {
		speech = append(speech, [2]float64{cursor, duration})
	}

	var merged [][2]float64
	for _, s := range speech {
		if s[1]-s[0] <= 0 {
			continue
		}
		if n := len(merged); n > 0 && s[0]-merged[n-1][1] <= mergeGap {
			merged[n-1][1] = s[1]
		} else {
			merged = append(merged, s)
		}
	}

	var padded [][2]float64
	for _, s := range merged {
		start, end := math.Max(0, s[0]-pad), math.Min(duration, s[1]+pad)
		if n := len(padded); n > 0 && start-padded[n-1][1] <= mergeGap {
			padded[n-1][1] = end
		} else {
			padded = append(padded, [2]float64{start, end})
		}
	}

	var chunks [][2]float64
	for _, s := range padded {
		length := s[1] - s[0]
		if length < minSpeech {
			continue
		}
		if length <= maxChunk {
			chunks = append(chunks, s)
			continue
		}
		pieces := max(1, int(math.Ceil(length/maxChunk)))
		step := length / float64(pieces)
		for i := 0; i < pieces; i++ {
			// float64(…) keeps each product rounded on its own, as Python does
			// (no fused multiply-add).
			chunks = append(chunks, [2]float64{s[0] + float64(float64(i)*step), s[0] + float64(float64(i+1)*step)})
		}
	}
	for i := range chunks {
		chunks[i] = [2]float64{pyRound(chunks[i][0], 3), pyRound(chunks[i][1], 3)}
	}
	return chunks
}

// buildAutoChunks splits audio at sentence pauses for oMLX automatic language
// detection. Unlike buildChunks, it filters impulsive bursts shorter than minRaw
// before padding and keeps every real short utterance in its own chunk so a
// short sentence is not absorbed into an adjacent chunk of another language.
func buildAutoChunks(duration float64, silences [][2]float64, pad, mergeGap, maxChunk, minRaw float64) [][2]float64 {
	sorted := append([][2]float64(nil), silences...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i][0] != sorted[j][0] {
			return sorted[i][0] < sorted[j][0]
		}
		return sorted[i][1] < sorted[j][1]
	})
	var speech [][2]float64
	cursor := 0.0
	for _, s := range sorted {
		if s[0] > cursor {
			speech = append(speech, [2]float64{cursor, math.Min(s[0], duration)})
		}
		cursor = math.Max(cursor, s[1])
	}
	if cursor < duration {
		speech = append(speech, [2]float64{cursor, duration})
	}

	var merged [][2]float64
	for _, s := range speech {
		if s[1]-s[0] <= 0 {
			continue
		}
		if n := len(merged); n > 0 && s[0]-merged[n-1][1] <= mergeGap {
			merged[n-1][1] = s[1]
		} else {
			merged = append(merged, s)
		}
	}

	var padded [][2]float64
	for _, s := range merged {
		if s[1]-s[0] < minRaw {
			continue
		}
		start, end := math.Max(0, s[0]-pad), math.Min(duration, s[1]+pad)
		if n := len(padded); n > 0 && start-padded[n-1][1] <= mergeGap {
			padded[n-1][1] = end
		} else {
			padded = append(padded, [2]float64{start, end})
		}
	}

	var chunks [][2]float64
	for _, s := range padded {
		length := s[1] - s[0]
		if length <= maxChunk {
			chunks = append(chunks, s)
			continue
		}
		pieces := max(1, int(math.Ceil(length/maxChunk)))
		step := length / float64(pieces)
		for i := 0; i < pieces; i++ {
			chunks = append(chunks, [2]float64{s[0] + float64(float64(i)*step), s[0] + float64(float64(i+1)*step)})
		}
	}
	for i := range chunks {
		chunks[i] = [2]float64{pyRound(chunks[i][0], 3), pyRound(chunks[i][1], 3)}
	}
	return chunks
}

// mergeProbedChunks combines adjacent sentences that detected the same
// non-empty language back into baseline-style contextual chunks. When the
// entire recording has one language, it returns the exact baseline chunks of
// buildChunks so requests match manually pinning that language. Sentences with
// an empty language (probe failed or returned none) stay standalone for
// individual auto-detection.
func mergeProbedChunks(duration float64, baseSilences, sents [][2]float64, langs []string, limit float64) ([][2]float64, []string) {
	if len(sents) == 0 {
		return nil, nil
	}
	langs = resolveGroundedLanguages(sents, langs, omlxGroundedMin)
	only := langs[0]
	same := only != ""
	for _, l := range langs[1:] {
		if l != only {
			same = false
			break
		}
	}
	if same {
		if base := buildChunks(duration, baseSilences, vadPad, vadMergeGap, limit, vadMinSpeech); len(base) > 0 {
			outLangs := make([]string, len(base))
			for i := range outLangs {
				outLangs[i] = only
			}
			return base, outLangs
		}
	}

	var chunks [][2]float64
	var chunkLangs []string
	extraPad := vadPad - omlxAutoPad
	for i := 0; i < len(sents); {
		if langs[i] == "" {
			chunks = append(chunks, sents[i])
			chunkLangs = append(chunkLangs, "")
			i++
			continue
		}
		lang := langs[i]
		j := i + 1
		for j < len(sents) && langs[j] == lang {
			j++
		}
		lo, hi := sents[i][0], sents[j-1][1]
		if i == 0 {
			lo = math.Max(0, lo-extraPad)
		} else if gap := lo - sents[i-1][1]; gap > 0 {
			lo -= math.Min(extraPad, gap/2)
		}
		if j == len(sents) {
			hi = math.Min(duration, hi+extraPad)
		} else if gap := sents[j][0] - hi; gap > 0 {
			hi += math.Min(extraPad, gap/2)
		}
		var inner [][2]float64
		for _, s := range baseSilences {
			if s[0] > lo && s[1] < hi {
				inner = append(inner, [2]float64{s[0] - lo, s[1] - lo})
			}
		}
		sub := buildChunks(hi-lo, inner, vadPad, vadMergeGap, limit, 0)
		for _, c := range sub {
			chunks = append(chunks, [2]float64{pyRound(lo+c[0], 3), pyRound(lo+c[1], 3)})
			chunkLangs = append(chunkLangs, lang)
		}
		i = j
	}
	return chunks, chunkLangs
}

// resolveGroundedLanguages treats a detected language as grounded only if it
// appears on at least one sentence of minGrounded seconds or longer. When a
// recording has at least one grounded sentence, an ungrounded short sentence
// adopts the language of its nearest grounded neighbors if both sides agree;
// otherwise it falls back to "" (standalone auto-detect) instead of pinning a
// noisy short-clip guess. Recordings made entirely of short sentences are left
// unchanged.
func resolveGroundedLanguages(sents [][2]float64, langs []string, minGrounded float64) []string {
	grounded := map[string]bool{}
	for i, s := range sents {
		if langs[i] != "" && s[1]-s[0] >= minGrounded {
			grounded[langs[i]] = true
		}
	}
	out := append([]string(nil), langs...)
	if len(grounded) == 0 {
		return out
	}
	for i := range sents {
		if out[i] == "" || grounded[out[i]] {
			continue
		}
		var left, right string
		for j := i - 1; j >= 0; j-- {
			if langs[j] != "" && grounded[langs[j]] {
				left = langs[j]
				break
			}
		}
		for j := i + 1; j < len(sents); j++ {
			if langs[j] != "" && grounded[langs[j]] {
				right = langs[j]
				break
			}
		}
		if left != "" && left == right {
			out[i] = left
		} else {
			out[i] = ""
		}
	}
	return out
}

// cut is the PCM of a chunk, as the skill's WavCutter takes it: int(start·rate)
// frames in, int((end−start)·rate) of them, fewer at the end.
func (w *wavFile) cut(start, end float64) ([]byte, error) {
	from := max(0, int64(start*float64(w.rate)))
	n := max(0, int64((end-start)*float64(w.rate)))
	if from > w.frames {
		return nil, errors.New("position not in range")
	}
	n = min(n, w.frames-from)
	buf := make([]byte, 2*n)
	if got, err := w.f.ReadAt(buf, w.offset+2*from); err != nil && !(err == io.EOF && got == len(buf)) {
		return nil, err
	}
	return buf, nil
}

// wavBytes makes a chunk's WAV file, with head and tail seconds of silence
// around it.
func wavBytes(frames []byte, rate int, head, tail float64) []byte {
	h, t := 2*int(float64(rate)*head), 2*int(float64(rate)*tail)
	size := h + len(frames) + t
	out := make([]byte, 44+size)
	copy(out, "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+size))
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:], 1) // mono
	binary.LittleEndian.PutUint32(out[24:], uint32(rate))
	binary.LittleEndian.PutUint32(out[28:], uint32(2*rate))
	binary.LittleEndian.PutUint16(out[32:], 2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(size))
	copy(out[44+h:], frames)
	return out
}

// MARK: - Text

// sentenceEnds end a sentence; so does "." with spaces after it.
const sentenceEnds = "。！？!?；;"

// splitSentences splits as the skill's (?<=[。！？!?；;])|(?<=\.)\s+ does
// with Python's re.split, each piece trimmed, empty ones dropped.
func splitSentences(text string) []string {
	rs := []rune(text)
	var pieces []string
	keep := func(p []rune) {
		if s := pyTrim(string(p)); s != "" {
			pieces = append(pieces, s)
		}
	}
	last, from, advance := 0, 0, false
	for {
		start, end, ok := nextSentenceBreak(rs, from, advance)
		if !ok {
			break
		}
		keep(rs[last:start])
		// After an empty match the next must not be empty at the same place.
		advance = start == end
		last, from = end, end
	}
	keep(rs[last:])
	return pieces
}

func nextSentenceBreak(rs []rune, from int, advance bool) (start, end int, ok bool) {
	for p := max(from, 1); p <= len(rs); p++ {
		prev := rs[p-1]
		if strings.ContainsRune(sentenceEnds, prev) {
			if !(advance && p == from) {
				return p, p, true
			}
		} else if prev == '.' && p < len(rs) && isPySpace(rs[p]) {
			e := p
			for e < len(rs) && isPySpace(rs[e]) {
				e++
			}
			return p, e, true
		}
	}
	return 0, 0, false
}

// collapseRepetition collapses a sentence, or a run of two to four, said
// again and again: three times in a row, or twice for a sentence of fifteen
// characters or more. With three sentences or more the text is put back
// together from them.
func collapseRepetition(text string) string {
	if text == "" {
		return text
	}
	pieces := splitSentences(text)
	if len(pieces) < 3 {
		return text
	}
	var cleaned []string
	for i := 0; i < len(pieces); {
		matched := false
		for width := 1; width <= 4 && i+width <= len(pieces); width++ {
			block := pieces[i : i+width]
			repeats, cursor := 1, i+width
			for cursor+width <= len(pieces) && equalStrings(pieces[cursor:cursor+width], block) {
				repeats++
				cursor += width
			}
			threshold := 3
			if width == 1 && runeLen(block[0]) >= 15 {
				threshold = 2
			}
			if repeats >= threshold {
				cleaned = append(cleaned, block...)
				i, matched = cursor, true
				break
			}
		}
		if !matched {
			cleaned = append(cleaned, pieces[i])
			i++
		}
	}
	var b strings.Builder
	for _, p := range cleaned {
		if r, _ := utf8.DecodeLastRuneInString(b.String()); b.Len() > 0 && strings.ContainsRune(".!?;:", r) && isPyAlnum(firstRuneOf(p)) {
			b.WriteByte(' ')
		}
		b.WriteString(p)
	}
	if out := b.String(); pyTrim(out) != "" {
		return out
	}
	return text
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// collapseInlineLoops collapses a phrase looped within a sentence, such as
// 这，咱俩，咱俩，咱俩，…: the skill's
// (?P<unit>[^\s，,、。！？!?；;]{1,20}?)(?:[，,、]?(?P=unit)){7,}, replaced by
// its unit up to three times over.
func collapseInlineLoops(text string) string {
	for range 3 {
		updated := replaceInlineLoops(text)
		if updated == text {
			break
		}
		text = updated
	}
	return text
}

func replaceInlineLoops(text string) string {
	rs := []rune(text)
	var out []rune
	last := 0
	for i := 0; i < len(rs); {
		unit, end := inlineLoopAt(rs, i)
		if unit == 0 {
			i++
			continue
		}
		out = append(out, rs[last:i+unit]...)
		i, last = end, end
	}
	if last == 0 {
		return text
	}
	return string(append(out, rs[last:]...))
}

// inlineLoopAt matches the inline loop at i, as Python's re would: the
// shortest unit (1–20 characters) that follows itself seven or more times,
// each time maybe after a comma; it returns the unit's length and where the
// repeats end, or 0.
func inlineLoopAt(rs []rune, i int) (unit, end int) {
	for n := 1; n <= 20 && i+n <= len(rs); n++ {
		if c := rs[i+n-1]; isPySpace(c) || strings.ContainsRune("，,、。！？!?；;", c) {
			return 0, 0
		}
		pos, count := i+n, 0
		for {
			p := pos
			if p < len(rs) && strings.ContainsRune("，,、", rs[p]) {
				p++
			}
			if p+n > len(rs) || !equalRunes(rs[p:p+n], rs[i:i+n]) {
				break
			}
			pos, count = p+n, count+1
		}
		if count >= 7 {
			return n, pos
		}
	}
	return 0, 0
}

func equalRunes(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// cleanChunkText is the skill's cleanup of a chunk's text.
func cleanChunkText(raw string) string {
	return collapseInlineLoops(collapseRepetition(raw))
}

// isFiller tells a chunk that says nothing but 嗯、啊 and the like.
func isFiller(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("嗯啊哦呃唉诶额呀吧呢嘛哈噢喔、，。.?!？！…", r) && !isPySpace(r) { // i18n:off
			return false
		}
	}
	return true
}

// chunkSegments are the chunks' texts as timed sentences: each text cleaned
// (again, as the skill does), fillers dropped, the same sentence on both
// sides of a chunk boundary joined, in order of time.
func chunkSegments(chunks [][2]float64, answers []asrAnswer) []Segment {
	var out []Segment
	previousEstimated := false
	for i, c := range chunks {
		a := answers[i]
		timed := len(a.segments) > 0
		// Some engines wrap the entire response in one segment timed to
		// the uploaded file. It has no sentence boundaries for diarization.
		// Rounding to tenths can shorten the end by 50 ms. Allow one
		// additional millisecond for the chunk boundaries themselves.
		const endTolerance = 0.051
		if len(a.segments) == 1 && a.segments[0].Start <= 0.001 && a.segments[0].End >= c[1]-c[0]-endTolerance && len(splitSentences(a.text)) > 1 {
			timed = false
		}
		for _, part := range a.segments {
			if part.End <= 0 || part.Start >= c[1]-c[0] {
				timed = false
				break
			}
		}
		if timed {
			for _, part := range a.segments {
				part.Start = pyRound(max(c[0], c[0]+part.Start), 3)
				part.End = pyRound(min(c[1], c[0]+part.End), 3)
				out = append(out, part)
			}
			previousEstimated = false
			continue
		}
		cleaned := cleanChunkText(a.text)
		if cleaned == "" || runeLen(cleaned) <= 6 && isFiller(cleaned) {
			continue
		}
		for _, s := range sentenceSegments(cleaned, c[0], c[1]-c[0]) {
			if n := len(out); previousEstimated && n > 0 && out[n-1].Text == s.Text && s.Start-out[n-1].End < 1.0 {
				out[n-1].End = s.End
			} else {
				out = append(out, s)
			}
			previousEstimated = true
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// sentenceSegments times a chunk's sentences by their share of its
// characters, at least 0.4 s each.
func sentenceSegments(text string, offset, length float64) []Segment {
	pieces := splitSentences(text)
	if len(pieces) == 0 {
		if t := pyTrim(text); t != "" {
			return []Segment{{offset, offset + length, t}}
		}
		return nil
	}
	total := 0
	for _, p := range pieces {
		total += runeLen(p)
	}
	if total == 0 {
		total = 1
	}
	var segs []Segment
	cursor := offset
	for _, p := range pieces {
		span := math.Max(0.4, length*float64(runeLen(p))/float64(total))
		segs = append(segs, Segment{cursor, math.Min(offset+length, cursor+span), p})
		cursor += span
	}
	return segs
}

// MARK: - Files

// WriteTranscript writes a transcript into outDir as <stem>.txt, .srt, .md
// and .json, the skill's four files, the same to the byte.
func WriteTranscript(outDir, stem string, t Transcript) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	texts := make([]string, len(t.Segments))
	for i, s := range t.Segments {
		texts[i] = s.Text
	}
	full := pyTrim(strings.Join(texts, "\n"))
	txt := full
	if txt != "" {
		txt += "\n"
	}
	for _, f := range []struct{ ext, content string }{
		{".txt", txt}, {".srt", transcriptSRT(t)}, {".md", transcriptMarkdown(t)}, {".json", transcriptJSON(t, full)},
	} {
		if err := os.WriteFile(filepath.Join(outDir, stem+f.ext), []byte(f.content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func transcriptSRT(t Transcript) string {
	blocks := make([]string, len(t.Segments))
	for i, s := range t.Segments {
		blocks[i] = fmt.Sprintf("%d\n%s --> %s\n%s\n", i+1, srtTime(s.Start), srtTime(s.End), s.Text)
	}
	return strings.Join(blocks, "\n")
}

func transcriptMarkdown(t Transcript) string {
	lines := []string{
		"# Transcript: " + pyStem(filepath.Base(t.SourceFile)),
		"",
		"- source: `" + t.SourceFile + "`",
		"- engine: `" + t.Engine + "`",
		"- language: `" + cmp.Or(t.Language, "auto") + "`",
		"- duration: `" + asrClock(t.Duration) + "`",
		"",
		"## Transcript",
		"",
	}
	if len(t.Segments) == 0 {
		lines = append(lines, "（未检测到语音 / no speech detected）", "") // i18n:off
	}
	for _, s := range t.Segments {
		lines = append(lines, "**["+asrClock(s.Start)+"]** "+s.Text, "")
	}
	if len(t.Errors) > 0 {
		lines = append(lines, "## Errors", "")
		for _, e := range t.Errors {
			lines = append(lines, "- "+e)
		}
		lines = append(lines, "")
	}
	return strings.TrimRightFunc(strings.Join(lines, "\n"), isPySpace) + "\n"
}

// transcriptJSON is what Python's json.dumps(…, ensure_ascii=False, indent=2)
// writes for the skill's payload.
func transcriptJSON(t Transcript, full string) string {
	var b strings.Builder
	b.WriteString("{\n")
	b.WriteString(`  "source_file": ` + pyJSONString(t.SourceFile) + ",\n")
	b.WriteString(`  "engine": ` + pyJSONString(t.Engine) + ",\n")
	b.WriteString(`  "model": ` + pyJSONString(t.Model) + ",\n")
	b.WriteString(`  "language": ` + pyJSONString(cmp.Or(t.Language, "auto")) + ",\n")
	b.WriteString(`  "duration_sec": ` + pyFloat(pyRound(t.Duration, 3)) + ",\n")
	speech := pyFloat(pyRound(t.Speech, 3))
	if t.Chunks == 0 && t.Speech == 0 {
		speech = "0" // the sum of no chunks is Python's int 0
	}
	b.WriteString(`  "speech_sec": ` + speech + ",\n")
	b.WriteString(`  "chunk_count": ` + strconv.Itoa(t.Chunks) + ",\n")
	b.WriteString(`  "text": ` + pyJSONString(full) + ",\n")
	if len(t.Segments) == 0 {
		b.WriteString(`  "segments": [],` + "\n")
	} else {
		b.WriteString(`  "segments": [` + "\n")
		for i, s := range t.Segments {
			b.WriteString("    {\n")
			b.WriteString(`      "start": ` + pyFloat(pyRound(s.Start, 3)) + ",\n")
			b.WriteString(`      "end": ` + pyFloat(pyRound(s.End, 3)) + ",\n")
			b.WriteString(`      "text": ` + pyJSONString(s.Text) + "\n")
			b.WriteString("    }")
			if i < len(t.Segments)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString("  ],\n")
	}
	if len(t.Errors) == 0 {
		b.WriteString(`  "errors": []` + "\n")
	} else {
		b.WriteString(`  "errors": [` + "\n")
		for i, e := range t.Errors {
			b.WriteString("    " + pyJSONString(e))
			if i < len(t.Errors)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString("  ]\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// srtTime is 00:01:02,345, the milliseconds rounded half to even.
func srtTime(seconds float64) string {
	ms := max(0, int64(math.RoundToEven(seconds*1000)))
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, ms%1000)
}

// asrClock is the skill's 01:02, or 01:02:03 past the hour.
func asrClock(seconds float64) string {
	total := max(0, int(seconds))
	h, m, s := total/3600, total%3600/60, total%60
	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

// asrStem names a source's files as the skill does: its own stem next to
// it, elsewhere with anything but word characters, dots and dashes made _.
func asrStem(src, outDir string) string {
	stem := pyStem(filepath.Base(src))
	if resolvePath(outDir) == resolvePath(filepath.Dir(src)) {
		return stem
	}
	return safeStem(stem)
}

// safeStem is the skill's safe_stem: runs of anything but word characters,
// dots and dashes made _, dots and _ trimmed.
func safeStem(stem string) string {
	var b strings.Builder
	other := false
	for _, r := range stem {
		if r == '_' || r == '.' || r == '-' || isPyAlnum(r) {
			b.WriteRune(r)
			other = false
		} else if !other {
			b.WriteByte('_')
			other = true
		}
	}
	return cmp.Or(strings.Trim(b.String(), "._"), "transcript")
}

// pyStem is a file name without its extension, as Python's Path.stem.
func pyStem(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		return name[:i]
	}
	return name
}

// resolvePath is the absolute path with links resolved, as Path.resolve().
func resolvePath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	return abs
}

// MARK: - Python's ways with numbers and text

// pyRound is Python's round(x, n): x's exact value rounded half to even.
func pyRound(x float64, n int) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
	return r
}

// pySum is Python 3.12's sum() of floats, compensated (Neumaier).
func pySum(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	f, c := xs[0], 0.0
	for _, x := range xs[1:] {
		t := f + x
		if math.Abs(f) >= math.Abs(x) {
			c += (f - t) + x
		} else {
			c += (x - t) + f
		}
		f = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		f += c
	}
	return f
}

// pyFloat is Python's repr of a float, as json.dumps writes it.
func pyFloat(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	}
	e := strconv.FormatFloat(x, 'e', -1, 64)
	if exp, _ := strconv.Atoi(e[strings.IndexByte(e, 'e')+1:]); x != 0 && (exp < -4 || exp >= 16) {
		return e
	}
	f := strconv.FormatFloat(x, 'f', -1, 64)
	if !strings.ContainsAny(f, ".") {
		f += ".0"
	}
	return f
}

// pyJSONString is a string as json.dumps(…, ensure_ascii=False) writes it.
func pyJSONString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// isPySpace is Python's str.isspace for one character.
func isPySpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

// isPyAlnum is Python's str.isalnum for one character.
func isPyAlnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// pyTrim is Python's str.strip().
func pyTrim(s string) string { return strings.TrimFunc(s, isPySpace) }

// firstRunes is s cut to n characters.
func firstRunes(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

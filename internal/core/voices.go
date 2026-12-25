package core

// The voiceprint library (声纹库) is shared with the meeting-minutes
// pipeline. VoiceprintDir holds, for each voice id, its reference audio
// (<id>.wav, 16 kHz mono) and the audio's embedding in each engine's space
// (<id>.<engine>.npy), which identify_speakers.py matches voices against.
//
// ActaViva keeps the clips a voiceprint is made of (VoicesDir/<id>/<clip>.wav,
// one row each in voice_samples), so a voice can gain clips, lose them and
// take another's: its reference audio is the clips one after another, and its
// embeddings are worked out again from that. A voiceprint made elsewhere
// becomes one clip the first time ActaViva changes it.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var voiceEngines = []string{"coreml", "redimnet2", "camplusplus"}

const (
	minSampleSeconds = 20.0  // of clean speech, from a recording
	minFileSeconds   = 10.0  // from an audio file
	maxClipSeconds   = 120.0 // taken from an audio file
	maxVoiceSeconds  = 300.0 // of reference audio
	// SimilarAt is how close two voiceprints are when they may be one person:
	// different people's stay under 0.5, one person's across recordings ~0.7.
	SimilarAt = 0.6
)

// voiceMu keeps changes to the voiceprint library to one at a time.
var voiceMu sync.Mutex

var vidClean = regexp.MustCompile(`[^a-z0-9_]`)

// Sample is one clip of a voiceprint.
type Sample struct {
	ID    string `json:"id"`
	Voice string `json:"voice"`
	// Source: "recording", "file", or "legacy" for audio that was in the
	// library before ActaViva changed the voice.
	Source    string  `json:"source"`
	RecID     string  `json:"rec_id"`
	Speaker   int     `json:"speaker"`
	Label     string  `json:"label"`
	Seconds   float64 `json:"seconds"`
	CreatedAt string  `json:"created_at"`
}

// VoiceCheck is how well a voiceprint tells its person apart: its two halves
// against each other, and the most similar other voice.
type VoiceCheck struct {
	Self    float64 `json:"self"`
	Nearest string  `json:"nearest"`
	Score   float64 `json:"score"`
	At      string  `json:"at"`
}

// Similar is another voice and how close it is.
type Similar struct {
	Name  string  `json:"name"`
	Voice string  `json:"voice"`
	Score float64 `json:"score"`
}

// VoiceDetail is a voiceprint with its clips.
type VoiceDetail struct {
	ID      string      `json:"id"`
	Seconds float64     `json:"seconds"`
	Samples []Sample    `json:"samples"`
	Check   *VoiceCheck `json:"check"`
	Similar []Similar   `json:"similar"`
}

// VoiceResult is a voice remembered, or a clip added to one.
type VoiceResult struct {
	Voice   string  `json:"voice"`
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
	Total   float64 `json:"total"`
	Samples int     `json:"samples"`
	Created bool    `json:"created"`
}

// MARK: - Paths and names

func voiceWav(vid string) string { return filepath.Join(VoiceprintDir, vid+".wav") }
func voiceNpy(vid, engine string) string {
	return filepath.Join(VoiceprintDir, vid+"."+engine+".npy")
}
func clipPath(vid, sid string) string { return filepath.Join(VoicesDir(), vid, sid+".wav") }

// VoiceIDs are the library's voices, by their reference audio, which is
// what identify_speakers.py loads.
func VoiceIDs() []string {
	wavs, _ := filepath.Glob(filepath.Join(VoiceprintDir, "*.wav"))
	out := []string{}
	for _, w := range wavs {
		if id := strings.TrimSuffix(filepath.Base(w), ".wav"); id != "" && !strings.Contains(id, ".") {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// VoiceOf is the voice id of a person, "" when they have no voiceprint.
func VoiceOf(name string) string {
	if name == "" {
		return ""
	}
	for _, vid := range VoiceIDs() {
		if VoiceName(vid) == name {
			return vid
		}
	}
	return ""
}

// VoiceprintID is the id a new voice gets: its name in pinyin, made unique.
func VoiceprintID(display string) string {
	base := vidClean.ReplaceAllString(strings.ToLower(PinyinKey(display)), "")
	if base == "" {
		base = "voice"
	}
	if len(base) > 32 {
		base = base[:32]
	}
	taken := map[string]bool{}
	for _, id := range VoiceIDs() {
		taken[id] = true
	}
	rows, _ := DB.Q("SELECT DISTINCT voice FROM voice_samples")
	for _, r := range rows {
		taken[r.S("voice")] = true
	}
	for k, v := range LoadSettings().VoiceNames {
		if v != "" {
			taken[k] = true
		}
	}
	id := base
	for n := 2; taken[id]; n++ {
		id = base + strconv.Itoa(n)
	}
	return id
}

func setVoiceName(vid, name string) error {
	if _, err := UpdateSettings(func(s *Settings) { s.VoiceNames[vid] = name }); err != nil {
		return err
	}
	_, err := DB.X(`INSERT INTO people(name, voiceprint, created_at) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET voiceprint=excluded.voiceprint`, name, vid, NowISO())
	return err
}

// MARK: - Audio and embedding files

// wavSeconds is how long a PCM WAV file plays.
func wavSeconds(path string) float64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	head := make([]byte, 12)
	if _, err := io.ReadFull(f, head); err != nil || string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return 0
	}
	var byteRate uint32
	chunk := make([]byte, 8)
	for {
		if _, err := io.ReadFull(f, chunk); err != nil {
			return 0
		}
		id, size := string(chunk[:4]), binary.LittleEndian.Uint32(chunk[4:])
		switch id {
		case "fmt ":
			body := make([]byte, size)
			if _, err := io.ReadFull(f, body); err != nil || len(body) < 12 {
				return 0
			}
			byteRate = binary.LittleEndian.Uint32(body[8:12])
			if size%2 == 1 {
				_, _ = f.Seek(1, io.SeekCurrent)
			}
		case "data":
			if byteRate == 0 {
				return 0
			}
			return float64(size) / float64(byteRate)
		default:
			if _, err := f.Seek(int64(size+size%2), io.SeekCurrent); err != nil {
				return 0
			}
		}
	}
}

// writeNpy saves a vector as numpy does (np.save of a float64 array).
func writeNpy(path string, v []float64) error {
	header := fmt.Sprintf("{'descr': '<f8', 'fortran_order': False, 'shape': (%d,), }", len(v))
	pad := (64 - (10+len(header)+1)%64) % 64
	header += strings.Repeat(" ", pad) + "\n"
	var b bytes.Buffer
	b.WriteString("\x93NUMPY\x01\x00")
	_ = binary.Write(&b, binary.LittleEndian, uint16(len(header)))
	b.WriteString(header)
	_ = binary.Write(&b, binary.LittleEndian, v)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var npyShape = regexp.MustCompile(`'shape':\s*\((\d+),?\)`)

// readNpy reads a 1-D float64 or float32 numpy file.
func readNpy(path string) ([]float64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 10 || string(raw[:6]) != "\x93NUMPY" {
		return nil, errors.New("not a numpy file")
	}
	var hlen, start int
	if raw[6] == 1 {
		hlen, start = int(binary.LittleEndian.Uint16(raw[8:10])), 10
	} else {
		if len(raw) < 12 {
			return nil, errors.New("short numpy file")
		}
		hlen, start = int(binary.LittleEndian.Uint32(raw[8:12])), 12
	}
	if start+hlen > len(raw) {
		return nil, errors.New("short numpy file")
	}
	header := string(raw[start : start+hlen])
	m := npyShape.FindStringSubmatch(header)
	if m == nil {
		return nil, errors.New("not a vector")
	}
	n, _ := strconv.Atoi(m[1])
	data := raw[start+hlen:]
	out := make([]float64, n)
	switch {
	case strings.Contains(header, "'<f8'") && len(data) >= n*8:
		for i := range out {
			out[i] = math.Float64frombits(binary.LittleEndian.Uint64(data[i*8:]))
		}
	case strings.Contains(header, "'<f4'") && len(data) >= n*4:
		for i := range out {
			out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:])))
		}
	default:
		return nil, errors.New("unsupported numpy type")
	}
	return out, nil
}

func cosine(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

// EmbedSpeaker is the speaker embedding of an audio file in one engine's
// space, as the speech engine works it out. The app points it at its
// native module; until then it is the speech CLI.
var EmbedSpeaker = func(ctx context.Context, wav, engine string) ([]float64, error) {
	return embed(wav, engine)
}

// embed is the speaker embedding of an audio file in one engine's space.
func embed(wav, engine string) ([]float64, error) {
	out, err := exec.Command(SpeechBin, "embed-speaker", wav, "--engine", engine, "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("算声纹失败（%s）：%v", engine, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "{") {
			var r struct {
				Embedding []float64 `json:"embedding"`
			}
			if json.Unmarshal([]byte(line), &r) == nil && len(r.Embedding) > 0 {
				return r.Embedding, nil
			}
		}
	}
	return nil, fmt.Errorf("算声纹失败（%s）", engine)
}

func fileSignature(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
}

// moveFile renames, or copies and removes across volumes.
func moveFile(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	if err := copyFile(from, to); err != nil {
		return err
	}
	return os.Remove(from)
}

// MARK: - Clips

func sampleOf(r Row) Sample {
	return Sample{ID: r.S("id"), Voice: r.S("voice"), Source: r.S("source"), RecID: r.S("rec_id"), Speaker: int(r.I("speaker")),
		Label: sampleLabel(r.S("label")), Seconds: r.F("seconds"), CreatedAt: r.S("created_at")}
}

// Samples are a voiceprint's clips, the oldest first.
func Samples(vid string) []Sample {
	rows, _ := DB.Q("SELECT * FROM voice_samples WHERE voice=? ORDER BY created_at, id", vid)
	out := []Sample{}
	for _, r := range rows {
		out = append(out, sampleOf(r))
	}
	return out
}

// SamplePath is where a clip's audio is, "" for none.
func SamplePath(sid string) string {
	row, _ := DB.Q1("SELECT voice FROM voice_samples WHERE id=?", sid)
	if row == nil {
		return ""
	}
	return clipPath(row.S("voice"), sid)
}

func insertSample(s Sample) error {
	_, err := DB.X(`INSERT INTO voice_samples(id, voice, source, rec_id, speaker, label, seconds, created_at)
		VALUES(?,?,?,?,?,?,?,?)`, s.ID, s.Voice, s.Source, s.RecID, s.Speaker, s.Label, s.Seconds, s.CreatedAt)
	return err
}

// adoptVoice keeps a voiceprint's reference audio as a clip when ActaViva didn't
// make it: a voiceprint from elsewhere, or one changed elsewhere since.
func adoptVoice(vid string) error {
	wav := voiceWav(vid)
	if !isFile(wav) {
		return nil
	}
	sig := fileSignature(wav)
	row, _ := DB.Q1("SELECT built FROM voices WHERE id=?", vid)
	have := len(Samples(vid))
	if have > 0 && row != nil && row.S("built") == sig {
		return nil
	}
	label := "早先记下的"
	if have > 0 {
		label = "外部更新的"
	}
	st, _ := os.Stat(wav)
	at := NowISO()
	if st != nil {
		at = st.ModTime().Format("2006-01-02T15:04:05-07:00")
	}
	sid := NewID()
	if err := os.MkdirAll(filepath.Dir(clipPath(vid, sid)), 0o755); err != nil {
		return err
	}
	if err := copyFile(wav, clipPath(vid, sid)); err != nil {
		return err
	}
	if err := insertSample(Sample{ID: sid, Voice: vid, Source: "legacy", Speaker: -1, Label: label, Seconds: wavSeconds(wav), CreatedAt: at}); err != nil {
		return err
	}
	return markBuilt(vid)
}

func markBuilt(vid string) error {
	_, err := DB.X(`INSERT INTO voices(id, built, updated_at) VALUES(?,?,?)
		ON CONFLICT(id) DO UPDATE SET built=excluded.built, updated_at=excluded.updated_at`, vid, fileSignature(voiceWav(vid)), NowISO())
	return err
}

// rebuildVoice makes a voiceprint again from its clips: each clip up to an
// equal share of maxVoiceSeconds, one after another, then the embeddings.
func rebuildVoice(vid string) (float64, error) {
	clips := Samples(vid)
	if len(clips) == 0 {
		return 0, errors.New("这个声纹没有声音了")
	}
	tmp, err := os.MkdirTemp("", "actaviva-voice")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	share := math.Max(30, maxVoiceSeconds/float64(len(clips)))
	var list strings.Builder
	for _, c := range clips {
		p := clipPath(vid, c.ID)
		if !isFile(p) {
			continue
		}
		fmt.Fprintf(&list, "file '%s'\n", strings.ReplaceAll(p, "'", `'\''`))
		if c.Seconds > share {
			fmt.Fprintf(&list, "outpoint %.2f\n", share)
		}
	}
	listPath := filepath.Join(tmp, "list.txt")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o600); err != nil {
		return 0, err
	}
	wav := filepath.Join(tmp, vid+".wav")
	if out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-f", "concat", "-safe", "0", "-i", listPath,
		"-t", fmt.Sprintf("%.0f", maxVoiceSeconds), "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav).CombinedOutput(); err != nil {
		return 0, fmt.Errorf("拼接声音失败：%s", truncate(string(out), 200))
	}
	embs := map[string][]float64{}
	for _, e := range voiceEngines {
		v, err := embed(wav, e)
		if err != nil {
			if e == "coreml" {
				return 0, err
			}
			logf("voice %s: %v", vid, err)
			continue
		}
		embs[e] = v
	}
	if err := os.MkdirAll(VoiceprintDir, 0o755); err != nil {
		return 0, err
	}
	if err := moveFile(wav, voiceWav(vid)); err != nil {
		return 0, err
	}
	for _, e := range voiceEngines {
		if v, ok := embs[e]; ok {
			if err := writeNpy(voiceNpy(vid, e), v); err != nil {
				return 0, err
			}
		} else {
			// identify_speakers.py works one out from the audio when it's missing.
			_ = os.Remove(voiceNpy(vid, e))
		}
	}
	_, _ = DB.X("UPDATE voices SET checked='' WHERE id=?", vid)
	return wavSeconds(voiceWav(vid)), markBuilt(vid)
}

type turn struct{ a, b float64 }

// cleanTurns are a voice's longest clean stretches in a recording, up to
// 80 seconds: from the diarization when there is one, else from its lines.
func cleanTurns(id string, speaker int) []turn {
	turns := []turn{}
	if raw, err := os.ReadFile(filepath.Join(RecDir(id), "diarization.json")); err == nil {
		for _, s := range segmentsOf(raw) {
			if s.Speaker == speaker {
				turns = append(turns, turn{s.Start, s.End})
			}
		}
	}
	if len(turns) == 0 {
		for _, l := range GetLines(id) {
			// Imported transcripts say nothing of how sure their speakers are (0).
			if l.Speaker == speaker && (l.Conf >= 0.7 || l.Conf <= 0) {
				turns = append(turns, turn{l.Start, l.End})
			}
		}
	}
	clean := []turn{}
	for _, t := range turns {
		if t.b-t.a >= 3.5 {
			clean = append(clean, turn{t.a + 0.25, t.b - 0.25})
		}
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i].b-clean[i].a > clean[j].b-clean[j].a })
	picked, total := []turn{}, 0.0
	for _, t := range clean {
		if total >= 80 {
			break
		}
		picked = append(picked, t)
		total += t.b - t.a
	}
	sort.Slice(picked, func(i, j int) bool { return picked[i].a < picked[j].a })
	return picked
}

// recordingAudio is a recording's audio in the library, or its original.
func recordingAudio(rec *Recording) string {
	if p := filepath.Join(RecDir(rec.ID), "audio.m4a"); isFile(p) {
		return p
	}
	if isFile(rec.SourcePath) {
		return rec.SourcePath
	}
	return ""
}

// cutTurns writes a voice's stretches of audio into one 16 kHz mono clip.
func cutTurns(audio string, turns []turn, clip string) error {
	tmp, err := os.MkdirTemp("", "actaviva-clip")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	listing := []string{}
	for i, t := range turns {
		p := filepath.Join(tmp, fmt.Sprintf("p%d.wav", i))
		if out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-ss", fmt.Sprintf("%.2f", t.a), "-to", fmt.Sprintf("%.2f", t.b),
			"-i", audio, "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", p).CombinedOutput(); err != nil {
			return fmt.Errorf("切出声音失败：%s", truncate(string(out), 200))
		}
		listing = append(listing, "file '"+p+"'")
	}
	list := filepath.Join(tmp, "list.txt")
	if err := os.WriteFile(list, []byte(strings.Join(listing, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	if out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-f", "concat", "-safe", "0", "-i", list, "-c", "copy", clip).CombinedOutput(); err != nil {
		return fmt.Errorf("拼接声音失败：%s", truncate(string(out), 200))
	}
	return nil
}

// addClip adds a clip to the voice of name (a new voice when they have
// none) and makes the voiceprint again; on failure nothing changes.
func addClip(name string, fill func(clip string) (Sample, error)) (VoiceResult, error) {
	vid := VoiceOf(name)
	created := vid == ""
	if created {
		vid = VoiceprintID(name)
	} else if err := adoptVoice(vid); err != nil {
		return VoiceResult{}, err
	}
	sid := NewID()
	clip := clipPath(vid, sid)
	if err := os.MkdirAll(filepath.Dir(clip), 0o755); err != nil {
		return VoiceResult{}, err
	}
	s, err := fill(clip)
	if err != nil {
		_ = os.Remove(clip)
		return VoiceResult{}, err
	}
	s.ID, s.Voice, s.CreatedAt = sid, vid, NowISO()
	if err := insertSample(s); err != nil {
		_ = os.Remove(clip)
		return VoiceResult{}, err
	}
	total, err := rebuildVoice(vid)
	if err != nil {
		_, _ = DB.X("DELETE FROM voice_samples WHERE id=?", sid)
		_ = os.Remove(clip)
		if created {
			removeVoiceFiles(vid)
		}
		return VoiceResult{}, err
	}
	if err := setVoiceName(vid, name); err != nil {
		return VoiceResult{}, err
	}
	return VoiceResult{Voice: vid, Name: name, Seconds: s.Seconds, Total: total, Samples: len(Samples(vid)), Created: created}, nil
}

// AddVoiceFromSpeaker remembers a voice of a recording as name's: their
// clean speech there becomes a clip of their voiceprint. The voice takes the
// name in the recording too.
func AddVoiceFromSpeaker(name, recID string, speaker int) (VoiceResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return VoiceResult{}, errors.New("先给这个声音起个名字")
	}
	rec := GetRec(recID)
	if rec == nil {
		return VoiceResult{}, errors.New("没有这条录音")
	}
	audio := recordingAudio(rec)
	if audio == "" {
		return VoiceResult{}, errors.New("没有音频，取不了声纹")
	}
	turns := cleanTurns(recID, speaker)
	total := 0.0
	for _, t := range turns {
		total += t.b - t.a
	}
	if total < minSampleSeconds {
		return VoiceResult{}, fmt.Errorf("清楚的声音只有 %.0f 秒，要 %.0f 秒", total, minSampleSeconds)
	}
	voiceMu.Lock()
	res, err := addClip(name, func(clip string) (Sample, error) {
		if err := cutTurns(audio, turns, clip); err != nil {
			return Sample{}, err
		}
		return Sample{Source: "recording", RecID: recID, Speaker: speaker, Label: rec.Title, Seconds: math.Round(total*10) / 10}, nil
	})
	voiceMu.Unlock()
	if err != nil {
		return res, err
	}
	if SpeakerLabel(speaker, rec.Speakers, LoadSettings().OwnerName) != name {
		if _, err := RenameSpeaker(recID, speaker, name); err != nil {
			return res, err
		}
	}
	return res, nil
}

// AddVoiceFromFile remembers name's voice from an audio file of them alone,
// up to its first two minutes.
func AddVoiceFromFile(name, path string) (VoiceResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return VoiceResult{}, errors.New("先给这个声音起个名字")
	}
	if !isFile(path) {
		return VoiceResult{}, errors.New("找不到这个文件")
	}
	voiceMu.Lock()
	defer voiceMu.Unlock()
	return addClip(name, func(clip string) (Sample, error) {
		if out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-i", path, "-vn", "-ac", "1", "-ar", "16000",
			"-t", fmt.Sprintf("%.0f", maxClipSeconds), "-c:a", "pcm_s16le", clip).CombinedOutput(); err != nil {
			return Sample{}, fmt.Errorf("读不了这个文件：%s", truncate(string(out), 200))
		}
		secs := wavSeconds(clip)
		if secs < minFileSeconds {
			return Sample{}, fmt.Errorf("这段声音只有 %.0f 秒，至少要 %.0f 秒", secs, minFileSeconds)
		}
		return Sample{Source: "file", Speaker: -1, Label: filepath.Base(path), Seconds: math.Round(secs*10) / 10}, nil
	})
}

// RemoveSample takes a clip off its voiceprint.
func RemoveSample(sid string) (float64, error) {
	voiceMu.Lock()
	defer voiceMu.Unlock()
	row, _ := DB.Q1("SELECT voice FROM voice_samples WHERE id=?", sid)
	if row == nil {
		return 0, errors.New("没有这段声音")
	}
	vid := row.S("voice")
	if err := adoptVoice(vid); err != nil {
		return 0, err
	}
	if len(Samples(vid)) <= 1 {
		return 0, errors.New("这是最后一段，要删就删整个声纹")
	}
	old := clipPath(vid, sid)
	keep := filepath.Join(os.TempDir(), "actaviva-"+sid+".wav")
	_ = moveFile(old, keep)
	if _, err := DB.X("DELETE FROM voice_samples WHERE id=?", sid); err != nil {
		_ = moveFile(keep, old)
		return 0, err
	}
	total, err := rebuildVoice(vid)
	_ = os.Remove(keep)
	return total, err
}

// MARK: - Deleting and merging

func removeVoiceFiles(vid string) {
	files, _ := filepath.Glob(filepath.Join(VoiceprintDir, vid+".*"))
	for _, f := range files {
		_ = os.Remove(f)
	}
}

type voiceTrash struct {
	Voice   string   `json:"voice"`
	Name    string   `json:"name"`
	Files   []string `json:"files"`
	Samples []Sample `json:"samples"`
}

// DeleteVoice moves a voiceprint and its clips to the library's trash; the
// recordings keep their names. The token puts it back (RestoreVoice).
func DeleteVoice(vid string) (string, error) {
	voiceMu.Lock()
	defer voiceMu.Unlock()
	if !isFile(voiceWav(vid)) {
		return "", errors.New("声纹库里没有这个声音")
	}
	_ = adoptVoice(vid)
	token := time.Now().Format("20060102-150405") + "-" + vid
	dir := filepath.Join(TrashDir(), "voices", token)
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o755); err != nil {
		return "", err
	}
	t := voiceTrash{Voice: vid, Name: VoiceName(vid), Samples: Samples(vid)}
	files, _ := filepath.Glob(filepath.Join(VoiceprintDir, vid+".*"))
	for _, f := range files {
		if err := moveFile(f, filepath.Join(dir, "files", filepath.Base(f))); err != nil {
			return "", err
		}
		t.Files = append(t.Files, filepath.Base(f))
	}
	if isDir(filepath.Join(VoicesDir(), vid)) {
		if err := os.Rename(filepath.Join(VoicesDir(), vid), filepath.Join(dir, "clips")); err != nil {
			return "", err
		}
	}
	raw, _ := json.MarshalIndent(t, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "voice.json"), raw, 0o600); err != nil {
		return "", err
	}
	_, _ = DB.X("DELETE FROM voice_samples WHERE voice=?", vid)
	_, _ = DB.X("DELETE FROM voices WHERE id=?", vid)
	_, _ = DB.X("UPDATE people SET voiceprint='' WHERE voiceprint=?", vid)
	_, err := UpdateSettings(func(s *Settings) { delete(s.VoiceNames, vid) })
	return token, err
}

// RestoreVoice puts back a deleted voiceprint.
func RestoreVoice(token string) error {
	if strings.ContainsAny(token, `/\`) || strings.HasPrefix(token, ".") {
		return errors.New("找不到删掉的声纹")
	}
	voiceMu.Lock()
	defer voiceMu.Unlock()
	dir := filepath.Join(TrashDir(), "voices", token)
	raw, err := os.ReadFile(filepath.Join(dir, "voice.json"))
	if err != nil {
		return errors.New("找不到删掉的声纹")
	}
	var t voiceTrash
	if err := json.Unmarshal(raw, &t); err != nil {
		return err
	}
	if isFile(voiceWav(t.Voice)) {
		return fmt.Errorf("「%s」已经又有声纹了", cmp.Or(t.Name, VoiceName(t.Voice)))
	}
	for _, f := range t.Files {
		if err := moveFile(filepath.Join(dir, "files", f), filepath.Join(VoiceprintDir, f)); err != nil {
			return err
		}
	}
	if isDir(filepath.Join(dir, "clips")) {
		_ = os.MkdirAll(VoicesDir(), 0o755)
		if err := os.Rename(filepath.Join(dir, "clips"), filepath.Join(VoicesDir(), t.Voice)); err != nil {
			return err
		}
	}
	for _, s := range t.Samples {
		_ = insertSample(s)
	}
	_ = markBuilt(t.Voice)
	if err := setVoiceName(t.Voice, t.Name); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// MergeResult is one person merged into another.
type MergeResult struct {
	Into       string  `json:"into"`
	Recordings int     `json:"recordings"`
	Samples    int     `json:"samples"`
	Seconds    float64 `json:"seconds"`
}

// MergePeople makes from and into one person, called into: their clips make
// one voiceprint, and every recording, note and to-do says into.
func MergePeople(from, into string) (MergeResult, error) {
	from, into = strings.TrimSpace(from), strings.TrimSpace(into)
	if from == "" || into == "" || from == into {
		return MergeResult{}, errors.New("要选另一个人")
	}
	res := MergeResult{Into: into}
	voiceMu.Lock()
	fv, iv := VoiceOf(from), VoiceOf(into)
	switch {
	case fv != "" && iv != "":
		if err := adoptVoice(fv); err != nil {
			voiceMu.Unlock()
			return res, err
		}
		if err := adoptVoice(iv); err != nil {
			voiceMu.Unlock()
			return res, err
		}
		_ = os.MkdirAll(filepath.Join(VoicesDir(), iv), 0o755)
		for _, s := range Samples(fv) {
			if err := moveFile(clipPath(fv, s.ID), clipPath(iv, s.ID)); err != nil {
				voiceMu.Unlock()
				return res, err
			}
			label := s.Label
			if s.Source == "legacy" {
				// Two 早先记下的 would read the same; say whose it was.
				label = from + " · " + s.Label
			}
			_, _ = DB.X("UPDATE voice_samples SET voice=?, label=? WHERE id=?", iv, label, s.ID)
		}
		total, err := rebuildVoice(iv)
		if err != nil {
			voiceMu.Unlock()
			return res, err
		}
		res.Seconds = total
		removeVoiceFiles(fv)
		_ = os.RemoveAll(filepath.Join(VoicesDir(), fv))
		_, _ = DB.X("DELETE FROM voices WHERE id=?", fv)
		_, _ = UpdateSettings(func(s *Settings) { delete(s.VoiceNames, fv) })
		res.Samples = len(Samples(iv))
	case fv != "":
		// The voice goes with its person to the new name.
		if err := setVoiceName(fv, into); err != nil {
			voiceMu.Unlock()
			return res, err
		}
	}
	voiceMu.Unlock()
	n, err := RenamePerson(from, into)
	res.Recordings = n
	return res, err
}

// MARK: - How voices compare

func voiceEmbeddings() map[string][]float64 {
	out := map[string][]float64{}
	for _, vid := range VoiceIDs() {
		if v, err := readNpy(voiceNpy(vid, "coreml")); err == nil {
			out[vid] = v
		}
	}
	return out
}

// SimilarVoices are the other voices closest to vid, the closest first.
func SimilarVoices(vid string, embs map[string][]float64) []Similar {
	me, ok := embs[vid]
	out := []Similar{}
	if !ok {
		return out
	}
	for id, v := range embs {
		if id != vid {
			out = append(out, Similar{Name: VoiceName(id), Voice: id, Score: math.Round(cosine(me, v)*100) / 100})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// CheckVoice compares a voiceprint's two halves, and finds the most similar
// other voice: a voice tells its person apart when the first is high and the
// second low.
func CheckVoice(vid string) (VoiceCheck, error) {
	wav := voiceWav(vid)
	secs := wavSeconds(wav)
	if secs < 20 {
		return VoiceCheck{}, errors.New("声音太短，查不了")
	}
	tmp, err := os.MkdirTemp("", "actaviva-check")
	if err != nil {
		return VoiceCheck{}, err
	}
	defer os.RemoveAll(tmp)
	half := fmt.Sprintf("%.2f", secs/2)
	a, b := filepath.Join(tmp, "a.wav"), filepath.Join(tmp, "b.wav")
	if out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-i", wav, "-t", half, a).CombinedOutput(); err != nil {
		return VoiceCheck{}, fmt.Errorf("切分声音失败：%s", truncate(string(out), 200))
	}
	if out, err := exec.Command("ffmpeg", "-y", "-v", "error", "-ss", half, "-i", wav, b).CombinedOutput(); err != nil {
		return VoiceCheck{}, fmt.Errorf("切分声音失败：%s", truncate(string(out), 200))
	}
	ea, err := embed(a, "coreml")
	if err != nil {
		return VoiceCheck{}, err
	}
	eb, err := embed(b, "coreml")
	if err != nil {
		return VoiceCheck{}, err
	}
	c := VoiceCheck{Self: math.Round(cosine(ea, eb)*100) / 100, At: NowISO()}
	if near := SimilarVoices(vid, voiceEmbeddings()); len(near) > 0 {
		c.Nearest, c.Score = near[0].Name, near[0].Score
	}
	raw, _ := json.Marshal(c)
	_, _ = DB.X(`INSERT INTO voices(id, checked, updated_at) VALUES(?,?,?)
		ON CONFLICT(id) DO UPDATE SET checked=excluded.checked`, vid, string(raw), NowISO())
	return c, nil
}

func savedCheck(vid string) *VoiceCheck {
	row, _ := DB.Q1("SELECT checked FROM voices WHERE id=?", vid)
	if row == nil || row.S("checked") == "" {
		return nil
	}
	var c VoiceCheck
	if json.Unmarshal([]byte(row.S("checked")), &c) != nil {
		return nil
	}
	return &c
}

// Voice is a voiceprint with its clips; legacy audio shows as one clip
// even before ActaViva adopts it.
func Voice(vid string, embs map[string][]float64) *VoiceDetail {
	if !isFile(voiceWav(vid)) {
		return nil
	}
	d := &VoiceDetail{ID: vid, Seconds: wavSeconds(voiceWav(vid)), Samples: Samples(vid), Check: savedCheck(vid), Similar: SimilarVoices(vid, embs)}
	if len(d.Samples) == 0 {
		st, _ := os.Stat(voiceWav(vid))
		at := ""
		if st != nil {
			at = st.ModTime().Format("2006-01-02T15:04:05-07:00")
		}
		d.Samples = []Sample{{ID: "", Voice: vid, Source: "legacy", Speaker: -1, Label: "早先记下的", Seconds: d.Seconds, CreatedAt: at}}
	}
	return d
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// sampleLabel reads the names older libraries gave clips the way they're named now.
func sampleLabel(l string) string {
	return strings.NewReplacer("最初的声音", "早先记下的", "在别处更新的声音", "外部更新的").Replace(l)
}

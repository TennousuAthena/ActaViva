// Package core is ActaViva's library: storage, the processing queue, the notes
// engine, search and the AI features. It knows nothing about windows; the
// app in package main binds it to the page and the desktop.
package core

import (
	"actaviva/internal/i18n"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Paths of the library, its voiceprints, and the tools it runs.
var (
	Home          string
	VoiceprintDir string
	OMLXSettings  string
)

// MediaExts are the files the library takes in.
var MediaExts = map[string]bool{
	".m4a": true, ".mp3": true, ".wav": true, ".aac": true, ".flac": true, ".ogg": true, ".opus": true,
	".wma": true, ".amr": true, ".caf": true, ".aiff": true, ".aif": true,
	".mp4": true, ".mov": true, ".mkv": true, ".webm": true, ".avi": true, ".m4v": true, ".flv": true, ".ts": true,
}

func init() {
	home, _ := os.UserHomeDir()
	OMLXSettings = filepath.Join(home, ".omlx/settings.json")
	Home = os.Getenv("ACTAVIVA_HOME")
	if Home == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			dir = filepath.Join(home, "Library/Application Support")
		}
		Home = filepath.Join(dir, "ActaViva")
		defaultHome, oldHome = Home, filepath.Join(dir, "Jide")
	}
	// Voiceprints live in the library, unless this Mac keeps the meeting
	// minutes pipeline's shared folder: then both use that one. Tests point
	// ACTAVIVA_VOICEPRINTS at a copy.
	VoiceprintDir = filepath.Join(Home, "voiceprints")
	if shared := filepath.Join(home, ".agents/skills/mlx-audio-transcription/voiceprints"); isDir(shared) {
		VoiceprintDir = shared
	}
	if dir := os.Getenv("ACTAVIVA_VOICEPRINTS"); dir != "" {
		VoiceprintDir = dir
	}
}

func DBPath() string        { return filepath.Join(Home, "actaviva.db") }
func SettingsPath() string  { return filepath.Join(Home, "settings.json") }
func RecordingsDir() string { return filepath.Join(Home, "recordings") }
func InboxDir() string      { return filepath.Join(Home, "inbox") }

// VoicesDir keeps each voiceprint's clips, the voiceprint being their sum.
func VoicesDir() string  { return filepath.Join(Home, "voices") }
func AvatarsDir() string { return filepath.Join(Home, "avatars") }

// TrashDir keeps what was deleted, so it can be put back.
func TrashDir() string { return filepath.Join(Home, "trash") }
func RecDir(id string) string {
	return filepath.Join(RecordingsDir(), id)
}

// EnsureDirs creates the library's folders.
func EnsureDirs() error {
	moveOldLibrary()
	for _, d := range []string{Home, RecordingsDir(), InboxDir()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// oldHome is where the library was kept while the English name was Jide,
// defaultHome where it is kept now; both "" when ACTAVIVA_HOME says where
// the library is.
var (
	oldHome, defaultHome string
	moveOnce             sync.Once
)

// moveOldLibrary moves a library kept under the old name, once, before
// anything reads its settings or makes its folders. Only the library in its
// default place moves: never while tests run or point Home elsewhere, nor
// while `mygo generate` runs main for a build.
func moveOldLibrary() {
	if oldHome == "" || Home != defaultHome || testing.Testing() || os.Getenv("MYGO_GENERATE") != "" {
		return
	}
	moveOnce.Do(func() {
		if err := MoveLibrary(oldHome, Home); err != nil {
			log.Printf("library: moving %s to %s: %v", oldHome, Home, err)
		}
	})
}

// MoveLibrary moves the library folder from to to, unless to is already
// there, then renames its jide.db to actaviva.db: the -wal and -shm files
// first and the database last, so a move that stopped halfway is finished
// the next time.
func MoveLibrary(from, to string) error {
	if from != "" && isDir(from) {
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			if err := os.Rename(from, to); err != nil {
				return err
			}
			log.Printf("library: moved %s to %s", from, to)
		} else {
			log.Printf("library: both %s and %s are there; using %s", from, to, to)
		}
	}
	oldDB, newDB := filepath.Join(to, "jide.db"), filepath.Join(to, "actaviva.db")
	if _, err := os.Stat(oldDB); err != nil {
		return nil
	}
	if _, err := os.Stat(newDB); err == nil {
		return nil
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := os.Rename(oldDB+suffix, newDB+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// LLMSettings say how to ask an AI service: which one, and how requests are made.
type LLMSettings struct {
	// Provider is one of Providers(); "" for settings saved before there were any.
	Provider        string  `json:"provider,omitempty"`
	Backend         string  `json:"backend"`
	BaseURL         string  `json:"base_url"`
	APIKey          string  `json:"api_key"`
	UseOMLXKey      bool    `json:"use_omlx_key"`
	Model           string  `json:"model"`
	ReasoningEffort string  `json:"reasoning_effort"`
	NotesEffort     string  `json:"notes_effort,omitempty"`
	JSONMode        bool    `json:"json_mode"`
	DisableThinking bool    `json:"disable_thinking"`
	SplitMinutes    float64 `json:"split_minutes"`
	PartMinutes     float64 `json:"part_minutes"`
	ParallelParts   int     `json:"parallel_parts"`
	Timeout         float64 `json:"timeout"`
	ClaudeModel     string  `json:"claude_model"`
}

// ASRSettings describe the primary service and the optional offline fallback.
type ASRSettings struct {
	// A missing setting enables the local fallback on upgrades too. It never
	// authorizes another endpoint, a download or a permission prompt.
	DisableSystem bool   `json:"disable_system,omitempty"`
	Provider      string `json:"provider"`
	BaseURL       string `json:"base_url"`
	APIKey        string `json:"api_key,omitempty"`
	Model         string `json:"model,omitempty"`
	Consent       string `json:"consent,omitempty"`
}

// Settings are kept, with any key, in one 0600 JSON file of the library.
type Settings struct {
	OwnerName    string   `json:"owner_name"`
	OwnerAliases []string `json:"owner_aliases"`
	Language     string   `json:"language"`
	// LLM is how AI services are asked, with a copy of the first of LLMs,
	// the only one versions before 0.6 know.
	LLM LLMSettings `json:"llm"`
	// LLMs are the AI services set up, the default first; nil in settings
	// from before there could be several (llms.go).
	LLMs []LLMService `json:"llms"`
	// LLMUses are the services that uses other than the default have, by use.
	LLMUses map[string]string `json:"llm_uses,omitempty"`
	// LLMBackup asks the next of LLMs when one can't answer. Off unless the
	// user turns it on: it changes who gets the text.
	LLMBackup bool        `json:"llm_backup,omitempty"`
	ASR       ASRSettings `json:"asr"`
	// Keys are the API keys the user gave, by service, so switching back
	// and forth doesn't ask for them again.
	Keys       map[string]string `json:"keys,omitempty"`
	Export     ExportSettings    `json:"export"`
	Watch      WatchSettings     `json:"watch"`
	VoiceNames map[string]string `json:"voice_names"`
	Server     map[string]any    `json:"server,omitempty"`
	MediaToken string            `json:"media_token,omitempty"`
	// Kinds are the user's kinds of recording; nil means the built-in ones.
	Kinds []KindDef `json:"kinds,omitempty"`
	// DismissedMerges are suggested merges the user said no to ("a|b").
	DismissedMerges []string `json:"dismissed_merges,omitempty"`
	// VocabAutofix fixes the word list's misheard forms in new
	// transcripts; nil means on.
	VocabAutofix *bool `json:"vocab_autofix,omitempty"`
	// TagColors are the colors the user gave tags; the rest get one by name.
	TagColors map[string]string `json:"tag_colors,omitempty"`
	// Record is what recording from this Mac records, as last chosen.
	Record RecordSettings `json:"record"`
	// ModelHub is where the speech engine's models download from: ""
	// (Hugging Face, or the mirror when it can't be reached),
	// "huggingface" or "mirror".
	ModelHub string `json:"model_hub,omitempty"`
	// Guide is the first-run guide's state: "new" until it was seen or
	// skipped, then "done"; "" in a library from before it.
	Guide string `json:"guide,omitempty"`
	// Languages is set once the app has settled which language to show this
	// library in: one from before it had others stays in Chinese.
	Languages bool `json:"languages,omitempty"`
	// Appearance is the user's choice, never the current system color scheme.
	// An empty value or "system" follows the desktop.
	Appearance string `json:"appearance,omitempty"`
	// Agent is what agents may do through MCP: "" reads and manages, "read"
	// only reads, "off" neither.
	Agent string `json:"agent,omitempty"`
	// AgentNet is who reaches the MCP server over HTTP: "" programs of this
	// computer, "lan" other computers too, "off" nobody.
	AgentNet string `json:"agent_net,omitempty"`
	// AgentPort is its port; 0 is the constant AgentPort.
	AgentPort int `json:"agent_port,omitempty"`
	// AgentKey is what a request over HTTP has to give.
	AgentKey string `json:"agent_key,omitempty"`
}

// RecordSettings say what a recording from this Mac records.
type RecordSettings struct {
	// Sources is "both" (the default), "mic" or "system".
	Sources string `json:"sources,omitempty"`
	// Microphone is the UID of the microphone; "" follows the system's.
	Microphone string `json:"microphone,omitempty"`
	// DisablePreview leaves the local transcription model idle during recording.
	DisablePreview bool `json:"disable_preview,omitempty"`
}

// Wants says which sources the settings record.
func (r RecordSettings) Wants() (mic, system bool) {
	switch r.Sources {
	case "mic":
		return true, false
	case "system":
		return false, true
	}
	return true, true
}

// Autofix says whether new transcripts get the word list's fixes.
func (s Settings) Autofix() bool { return s.VocabAutofix == nil || *s.VocabAutofix }

type ExportSettings struct {
	Folder string `json:"folder"`
}

type WatchSettings struct {
	Folders  []string `json:"folders"`
	Interval int      `json:"interval"`
}

func defaults() Settings {
	language := "Chinese"
	if i18n.Lang() == i18n.En {
		language = "English"
	}
	return Settings{
		OwnerName:    tr("我"),
		OwnerAliases: []string{},
		Language:     language,
		LLM: LLMSettings{
			// No service until the user picks one.
			Backend:         "openai",
			ReasoningEffort: "low", JSONMode: true, SplitMinutes: 100, PartMinutes: 60, ParallelParts: 3,
			Timeout: 300, ClaudeModel: "sonnet",
		},
		ASR:        ASRSettings{},
		Watch:      WatchSettings{Folders: []string{}, Interval: 30},
		VoiceNames: map[string]string{"user": tr("我")},
	}
}

var settingsMu sync.Mutex

// LoadSettings reads the settings over the defaults.
func LoadSettings() Settings {
	moveOldLibrary()
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s := defaults()
	raw, err := os.ReadFile(SettingsPath())
	if err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	// A new library transcribes with the engine in the app; one from before
	// it, which said nothing, keeps oMLX.
	if s.ASR.Provider == "" && runtime.GOOS == "darwin" {
		if err != nil {
			s.ASR = ASRSettings{Provider: "builtin"}
		} else {
			s.ASR = ASRSettings{Provider: "omlx", BaseURL: defaultASRBase}
		}
	}
	if s.VoiceNames == nil {
		s.VoiceNames = map[string]string{}
	}
	if s.OwnerAliases == nil {
		s.OwnerAliases = []string{}
	}
	if s.Watch.Folders == nil {
		s.Watch.Folders = []string{}
	}
	if s.Keys == nil {
		s.Keys = map[string]string{}
	}
	if s.LLM.Provider == "" {
		s.LLM.Provider = LLMProvider(s.LLM)
	}
	if s.LLMUses == nil {
		s.LLMUses = map[string]string{}
	}
	s.gather()
	return s
}

// SaveSettings writes the settings atomically, readable only by this user.
func SaveSettings(s Settings) error {
	s.mirror()
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if err := EnsureDirs(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(SettingsPath()), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = restrictSettings(f.Name())
	if err == nil {
		_, err = f.Write(raw)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(f.Name(), SettingsPath()); err != nil {
		return err
	}
	return nil
}

// UpdateSettings applies fn to the settings and saves them.
func UpdateSettings(fn func(*Settings)) (Settings, error) {
	s := LoadSettings()
	fn(&s)
	return s, SaveSettings(s)
}

// MediaToken is the secret in the address of the loopback server that plays
// audio, so other programs on the Mac can't list or fetch recordings.
func MediaToken() string {
	s := LoadSettings()
	if s.MediaToken != "" {
		return s.MediaToken
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	tok := hex.EncodeToString(b)
	_, _ = UpdateSettings(func(s *Settings) { s.MediaToken = tok })
	return tok
}

// AgentPort is the port of the MCP server over HTTP until the user picks one.
const AgentPort = 17373

// AgentKey is the key agents give over HTTP, made the first time it's asked for.
func AgentKey() string {
	if k := LoadSettings().AgentKey; k != "" {
		return k
	}
	return NewAgentKey()
}

// NewAgentKey replaces the key: agents that have the old one are out.
func NewAgentKey() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	k := "av_" + hex.EncodeToString(b)
	if _, err := UpdateSettings(func(s *Settings) { s.AgentKey = k }); err != nil {
		return ""
	}
	return k
}

// OMLXKey is the key of the shared oMLX service.
func OMLXKey() string {
	if k := os.Getenv("OMLX_API_KEY"); k != "" {
		return k
	}
	raw, err := os.ReadFile(OMLXSettings)
	if err != nil {
		return ""
	}
	var v struct {
		Auth struct {
			APIKey string `json:"api_key"`
		} `json:"auth"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.Auth.APIKey
}

// MaskKey shows only the end of a key.
func MaskKey(k string) string {
	if k == "" {
		return ""
	}
	if len(k) <= 4 {
		return "••••••"
	}
	return "••••••" + k[len(k)-4:]
}

func trimAll(xs []string) []string {
	out := []string{}
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

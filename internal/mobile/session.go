//go:build harmony || mobile

package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// Kind says what a message to the app is.
type Kind int32

const (
	// Reply answers a call: {"data": …} or {"error": "…"}.
	Reply Kind = iota + 1
	// Progress of a call, 0 to 1.
	Progress
	// Changed is something the app shows that changed: {"name", "id"}.
	Changed
	// Ask wants something only the system can do: {"name", "args"}. The app
	// answers with Session.Answer.
	Ask
	// Drop says an Ask is no longer wanted. The app stops and still answers.
	Drop
)

// Options open a library.
type Options struct {
	// Home is the library's folder, Temp one for files that may go.
	Home, Temp string
	Locale     string
	// Zone is the time zone's name; UTCOffset, in minutes, stands in for one
	// the system doesn't know.
	Zone      string
	UTCOffset int
	// Offers lists what the app can do for the library: "media", "speech",
	// "system" (installed OS recognition), "offline" (OS recognition plus
	// downloadable models for automatic language detection), "waveQueue"
	// (a host with canonical WAV playback and a network monitor), and "secrets".
	Offers []string
	// Secrets are the keys the app kept, as it was last asked to save them.
	Secrets map[string]string
}

// Session is the open library in an app's process. The library's state is
// global, so there is one at a time.
type Session struct {
	ctx    context.Context
	cancel context.CancelFunc
	sink   func(Kind, int64, []byte)
	out    sync.Mutex

	mu           sync.Mutex
	closed       bool
	calls        map[int64]context.CancelFunc
	jobs         map[string]*job
	asked        map[int64]*question
	order        []func()
	next         chan struct{}
	work         sync.WaitGroup
	lastID       atomic.Int64
	paste        *core.PasteUndo
	pasteID      int64
	removedVoice *core.LiveVoice
	captions     captions
	imports      sync.Mutex
}

// job is a long call about one recording.
type job struct {
	cancel context.CancelFunc
	done   chan struct{}
}

var current atomic.Pointer[Session]

// Current also receives answers while Open starts the queue and Close drains it.
func Current() *Session { return current.Load() }

// Open opens the library and starts its queue where the app reads and writes
// sound files. sink gets one message at a time, from any thread, and must not
// keep the bytes after it returns.
func Open(o Options, sink func(Kind, int64, []byte)) (*Session, error) {
	s := &Session{sink: sink, calls: map[int64]context.CancelFunc{}, jobs: map[string]*job{}, asked: map[int64]*question{}, next: make(chan struct{}, 1)}
	if !current.CompareAndSwap(nil, s) {
		return nil, errors.New("The library is already open")
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	if o.Temp == "" {
		o.Temp = filepath.Join(o.Home, "tmp")
	}
	if err := s.open(o); err != nil {
		s.cancel()
		s.unhook()
		core.Close()
		current.Store(nil)
		return nil, err
	}
	s.work.Go(s.inOrder)
	return s, nil
}

func (s *Session) open(o Options) error {
	if err := settle(o.Home, o.Temp, o.Locale, o.Zone, o.UTCOffset); err != nil {
		return err
	}
	core.Programs = false
	s.hook(o)
	core.WaveQueue = slices.Contains(o.Offers, "waveQueue")
	core.WaveLoopbackOnly = slices.Contains(o.Offers, "loopbackOnly")
	if core.WaveQueue {
		core.ManageWaveJobs(slices.Contains(o.Offers, "jobs"))
		core.WaveNetwork(false)
	}
	if err := noteMove(); err != nil {
		return err
	}
	if err := core.Open(); err != nil {
		return err
	}
	if err := os.WriteFile(homeNote(), []byte(core.Home), 0600); err != nil {
		return err
	}
	if slices.Contains(o.Offers, "progress") {
		core.OnProgress = func(id, stage string, value float64) {
			s.send(Changed, 0, core.F{"name": "progress", "id": id, "stage": stage, "value": value})
		}
	}
	core.OnChange = func(id string) { s.changed("recording", id) }
	core.OnLibraryChange = func() { s.changed("library", "") }
	core.OnReady = func(rec *core.Recording) {
		if rec != nil {
			core.DropMix(rec.ID)
			s.changed("ready", rec.ID)
		}
	}
	if core.Media != nil || core.WaveQueue {
		return core.Queue.Start()
	}
	return nil
}

func (s *Session) unhook() {
	core.OnChange, core.OnLibraryChange, core.OnReady, core.OnProgress = nil, nil, nil, nil
	core.Media, core.Speech, core.SystemASR, core.Secrets = nil, nil, nil, nil
	core.WaveCodec = nil
	core.ManageWaveJobs(false)
	core.WaveQueue, core.WaveLoopbackOnly = false, false
	core.Programs = true
}

// iOS may move an app's folder when it updates or restores the app. Leave the
// marker core.Open rebases the library's own files by.
func homeNote() string { return filepath.Join(core.Home, ".home") }
func noteMove() error {
	was, err := os.ReadFile(homeNote())
	if err != nil || string(was) == core.Home || !filepath.IsAbs(string(was)) {
		return nil
	}
	marker := filepath.Join(core.Home, ".moved-from")
	if _, err := os.Stat(marker); err == nil {
		return nil // an earlier move is still to finish
	}
	return os.WriteFile(marker, was, 0600)
}

// Configure follows a change of language or time zone while the app runs.
func (s *Session) configure(r Request) {
	if r.Locale != "" {
		i18n.Set(r.Locale)
	}
	if r.Zone != "" || r.UTCOffset != 0 {
		setZone(r.Zone, r.UTCOffset)
	}
}

func (s *Session) send(kind Kind, id int64, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		data, _ = json.Marshal(map[string]string{"error": err.Error()})
	}
	s.out.Lock()
	defer s.out.Unlock()
	s.sink(kind, id, data)
}

func (s *Session) changed(name, id string) {
	if s.ctx.Err() == nil {
		s.send(Changed, 0, map[string]string{"name": name, "id": id})
	}
}

// Changes run one after another, in the order they were asked for. What only
// reads runs at once. What takes long runs beside both, once a recording.
var ordered = []string{
	"grantWork", "modelHub", "tinySelect",
	"undoPaste", "guide", "addSample", "endGuide", "forgetHeard", "correctLibrary", "correctSelected", "renameSpeaker",
	"configure", "setUpdateChecks", "settings", "owner", "autofix", "words",
	"newFolder", "renameFolder", "deleteFolder", "addWord", "updateWord", "applyWord", "dropWord", "restoreWord", "undoWords", "addTag", "tagColor", "moveKind", "kindLook",
	"addKind", "updateKind", "dropKind", "renameTag", "dropTag",
	"restoreLibrary", "nameLive", "moveFolder", "restoreFolder", "addRecords", "pasteWords", "correct", "importPicked", "mergePerson",
	"start", "finish", "import", "lines", "requeue", "processAudio", "importWords",
	"classify", "move", "rename", "delete", "edit", "editNote", "undo", "todo", "dropInsight",
	"recordingLanguage", "llmMove", "llmSave", "llmDrop", "llmDefault", "llmUse", "llmBackup", "asrSave",
	"voiceAdd", "voiceDelete", "undoVoiceDelete", "speaker", "enroll", "forgetVoice", "restoreVoice", "mergePeople", "ignorePair",
}
var long = []string{"transcribe", "notes", "insight", "addMedia"}

// Call answers through the sink, with the same id. It never blocks.
func (s *Session) Call(id int64, method string, args []byte) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.calls[id] != nil {
		cancel()
		go s.reply(id, nil, errors.New("Operation cancelled"))
		return
	}
	s.calls[id] = cancel
	do := func() {
		data, err := s.answer(ctx, id, method, args)
		cancel()
		s.mu.Lock()
		delete(s.calls, id)
		s.mu.Unlock()
		s.reply(id, data, err)
	}
	if slices.Contains(ordered, method) {
		s.order = append(s.order, do)
		select {
		case s.next <- struct{}{}:
		default:
		}
		return
	}
	s.work.Go(do)
}

func (s *Session) inOrder() {
	for {
		s.mu.Lock()
		var do func()
		if len(s.order) > 0 {
			do, s.order = s.order[0], s.order[1:]
		}
		closed := s.closed
		s.mu.Unlock()
		if do != nil {
			do()
			continue
		}
		if closed {
			return
		}
		<-s.next
	}
}

func (s *Session) reply(id int64, data any, err error) {
	if err != nil {
		s.send(Reply, id, map[string]string{"error": err.Error()})
		return
	}
	s.send(Reply, id, map[string]any{"data": data})
}

func (s *Session) answer(ctx context.Context, id int64, method string, args []byte) (data any, err error) {
	// One bad request must not take the app and a running recording with it.
	defer func() {
		if p := recover(); p != nil {
			log.Printf("%s: %v\n%s", method, p, debug.Stack())
			data, err = nil, errors.New("Internal error")
		}
	}()
	var r Request
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &r); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if method == "configure" {
		s.configure(r)
		return true, nil
	}
	last := -1.0
	r.progress = func(done float64) {
		if done = min(1, max(0, done)); done-last >= .01 || done == 1 && last != 1 {
			last = done
			s.send(Progress, id, done)
		}
	}
	switch {
	case method == "tinyCaption":
		return s.captions.read(ctx, r.Value, r.Enabled)
	case method == "tinyPreview":
		return s.captions.readTurns(ctx, r.Value, r.Was, r.Index, r.Mic, r.System, r.Enabled, r.Model == "flush")
	case method == "memoryWarning":
		s.captions.stopAll()
		core.TinyMemoryWarning()
		return true, nil
	case method == "kickQueue":
		core.Queue.Kick()
		return true, nil
	case method == "importWords" && r.Enabled:
		result, undo, err := core.PasteWords(r.Value)
		if err != nil {
			return nil, err
		}
		s.paste = undo
		s.pasteID++
		return struct {
			core.VocabImport
			Undo int64 `json:"undo"`
		}{result, s.pasteID}, nil
	case method == "undoPaste":
		if int64(r.Index) != s.pasteID {
			return nil, i18n.Error("词表已变化，无法撤销")
		}
		if err := s.paste.Restore(); err != nil {
			return nil, err
		}
		s.paste = nil
		return preferences("words", r)
	case method == "voiceDelete" || method == "undoVoiceDelete" || method == "voiceAdd":
		return s.liveVoice(method, r)
	case method == "pickMedia":
		// Serialize the duplicate check and commit without delaying live controls.
		s.imports.Lock()
		defer s.imports.Unlock()
		if !filepath.IsAbs(r.Value) {
			return nil, os.ErrInvalid
		}
		info, err := os.Lstat(r.Value)
		if err != nil || !info.Mode().IsRegular() {
			return nil, os.ErrInvalid
		}
		id, err := core.ExistingMedia(r.Value)
		known := id != ""
		if !known && err == nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			settings := config()
			llm := settings["llm"].(service)
			if r.ASR.Consent != settings["asr"].(service).Consent || r.LLM.Consent != llm.Consent || r.LLM.Destinations != llm.Destinations {
				return nil, i18n.Error("设置已变化，请重试")
			}
			// Native pickers decode the authorized document into the private
			// inbox. Only a WaveQueue host schedules work after this import.
			if core.Media == nil && r.Value == filepath.Join(core.Home, "incoming.media") && strings.TrimSpace(r.Was) != "" {
				id, err = core.ImportPickedWave(filepath.Join(core.Home, "incoming.wav"), r.Value, r.Was, r.Folder)
			} else {
				id, err = addMedia(ctx, r)
			}
		}
		return core.F{"id": id, "known": known}, err
	case slices.Contains(long, method):
		stop, err := s.begin(ctx, method+"\x00"+r.ID+"\x00"+r.Value, r.ID, &ctx)
		if err != nil {
			return nil, err
		}
		defer stop()
	case method == "delete":
		s.stopJobs(r.ID)
	}
	return Run(ctx, method, r)
}

// begin claims a recording for a long call. The same one twice would do the
// work, and pay for it, twice.
func (s *Session) begin(ctx context.Context, key, rec string, inner *context.Context) (func(), error) {
	c, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	key = rec + "\x00" + key
	if s.jobs[key] != nil {
		cancel()
		return nil, i18n.Error("此录音正在处理。")
	}
	j := &job{cancel: cancel, done: make(chan struct{})}
	s.jobs[key] = j
	*inner = c
	return func() {
		cancel()
		s.mu.Lock()
		delete(s.jobs, key)
		s.mu.Unlock()
		close(j.done)
	}, nil
}

func (s *Session) stopJobs(rec string) {
	if rec == "" {
		return
	}
	s.mu.Lock()
	var stopping []*job
	for key, j := range s.jobs {
		if strings.HasPrefix(key, rec+"\x00") {
			j.cancel()
			stopping = append(stopping, j)
		}
	}
	s.mu.Unlock()
	for _, j := range stopping {
		<-j.done
	}
}

// Cancel stops a call, which then answers with an error.
func (s *Session) Cancel(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cancel := s.calls[id]; cancel != nil {
		cancel()
	}
}

// Close stops everything and closes the library. What the queue was doing
// goes on the next time it opens.
func (s *Session) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	select {
	case s.next <- struct{}{}:
	default:
	}
	core.Queue.Stop()
	s.work.Wait()
	s.captions.close()
	s.unhook()
	core.Close()
	current.Store(nil)
}

// addMedia takes in a file the user opened, picked or shared to the app. The
// client copies it into the sandbox first; the library then moves it.
func addMedia(ctx context.Context, r Request) (string, error) {
	if core.Media == nil {
		return "", i18n.Error("无法读取此文件")
	}
	if !filepath.IsAbs(r.Value) {
		return "", os.ErrInvalid
	}
	id, err := core.AddMedia(r.Value, "auto", r.Was, true, 0)
	if err != nil {
		return "", err
	}
	if r.Folder != "" {
		core.FileNew([]string{id}, r.Folder)
	}
	core.Queue.Kick()
	return id, ctx.Err()
}

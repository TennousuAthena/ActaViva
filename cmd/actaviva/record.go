package main

// Recording from this Mac: a microphone and what the Mac plays, through
// modules/recorder. Here are the state the page shows, the menu bar item
// while it records, the end of a meeting noticed as Cicada notices it (its
// MeetingEndWatch: the meeting app stops using the microphone, or nobody
// speaks for a long while), and the recording handed to the library once it
// stops (core.FinishLive).

import (
	"actaviva/internal/i18n"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
	"actaviva/modules/recorder"
)

//go:embed assets/tray-recording.png
var trayRecording []byte

//go:embed assets/tray-paused.png
var trayPaused []byte

// LiveChanged is sent as a recording from this Mac goes: ten times a second
// while it records, and when it starts, stops and is saved.
var LiveChanged = mygo.NewEvent[LiveState]("live:changed")

// LiveSource is one of a recording's two sources.
type LiveSource struct {
	// On is a source asked for.
	On bool `json:"on"`
	// Running is a source that delivers sound now.
	Running bool `json:"running"`
	// Level is how loud it was in the last tenth of a second, 0 to 1 (RMS).
	Level float64 `json:"level"`
	Heard bool    `json:"heard"`
	// Device is the microphone's name.
	Device     string `json:"device"`
	EchoCancel bool   `json:"echo_cancel"`
	// Problem is "", "denied" (not allowed), "silent" (only silence, as a
	// muted microphone), "quiet" (system audio capturing with no sound right
	// now) or "failed".
	Problem string `json:"problem"`
}

// LiveEnding is the end of a recording on its way: it stops by itself
// unless the user keeps it going.
type LiveEnding struct {
	// Reason is "app" (the meeting app hung up) or "silence".
	Reason string `json:"reason"`
	App    string `json:"app,omitempty"`
	// Seconds left before it stops.
	Seconds int `json:"seconds"`
}

// LiveState is how recording from this Mac goes.
type LiveState struct {
	Preview    *LivePreview `json:"preview,omitempty"`
	Recording  bool         `json:"recording"`
	Paused     bool         `json:"paused"`
	Saving     bool         `json:"saving"`
	Seconds    float64      `json:"seconds"`
	Microphone LiveSource   `json:"microphone"`
	System     LiveSource   `json:"system"`
	Ending     *LiveEnding  `json:"ending"`
	// Meeting is the meeting app using a microphone now, if any.
	Meeting string `json:"meeting,omitempty"`
	// Saved is the recording made from the last one, once it is in the library.
	Saved string `json:"saved,omitempty"`
	// Error says why the last one wasn't saved.
	Error string `json:"error,omitempty"`
}

// RecordOptions say what to record.
type RecordOptions struct {
	// Sources is "both", "mic" or "system".
	Sources string `json:"sources"`
	// Microphone is a microphone's UID; "" follows the system's.
	Microphone string `json:"microphone"`
	// Folder is the library's folder the recording goes into, "" for none.
	Folder string `json:"folder"`
	// DisablePreview turns off live text without changing the saved transcript.
	DisablePreview bool `json:"disable_preview"`
}

// RecordAccess says what the app may record: "granted", "denied" or
// "unknown" (not asked yet).
type RecordAccess struct {
	Supported bool `json:"supported"`
	// Preview can use local oMLX, the built-in model or offline system speech.
	Preview    bool   `json:"preview"`
	Microphone string `json:"microphone"`
	System     string `json:"system"`
}

// MicInfo is a microphone.
type MicInfo struct {
	UID     string `json:"uid"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

var (
	errNoRecorder = i18n.Error("此设备不支持录音")
	errMicDenied  = i18n.Error("未获得麦克风权限")
)

// Auto-stopping, after Cicada's MeetingEndWatch.
const (
	appGrace         = 30 * time.Second // after the meeting app lets the microphone go
	silenceAfter     = core.SilenceAfter
	silenceCountdown = core.SilenceCountdown
	speechLevel      = core.SpeechLevel
)

var live = struct {
	sync.Mutex
	preview *previewSession
	rec     recorder.Recorder
	recErr  error
	made    bool
	dir     string
	opts    RecordOptions
	micOff  bool // asked for, but not allowed
	paused  bool
	saving  bool
	saved   string
	err     string
	watch   *endWatch
	stop    chan struct{}
	done    chan struct{} // closed once the last recording is saved
	tray    *mygo.Tray
	menu    *mygo.Menu
	last    LiveState
	meeting string
}{}

// recorderOf makes the recorder once; it logs into the app's log.
func recorderOf() (recorder.Recorder, error) {
	live.Lock()
	defer live.Unlock()
	if !live.made {
		live.made = true
		live.rec, live.recErr = recorder.NewRecorder()
		if live.recErr == nil {
			live.rec.OnLog(func(line string) { log.Print(line) })
		} else {
			log.Printf("recorder: %v", live.recErr)
		}
	}
	return live.rec, live.recErr
}

func (o RecordOptions) wants() (mic, system bool) {
	return core.RecordSettings{Sources: o.Sources}.Wants()
}

// RecordAccess says whether the app may record a microphone and the sound
// of other apps.
func (Library) RecordAccess() RecordAccess {
	r, err := recorderOf()
	if err != nil {
		return RecordAccess{Microphone: "denied", System: "denied"}
	}
	a := r.Access()
	return RecordAccess{Supported: true, Preview: canPreview(core.LoadSettings().ASR), Microphone: string(a.Microphone), System: string(a.System)}
}

// AskMicrophone asks for the microphone with the system's dialog, the
// first time, and says whether it may be used.
func (Library) AskMicrophone(ctx context.Context) (bool, error) {
	r, err := recorderOf()
	if err != nil {
		return false, errNoRecorder
	}
	return r.AskMicrophone(ctx)
}

// Microphones lists the microphones, the system's default first.
func (Library) Microphones() []MicInfo {
	out := []MicInfo{}
	if r, err := recorderOf(); err == nil {
		for _, m := range r.Microphones() {
			out = append(out, MicInfo{UID: m.UID, Name: m.Name, Default: m.Default})
		}
	}
	return out
}

// RecordChoice is what recording records, as last chosen.
func (Library) RecordChoice() RecordOptions {
	s := core.LoadSettings().Record
	if s.Sources == "" {
		s.Sources = "both"
	}
	return RecordOptions{Sources: s.Sources, Microphone: s.Microphone, DisablePreview: s.DisablePreview}
}

// SaveRecordChoice keeps what recording records, for the next time.
func (Library) SaveRecordChoice(opts RecordOptions) RecordOptions {
	if opts.Sources == "" {
		opts.Sources = "both"
	}
	_, _ = core.UpdateSettings(func(s *core.Settings) {
		s.Record = core.RecordSettings{Sources: opts.Sources, Microphone: opts.Microphone, DisablePreview: opts.DisablePreview}
	})
	return opts
}

// StartRecording records from this Mac: a microphone, the sound of other
// apps, or both. The microphone is asked for first, the first time.
func (Library) StartRecording(ctx context.Context, opts RecordOptions) (LiveState, error) {
	return startRecording(ctx, opts)
}

// PauseRecording pauses or resumes recording.
func (Library) PauseRecording(paused bool) LiveState {
	if r, err := recorderOf(); err == nil {
		live.Lock()
		if live.dir != "" && live.paused != paused {
			r.SetPaused(paused)
			live.paused = paused
			if paused && live.preview.active() {
				// Finish the current utterance with silence, never paused audio.
				pcm := r.ReadPreview()
				live.preview.book.audio(pcm)
				live.preview.offer(pcm)
				if m := live.preview.book; m != nil {
					m.commit(m.pending)
				}
				live.preview.flushPause()
			}
		}
		live.Unlock()
	}
	updateTray()
	return broadcastLive()
}

// StopRecording stops recording and saves it into the library, where it is
// then transcribed: LiveChanged says when it's in.
func (Library) StopRecording() (LiveState, error) { return stopRecording("") }

// KeepRecording goes on recording when it was about to stop by itself.
func (Library) KeepRecording() LiveState {
	live.Lock()
	if live.watch != nil {
		live.watch.keepGoing(time.Now())
	}
	live.Unlock()
	return broadcastLive()
}

// LiveState says how recording goes.
func (Library) LiveState() LiveState {
	live.Lock()
	defer live.Unlock()
	if live.dir == "" {
		return idleLocked()
	}
	return currentLiveLocked()
}

func currentLiveLocked() LiveState {
	s := live.last
	s.Recording = true
	s.Paused = live.paused
	s.Preview = live.preview.snapshot()
	return s
}

// OpenPrivacy opens System Settings where the app is allowed the microphone
// ("microphone") or the sound of other apps ("system").
func (Library) OpenPrivacy(what string) error {
	pane := "Privacy_Microphone"
	if what == "system" {
		pane = "Privacy_AudioCapture"
	}
	return mygo.Shell.OpenExternal("x-apple.systempreferences:com.apple.preference.security?" + pane)
}

func startRecording(ctx context.Context, opts RecordOptions) (LiveState, error) {
	r, err := recorderOf()
	if err != nil {
		return idleState(), errNoRecorder
	}
	live.Lock()
	busy := live.dir != "" || live.saving
	live.Unlock()
	if busy {
		return broadcastLive(), i18n.Error("已在录音")
	}
	if opts.Sources == "" {
		opts.Sources = "both"
	}
	wantMic, wantSystem := opts.wants()
	mic := wantMic
	if wantMic {
		switch r.Access().Microphone {
		case recorder.Unknown:
			ok, err := r.AskMicrophone(ctx)
			mic = err == nil && ok
			log.Printf("recorder: microphone prompt returned, granted=%t", mic)
		case recorder.Denied:
			mic = false
		}
	}
	if !mic && !wantSystem {
		return idleState(), errMicDenied
	}
	dir, err := core.NewLive(core.LiveMeta{Microphone: mic, System: wantSystem, Folder: opts.Folder})
	if err != nil {
		return idleState(), err
	}
	settings := core.LoadSettings()
	preview := !opts.DisablePreview && canPreview(settings.ASR)
	err = r.Start(recorder.Options{Folder: dir, Microphone: mic, MicrophoneUID: opts.Microphone, System: wantSystem, Preview: preview})
	if err != nil {
		_ = os.RemoveAll(dir)
		switch {
		case errors.Is(err, recorder.ErrBusy):
			return broadcastLive(), i18n.Error("已在录音")
		case errors.Is(err, recorder.ErrNothing):
			return idleState(), i18n.Error("麦克风和系统音频均无法录制")
		}
		return idleState(), i18n.Error("无法开始录音：%v", err)
	}
	Library{}.SaveRecordChoice(opts)
	now := time.Now()
	stop := make(chan struct{})
	live.Lock()
	live.dir, live.opts, live.micOff, live.paused = dir, opts, wantMic && !mic, false
	live.saved, live.err = "", ""
	live.watch = &endWatch{lastSound: now, inCall: map[string]string{}}
	live.stop = stop
	live.last = LiveState{}
	if preview && core.LoadSettings().ASR == settings.ASR {
		live.preview = startPreview(settings)
		live.preview.book = newMeeting(settings.LiveSummary())
	}
	live.Unlock()
	log.Printf("live: recording into %s (mic %v, system %v)", dir, mic, wantSystem)
	go watchLive(r, stop)
	showTray()
	setRecordMenu(true)
	return broadcastLive(), nil
}

// stopRecording stops and saves; why says what stopped it by itself, "" for
// the user.
func stopRecording(why string) (LiveState, error) {
	r, err := recorderOf()
	if err != nil {
		return idleState(), errNoRecorder
	}
	live.Lock()
	if live.dir == "" {
		live.Unlock()
		return idleState(), i18n.Error("当前未在录音")
	}
	dir := live.dir
	close(live.stop)
	var doc LiveDocument
	if live.preview != nil && live.preview.book != nil {
		m := live.preview.book
		m.close()
		if m.pending != "" {
			m.commit(m.pending)
		} else if draft := live.preview.view.Draft; draft != "" {
			m.commit(draft)
		}
		doc = m.document()
	}
	live.preview.finish()
	live.preview = nil
	live.dir, live.paused, live.watch, live.meeting = "", false, nil, ""
	live.saving = true
	done := make(chan struct{})
	live.done = done
	live.Unlock()
	res, err := r.Stop()
	if err != nil {
		log.Printf("live: stop: %v", err)
	}
	hideTray()
	setRecordMenu(false)
	state := broadcastLive()
	heard := map[string]bool{}
	if res.Microphone != "" {
		heard["mic"] = res.MicrophoneHeard
	}
	if res.System != "" {
		heard["system"] = res.SystemHeard
	}
	go func() {
		defer close(done)
		id, err := core.FinishLive(context.Background(), dir, heard)
		if err == nil && id != "" && len(doc.Lines) > 0 {
			doc.outline(doc.Summarized)
			if core.SaveLiveOutline(id, doc.Topics) != nil {
				log.Print("live: could not save topic map")
			}
		}
		live.Lock()
		live.saving, live.saved = false, id
		live.err = ""
		if err != nil {
			live.err = err.Error()
			log.Printf("live: %s: %v", dir, err)
		}
		live.Unlock()
		broadcastLive()
		if why != "" {
			notifyStopped(why, id, err)
		}
	}()
	return state, nil
}

// idleLocked is the state between recordings; the lock is held.
func idleLocked() LiveState {
	return LiveState{Saving: live.saving, Saved: live.saved, Error: live.err}
}

func idleState() LiveState {
	live.Lock()
	defer live.Unlock()
	return idleLocked()
}

// broadcastLive sends the state as it is now.
func broadcastLive() LiveState {
	live.Lock()
	var s LiveState
	if live.dir == "" {
		s = idleLocked()
	} else {
		s = currentLiveLocked()
	}
	live.Unlock()
	_ = LiveChanged.Broadcast(s)
	return s
}

// watchLive reads the recorder ten times a second while it records, and
// asks which meeting apps use a microphone every two seconds.
func watchLive(r recorder.Recorder, stop <-chan struct{}) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for n := 0; ; n++ {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		st := r.State()
		var calls map[string]string
		if n%20 == 0 {
			calls = map[string]string{}
			for _, a := range r.MeetingApps() {
				calls[a.BundleID] = a.Name
			}
		}
		now := time.Now()
		live.Lock()
		if live.dir == "" || live.stop != stop {
			live.Unlock()
			return
		}
		if live.preview.active() && !live.paused {
			pcm := r.ReadPreview()
			live.preview.book.audio(pcm)
			live.preview.offer(pcm)
		}
		sound := st.Microphone.Level >= speechLevel || st.System.Level >= speechLevel
		stopFor := live.watch.tick(now, calls, sound, live.paused)
		if calls != nil {
			live.meeting = ""
			for _, name := range calls {
				live.meeting = name
			}
		}
		live.last = LiveState{Recording: true, Paused: live.paused, Seconds: st.Seconds,
			Microphone: source(st.Microphone, live.micOff), System: source(st.System, false),
			Ending: live.watch.ending(now), Meeting: live.meeting}
		state := currentLiveLocked()
		live.Unlock()
		_ = LiveChanged.Broadcast(state)
		if n%10 == 0 {
			updateTray()
		}
		if stopFor != "" {
			go stopRecording(stopFor)
			return
		}
	}
}

func source(s recorder.Source, denied bool) LiveSource {
	if denied {
		return LiveSource{On: true, Problem: "denied"}
	}
	p := string(s.Problem)
	if p == "ok" {
		p = ""
	}
	return LiveSource{On: s.On, Running: s.Running, Level: s.Level, Heard: s.Heard, Device: s.Device, EchoCancel: s.EchoCancel, Problem: p}
}

// MARK: - The end of a meeting

// endWatch notices a meeting's end: a meeting app that used the microphone
// during the recording lets it go and then nothing more is heard for
// appGrace (muting oneself in the app lets it go too, but the others go on
// talking), or nobody speaks for silenceAfter outside a meeting.
type endWatch struct {
	inCall    map[string]string
	calling   bool
	reason    string
	app       string
	deadline  time.Time
	lastSound time.Time
}

// tick takes what goes on now (calls is nil between the looks at the
// meeting apps) and says why to stop now, or "".
func (w *endWatch) tick(now time.Time, calls map[string]string, sound, paused bool) string {
	if sound || paused {
		w.lastSound = now
		switch w.reason {
		case "silence":
			w.reason = ""
		case "app":
			w.deadline = now.Add(appGrace)
		}
	}
	if calls != nil {
		for id, name := range calls {
			w.inCall[id] = name
		}
		hungUp := len(w.inCall) > 0
		for id := range w.inCall {
			if _, still := calls[id]; still {
				hungUp = false
			}
		}
		switch {
		case hungUp && w.reason != "app":
			w.reason, w.deadline = "app", now.Add(appGrace)
			for _, name := range w.inCall {
				w.app = name
			}
		case !hungUp && w.reason == "app":
			w.reason = ""
		}
		w.calling = len(calls) > 0
	}
	if w.calling && w.reason == "silence" {
		w.reason = ""
	}
	if w.reason == "" && !w.calling && !paused && now.Sub(w.lastSound) >= silenceAfter {
		w.reason, w.deadline = "silence", now.Add(silenceCountdown)
	}
	if w.reason != "" && !now.Before(w.deadline) {
		why := w.reason
		w.reason = ""
		return why
	}
	return ""
}

// keepGoing forgets the end on its way, and the meeting apps seen: the
// recording goes on until one is used again and let go.
func (w *endWatch) keepGoing(now time.Time) {
	w.reason = ""
	w.lastSound = now
	w.inCall = map[string]string{}
}

// ending is the end on its way, shown once it is near: the meeting app's in
// the last 20 seconds (before, someone may still speak), silence's at once.
func (w *endWatch) ending(now time.Time) *LiveEnding {
	if w == nil || w.reason == "" {
		return nil
	}
	left := int(w.deadline.Sub(now).Seconds() + 0.999)
	if w.reason == "app" && left > 20 {
		return nil
	}
	return &LiveEnding{Reason: w.reason, App: w.app, Seconds: max(0, left)}
}

func notifyStopped(why, id string, err error) {
	if !mygo.NotificationsSupported() {
		return
	}
	body := tr("10 分钟无人发言")
	if why == "app" {
		body = tr("会议已结束")
	}
	title := tr("录音已保存")
	if err != nil {
		title, body = tr("录音保存失败"), err.Error()
	}
	n := mygo.NewNotification(mygo.NotificationOptions{ID: "live/" + id, Title: title, Body: body})
	n.OnClick(func() {
		if id != "" {
			navigate("#/r/" + id)
		} else {
			navigate("#/")
		}
		n.Close()
	})
	go func() {
		if err := n.Show(); err != nil {
			log.Printf("notification: %v", err)
		}
	}()
}

// MARK: - The menu bar item and the menu

func showTray() {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{ID: "pause", Label: tr("暂停"), Click: func(*mygo.MenuItem, *mygo.Window) {
			live.Lock()
			p := live.paused
			live.Unlock()
			Library{}.PauseRecording(!p)
		}},
		{ID: "stop", Label: tr("停止录音"), Click: func(*mygo.MenuItem, *mygo.Window) { go stopRecording("") }},
		mygo.Separator(),
		{Label: tr("打开记得"), Click: func(*mygo.MenuItem, *mygo.Window) { navigate("#/") }},
	})
	t, err := mygo.NewTray(mygo.TrayOptions{ID: "recording", Icon: trayRecording, IconIsTemplate: true, Title: clockTitle(0),
		ToolTip: tr("记得 · 录音中"), Menu: menu})
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	live.Lock()
	live.tray, live.menu = t, menu
	live.Unlock()
}

// relabelRecording says the menu's record item and the menu bar item again
// in the language now shown, for a recording under way.
func relabelRecording() {
	live.Lock()
	on := live.tray != nil
	live.Unlock()
	setRecordMenu(on)
	if !on {
		return
	}
	hideTray()
	showTray()
	updateTray()
}

func hideTray() {
	live.Lock()
	t := live.tray
	live.tray, live.menu = nil, nil
	live.Unlock()
	if t != nil {
		t.Destroy()
	}
}

func updateTray() {
	live.Lock()
	t, menu, paused, seconds := live.tray, live.menu, live.paused, live.last.Seconds
	live.Unlock()
	if t == nil {
		return
	}
	t.SetTitle(clockTitle(seconds))
	if paused {
		_ = t.SetIcon(trayPaused, true)
		t.SetToolTip(tr("记得 · 已暂停"))
	} else {
		_ = t.SetIcon(trayRecording, true)
		t.SetToolTip(tr("记得 · 录音中"))
	}
	if item := menu.ItemByID("pause"); item != nil {
		if paused {
			item.SetLabel(tr("继续@@录音"))
		} else {
			item.SetLabel(tr("暂停"))
		}
	}
}

// clockTitle is the time recorded, with figure spaces so the menu bar item
// keeps its width: " 4:05", "12:34", "1:02:03".
func clockTitle(seconds float64) string {
	s := int(seconds)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	t := fmt.Sprintf("%2d:%02d", s/60, s%60)
	if t[0] == ' ' {
		t = "\u2007" + t[1:]
	}
	return t
}

func setRecordMenu(recording bool) {
	if appMenu == nil {
		return
	}
	if item := appMenu.ItemByID("record"); item != nil {
		if recording {
			item.SetLabel(tr("停止录音"))
		} else {
			item.SetLabel(tr("开始录音"))
		}
	}
}

// toggleRecording starts or stops recording from the menu, with what was
// chosen last.
func toggleRecording() {
	live.Lock()
	busy := live.dir != ""
	live.Unlock()
	if busy {
		go stopRecording("")
		return
	}
	go func() {
		navigate("#/")
		if _, err := startRecording(context.Background(), Library{}.RecordChoice()); err != nil {
			if errors.Is(err, errMicDenied) {
				res, _ := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Message: tr("未获得麦克风权限"),
					Detail: tr("请在系统设置中允许「记得」使用麦克风"), Buttons: []string{tr("取消"), tr("打开设置")}, CancelButton: 0})
				if res.Button == 1 {
					_ = Library{}.OpenPrivacy("microphone")
				}
				return
			}
			mygo.Dialog.Error(tr("无法开始录音"), err.Error())
		}
	}()
}

// MARK: - Quitting and starting again

// holdQuit asks before quitting while recording, and quits once the
// recording is saved; a logout or shutdown only closes the files, saved
// the next time the app opens.
func holdQuit(e *mygo.QuitEvent) {
	if e.SessionEnding {
		sessionEnding.Store(true)
	}
	live.Lock()
	recording, done := live.dir != "", live.done
	saving := live.saving
	live.Unlock()
	if !recording && !saving {
		return
	}
	if e.SessionEnding {
		if recording {
			if r, err := recorderOf(); err == nil {
				live.Lock()
				if live.preview != nil {
					live.preview.cancel()
					if m := live.preview.book; m != nil {
						m.close()
					}
					live.preview = nil
				}
				live.Unlock()
				_, _ = r.Stop()
			}
		}
		return
	}
	e.PreventDefault()
	go func() {
		if recording {
			res, _ := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Message: tr("正在录音，停止并退出？"),
				Detail: tr("已录制的内容将会保存"), Buttons: []string{tr("取消"), tr("停止并退出")}, CancelButton: 0})
			if res.Button != 1 {
				return
			}
			if _, err := stopRecording(""); err != nil {
				log.Printf("live: %v", err)
			}
			live.Lock()
			done = live.done
			live.Unlock()
		}
		if done != nil {
			select {
			case <-done:
			case <-time.After(2 * time.Minute):
			}
		}
		mygo.App.Quit()
	}()
}

// recoverLive saves the recordings left unfinished when the app last
// stopped.
func recoverLive(ctx context.Context) {
	for _, dir := range core.PendingLive("") {
		if ctx.Err() != nil {
			return
		}
		id, err := core.FinishLive(ctx, dir, nil)
		if err != nil {
			log.Printf("live: recovering %s: %v", dir, err)
			continue
		}
		if ctx.Err() != nil || shuttingDown.Load() {
			return
		}
		// Never call mygo.NotificationsSupported (onMainValue) inside the waited
		// recoverLive goroutine: OnQuit runs on the main thread and waits on bgWG.
		recID := id
		go func() {
			if shuttingDown.Load() || !canNotify() {
				return
			}
			n := mygo.NewNotification(mygo.NotificationOptions{ID: "live/" + recID, Title: tr("已恢复上次的录音"), Body: tr("应用退出时未停止的录音")})
			n.OnClick(func() { navigate("#/r/" + recID); n.Close() })
			if err := n.Show(); err != nil {
				log.Printf("notification: %v", err)
			}
		}()
	}
}

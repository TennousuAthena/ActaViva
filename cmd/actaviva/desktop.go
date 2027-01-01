package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

// Change tells the page that a recording changed: its new state, or that it is gone.
type Change struct {
	ID          string  `json:"id"`
	Status      string  `json:"status"`
	Stage       string  `json:"stage"`
	StageLabel  string  `json:"stage_label"`
	Progress    float64 `json:"progress"`
	Error       string  `json:"error"`
	NotesStatus string  `json:"notes_status"`
	ExportError string  `json:"export_error"`
	Title       string  `json:"title"`
	Deleted     bool    `json:"deleted"`
	// Outside says the page didn't change it: an agent or the command line did.
	Outside bool `json:"outside"`
}

// RecordingChanged is sent whenever a recording changes, as the queue works on it.
var RecordingChanged = mygo.NewEvent[Change]("recording:changed")

// Navigate asks the page to show a route, such as "#/r/<id>@90".
var Navigate = mygo.NewEvent[string]("navigate")

var (
	appMenu                *mygo.Menu
	mainWindow             *mygo.Window
	windowMu               sync.Mutex
	pendingNav             string
	pageReady              bool
	mediaBase              string
	mediaMu                sync.Mutex
	mediaServer            *http.Server
	processing             bool
	shuttingDown           atomic.Bool
	sessionEnding          atomic.Bool
	postSessionEndQuit     = finishSessionEndingExit
	badgeMu                sync.RWMutex
	setBadgeCount          = mygo.App.SetBadgeCount
	badgeOnce              sync.Once
	badgeCh                = make(chan int, 1)
	notifyMu               sync.RWMutex
	notificationsSupported = mygo.NotificationsSupported

	bgMu     sync.Mutex
	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
)

func canNotify() bool {
	notifyMu.RLock()
	fn := notificationsSupported
	notifyMu.RUnlock()
	return fn != nil && fn()
}

// MARK: - Changes, coalesced

var pending = struct {
	sync.Mutex
	ids map[string]bool // whether it was outside
}{ids: map[string]bool{}}

func recordingChanged(id string) { noteChange(id, core.ByAgent()) }

// noteChange has the page told of a change within a moment; outside is one
// not made from it: by an agent, or by the command line.
func noteChange(id string, outside bool) {
	pending.Lock()
	pending.ids[id] = pending.ids[id] || outside
	pending.Unlock()
}

func startDesktopLoops(runRecover bool) {
	startDesktopLoopsWithIntervals(runRecover, 200*time.Millisecond, time.Second)
}

func startDesktopLoopsWithIntervals(runRecover bool, flushEvery, touchEvery time.Duration) {
	shuttingDown.Store(false)
	sessionEnding.Store(false)
	bgMu.Lock()
	if bgCancel != nil {
		bgMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	bgCancel = cancel
	if runRecover {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			recoverLive(ctx)
		}()
	}
	bgWG.Add(2)
	go func() {
		defer bgWG.Done()
		flushChanges(ctx, flushEvery)
	}()
	go func() {
		defer bgWG.Done()
		watchTouched(ctx, touchEvery)
	}()
	bgMu.Unlock()
}

// stopDesktopLoops cancels and waits for background pollers and startup
// recovery before core.Close tears down the database. It returns false if ctx
// expires while a goroutine is still running.
func stopDesktopLoops(ctx context.Context) bool {
	bgMu.Lock()
	cancel := bgCancel
	bgCancel = nil
	bgMu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		bgWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

func flushChanges(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pending.Lock()
			ids := pending.ids
			pending.ids = map[string]bool{}
			pending.Unlock()
			if len(ids) == 0 {
				continue
			}
			for id, outside := range ids {
				if ctx.Err() != nil {
					return
				}
				if id == "" { // folders
					_ = LibraryChanged.Broadcast(true)
					continue
				}
				rec := core.GetRec(id)
				if rec == nil {
					_ = RecordingChanged.Broadcast(Change{ID: id, Deleted: true})
					continue
				}
				_ = RecordingChanged.Broadcast(Change{ID: id, Status: rec.Status, Stage: rec.Stage, StageLabel: stageLabel(rec),
					Progress: rec.Progress, Error: rec.Error, NotesStatus: rec.NotesStatus, ExportError: rec.ExportError, Title: rec.Title, Outside: outside})
			}
			if ctx.Err() != nil {
				return
			}
			updateBadge()
		}
	}
}

// watchTouched shows what an agent or the command line changes in the
// library, which happens in their own process.
func watchTouched(ctx context.Context, every time.Duration) {
	core.TakeTouched() // from while the app was closed
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, id := range core.TakeTouched() {
				noteChange(id, true)
			}
		}
	}
}

func updateBadge() {
	row, _ := core.DB.Q1("SELECT count(*) AS c FROM recordings WHERE status IN ('queued','processing')")
	n := 0
	if row != nil {
		n = int(row.I("c"))
	}
	// Dispatch dock badge updates off the DB poller goroutine: SetBadgeCount
	// synchronizes with the main UI thread (onMain), which runs OnQuit and
	// waits for stopDesktopLoops(). Keeping the UI call non-blocking avoids
	// deadlocking shutdown while still ensuring all DB reads finish before Close.
	badgeOnce.Do(func() {
		go func() {
			for count := range badgeCh {
				badgeMu.RLock()
				fn := setBadgeCount
				badgeMu.RUnlock()
				if fn != nil {
					fn(count)
				}
			}
		}()
	})
	select {
	case badgeCh <- n:
	default:
		select {
		case <-badgeCh:
		default:
		}
		select {
		case badgeCh <- n:
		default:
		}
	}
}

// MARK: - Audio

// serveMedia plays the library's audio to the page from a loopback server:
// the media player of some webviews can't play a custom protocol, and the
// secret in the path keeps other programs on the Mac out.
func serveMedia() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Printf("media server: %v", err)
		return
	}
	token := core.MediaToken()
	if token == "" {
		ln.Close()
		return
	}
	base := "http://" + ln.Addr().String() + "/" + token + "/"
	mux := http.NewServeMux()
	mux.HandleFunc("/"+token+"/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"+token+"/"), "/")
		if len(parts) != 2 || parts[0] == "" || strings.ContainsAny(parts[0], `./\`) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		switch {
		case parts[0] == "avatars":
			// An avatar photo: /avatars/<file>.jpg
			if p := core.AvatarPath(parts[1]); p != "" {
				w.Header().Set("Content-Type", "image/jpeg")
				http.ServeFile(w, r, p)
				return
			}
		case parts[0] == "samples" && strings.HasSuffix(parts[1], ".wav"):
			// A clip of a voiceprint: /samples/<clip id>.wav
			if p := core.SamplePath(strings.TrimSuffix(parts[1], ".wav")); p != "" {
				w.Header().Set("Content-Type", "audio/wav")
				http.ServeFile(w, r, p)
				return
			}
		case parts[0] == "voices" && strings.HasSuffix(parts[1], ".wav"):
			// A voiceprint's reference audio: /voices/<voice id>.wav
			if vid := strings.TrimSuffix(parts[1], ".wav"); !strings.ContainsAny(vid, `./\`) {
				w.Header().Set("Content-Type", "audio/wav")
				http.ServeFile(w, r, filepath.Join(core.VoiceprintDir, vid+".wav"))
				return
			}
		case parts[1] == "audio.wav":
			w.Header().Set("Content-Type", "audio/wav")
			http.ServeFile(w, r, filepath.Join(core.RecDir(parts[0]), "audio.wav"))
			return
		case parts[1] == "audio.m4a":
			w.Header().Set("Content-Type", "audio/mp4")
			http.ServeFile(w, r, filepath.Join(core.RecDir(parts[0]), "audio.m4a"))
			return
		}
		http.NotFound(w, r)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	mediaMu.Lock()
	if mediaServer != nil {
		_ = mediaServer.Close()
	}
	mediaServer = srv
	mediaBase = base
	mediaMu.Unlock()
	go func() { _ = srv.Serve(ln) }()
}

func currentMediaBase() string {
	mediaMu.Lock()
	defer mediaMu.Unlock()
	return mediaBase
}

// stopMedia drains active media HTTP requests before core.Close. Returns false
// if ctx expires while a request handler is still running.
func stopMedia(ctx context.Context) bool {
	mediaMu.Lock()
	srv := mediaServer
	mediaServer = nil
	mediaBase = ""
	mediaMu.Unlock()
	if srv == nil {
		return true
	}
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
		return false
	}
	return true
}

// MARK: - Window

func openMainWindow() *mygo.Window {
	windowMu.Lock()
	defer windowMu.Unlock()
	if mainWindow != nil {
		mainWindow.Show()
		mainWindow.Restore()
		mainWindow.Focus()
		return mainWindow
	}
	mainWindow = mygo.NewWindow(mygo.WindowOptions{
		Title:         tr("记得"),
		Width:         1280,
		Height:        860,
		MinWidth:      760,
		MinHeight:     520,
		StateKey:      "main",
		URL:           "/",
		TitleBarStyle: mygo.TitleBarHiddenInset,
		// Solid neutrals only (DESIGN.md): the page paints the sidebar itself.
		BackgroundColor: "light-dark(#FFFFFF, #181818)",
	})
	mainWindow.OnClose(func(*mygo.CloseEvent) {
		log.Printf("window: close requested pid=%d", os.Getpid())
	})
	mainWindow.OnClosed(func() {
		windowMu.Lock()
		mainWindow = nil
		pageReady = false
		windowMu.Unlock()
	})
	mainWindow.Page().OnContextMenu(nativeMenu)
	return mainWindow
}

// webItems are the web view's own context menu items that belong to a
// browser, not to an app: going back and forward, links, images, media.
var webItems = []string{mygo.ContextMenuBack, mygo.ContextMenuForward, mygo.ContextMenuReload, mygo.ContextMenuStop,
	mygo.ContextMenuInspect, mygo.ContextMenuOpenLink, mygo.ContextMenuOpenLinkInNewWindow, mygo.ContextMenuDownloadLink,
	mygo.ContextMenuCopyLink, mygo.ContextMenuOpenImageInNewWindow, mygo.ContextMenuDownloadImage, mygo.ContextMenuCopyImage,
	mygo.ContextMenuCopyImageURL, mygo.ContextMenuOpenFrameInNewWindow, mygo.ContextMenuOpenMediaInNewWindow,
	mygo.ContextMenuDownloadMedia, mygo.ContextMenuCopyMediaURL, mygo.ContextMenuMediaControls, mygo.ContextMenuMediaLoop,
	mygo.ContextMenuMediaFullScreen, mygo.ContextMenuPictureInPicture, mygo.ContextMenuPrint, mygo.ContextMenuSearchWeb,
	mygo.ContextMenuShare}

// nativeMenu keeps the web view's context menu to text fields, where it has
// what a Mac text field has (cut, copy, paste, spelling). Everywhere else
// the page shows its own menus, or none.
func nativeMenu(e *mygo.ContextMenuEvent) {
	if !e.Editable {
		e.PreventDefault()
		return
	}
	e.Menu.Remove(webItems...)
}

func navigate(route string) {
	win := openMainWindow()
	windowMu.Lock()
	if !pageReady || mainWindow != win {
		pendingNav = route
		windowMu.Unlock()
		return
	}
	windowMu.Unlock()
	_ = Navigate.Emit(win, route)
}

// TakeNavigation returns the route waiting for the page to subscribe.
func (Library) TakeNavigation() string {
	windowMu.Lock()
	defer windowMu.Unlock()
	pageReady = true
	route := pendingNav
	pendingNav = ""
	return route
}

// openDeepLink opens actaviva://r/<id>?t=<seconds>, and jide:// the same:
// Markdown exported before the English name changed links there.
func openDeepLink(raw string) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "actaviva" && u.Scheme != "jide") {
		return
	}
	path := strings.Trim(u.Host+u.Path, "/")
	switch {
	case strings.HasPrefix(path, "r/"):
		route := "#/r/" + strings.TrimPrefix(path, "r/")
		if t := u.Query().Get("t"); t != "" {
			route += "@" + t
		}
		navigate(route)
	case path == "people" || path == "voices":
		navigate("#/voices")
	case strings.HasPrefix(path, "voices/"):
		navigate("#/" + path)
	case path == "todos" || path == "ask" || path == "settings":
		navigate("#/" + path)
	default:
		navigate("#/")
	}
}

func notifyReady(rec *core.Recording) {
	if rec == nil || shuttingDown.Load() {
		return
	}
	id := rec.ID
	title, body := tr("纪要已生成"), rec.Title
	switch rec.NotesStatus {
	case "failed":
		title, body = tr("纪要生成失败"), tr("%s：%s", rec.Title, rec.Error)
	case "none":
		title = tr("转写完成")
	}
	if rec.Status == "failed" {
		title, body = tr("处理失败"), tr("%s：%s", rec.Title, rec.Error)
	}
	// Run NotificationsSupported (onMainValue) and Show off the pipeline worker
	// goroutine so Queue.Stop() waiting on OnQuit (main thread) can never deadlock.
	go func() {
		if shuttingDown.Load() || !canNotify() {
			return
		}
		n := mygo.NewNotification(mygo.NotificationOptions{ID: "rec/" + id, Title: title, Body: body})
		n.OnClick(func() {
			navigate("#/r/" + id)
			n.Close()
		})
		if err := n.Show(); err != nil {
			log.Printf("notification: %v", err)
		}
	}()
}

func (Library) Quit() { mygo.App.Quit() }

// MARK: - Menus

func buildMenu() *mygo.Menu {
	inboxLabel, libraryLabel := tr("打开收件箱"), tr("打开录音库")
	if runtime.GOOS == "darwin" {
		inboxLabel, libraryLabel = tr("在访达中显示收件箱"), tr("在访达中显示录音库")
	} else if runtime.GOOS == "windows" {
		inboxLabel, libraryLabel = tr("在文件资源管理器中显示收件箱"), tr("在文件资源管理器中显示录音库")
	}
	go_ := func(route string) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { navigate(route) }
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: tr("记得"), Submenu: []*mygo.MenuItem{
			{Label: tr("关于记得"), Click: go_("#/settings?tab=about")},
			mygo.Separator(),
			{Label: tr("设置…"), Accelerator: "CmdOrCtrl+,", Click: go_("#/settings")},
			mygo.Separator(),
			{Role: mygo.RoleHide, Label: tr("隐藏记得")},
			{Role: mygo.RoleHideOthers, Label: tr("隐藏其他")},
			{Role: mygo.RoleUnhide, Label: tr("全部显示")},
			mygo.Separator(),
			{Role: mygo.RoleQuit, Label: tr("退出记得"), Accelerator: "CmdOrCtrl+Q"},
		}},
		{Label: tr("文件"), Submenu: []*mygo.MenuItem{
			{ID: "record", Label: tr("开始录音"), Accelerator: "CmdOrCtrl+R", Disabled: runtime.GOOS != "darwin", Click: func(*mygo.MenuItem, *mygo.Window) { toggleRecording() }},
			{Label: tr("导入录音…"), Accelerator: "CmdOrCtrl+O", Click: func(_ *mygo.MenuItem, w *mygo.Window) {
				go func() {
					paths, err := chooseMedia(w)
					if err != nil || len(paths) == 0 {
						return
					}
					result, err := importPaths(paths)
					if err != nil {
						mygo.Dialog.Error(tr("导入失败"), err.Error())
						return
					}
					if len(result.Problems) > 0 {
						mygo.Dialog.Error(tr("导入失败"), strings.Join(result.Problems, "\n"))
					}
					navigate("#/")
				}()
			}},
			{Label: inboxLabel, Click: func(*mygo.MenuItem, *mygo.Window) { _ = mygo.Shell.OpenPath(core.InboxDir()) }},
			{Label: libraryLabel, Click: func(*mygo.MenuItem, *mygo.Window) { _ = mygo.Shell.OpenPath(core.Home) }},
			mygo.Separator(),
			{Role: mygo.RoleClose, Label: tr("关闭窗口")},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: tr("前往"), Submenu: []*mygo.MenuItem{
			{Label: tr("录音"), Accelerator: "CmdOrCtrl+1", Click: go_("#/")},
			{Label: tr("问答"), Accelerator: "CmdOrCtrl+2", Click: go_("#/ask")},
			{Label: tr("待办"), Accelerator: "CmdOrCtrl+3", Click: go_("#/todos")},
			{Label: tr("声纹"), Accelerator: "CmdOrCtrl+4", Click: go_("#/voices")},
			mygo.Separator(),
			{Label: tr("搜索…"), Accelerator: "CmdOrCtrl+K", Click: go_("#/?focus=search")},
		}},
		// An app's View menu, not a browser's: no reloading or zooming the page.
		{Label: tr("显示"), Submenu: []*mygo.MenuItem{{Role: mygo.RoleToggleFullScreen}}},
		{Role: mygo.RoleWindowMenu},
		{Label: tr("帮助"), Submenu: []*mygo.MenuItem{{Label: tr("新手引导"), Click: func(*mygo.MenuItem, *mygo.Window) { go showGuide() }}}},
	})
}

// extendPath lets an app opened from Finder find ffmpeg, claude and the rest,
// which live outside the short PATH macOS gives it.
func extendPath() {
	if runtime.GOOS == "windows" {
		return
	}
	home, _ := os.UserHomeDir()
	dirs := []string{filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin"}
	have := map[string]bool{}
	parts := strings.Split(os.Getenv("PATH"), ":")
	for _, p := range parts {
		have[p] = true
	}
	add := []string{}
	for _, d := range dirs {
		if !have[d] {
			add = append(add, d)
		}
	}
	if len(add) > 0 {
		_ = os.Setenv("PATH", strings.Join(append(add, parts...), ":"))
	}
}

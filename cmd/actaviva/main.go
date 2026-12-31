// ActaViva is a library of recordings on this Mac: it transcribes them, tells the
// voices apart, writes notes that cite what was said, and finds and answers
// from them. The same program is a command line and an MCP server for agents.
package main

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

var opened = struct {
	sync.Mutex
	ready bool
	files []string
}{}

func openFile(path string) {
	opened.Lock()
	if !opened.ready {
		opened.files = append(opened.files, path)
		opened.Unlock()
		return
	}
	opened.Unlock()
	go func() {
		if _, err := importPaths([]string{path}); err != nil {
			mygo.Dialog.Error(tr("导入失败"), err.Error())
			return
		}
		navigate("#/")
	}()
}

func setupLogging() {
	dir, err := mygo.App.Path(mygo.PathLogs)
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "actaviva.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	// A GUI launch may have no writable stderr. MultiWriter stops on error.
	log.SetOutput(io.MultiWriter(f, os.Stderr))
}

const (
	desktopID  = "moe.kiwi.actaviva"
	previousID = "dev.actaviva.app"
)

// Keep MyGo state separate from the recording library, even if creating
// the state directory fails. Only a production GUI launch migrates it.
func appFolders(opening bool) string {
	if isPortable() {
		return ""
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	dev := mygo.IsDev()
	var language string
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "darwin" {
		logs := filepath.Join(home, "Library/Logs/ActaViva")
		if opening && !dev {
			language = previousLanguage(filepath.Join(config, desktopID), filepath.Join(home, "Library/Preferences", previousID+".plist"))
			for _, name := range []string{"记得", "記得"} { // i18n:off
				moveMissing(filepath.Join(home, "Library/Logs", name), logs)
			}
		}
		if err := os.MkdirAll(logs, 0755); err == nil {
			mygo.App.SetPath(mygo.PathLogs, logs)
		}
	}
	if opening && !dev {
		migrateLogin(config)
	}
	mygo.App.SetPath(mygo.PathUserData, stateFolder(config, opening, dev))
	return language
}

// Before the first window state is imported or saved, carry over an
// explicit app language. Never import unrelated system preferences.
func previousLanguage(state, plist string) string {
	if _, err := os.Lstat(filepath.Join(state, "window-state.json")); !os.IsNotExist(err) {
		return ""
	}
	if src, err := os.Lstat(plist); err != nil || !src.Mode().IsRegular() {
		return ""
	}
	data, err := exec.Command("/usr/bin/plutil", "-extract", "AppleLanguages.0", "raw", "-o", "-", plist).Output()
	lang := strings.TrimSpace(string(data))
	if err != nil || !slices.Contains(i18n.Languages(), lang) {
		return ""
	}
	return lang
}

func stateFolder(config string, opening, dev bool) string {
	id := desktopID
	if dev {
		id += ".dev"
	}
	state := filepath.Join(config, id)
	if opening && !dev {
		moveMissing(filepath.Join(config, previousID), state)
		moveMissing(filepath.Join(config, "记得"), state) // i18n:off
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		log.Printf("window state: %v", err)
	}
	return state
}

// Move only missing entries. A second launch completes interrupted moves,
// and conflicting files from an older app stay in its own directory.
func moveMissing(old, dest string) {
	src, err := os.Lstat(old)
	if err != nil {
		return
	}
	if src.Mode().IsRegular() {
		// Link publishes a complete file without replacing an existing one.
		if err := os.Link(old, dest); err != nil && !os.IsExist(err) {
			return
		}
		// Retry an interrupted unlink only if neither side was replaced.
		dst, err := os.Lstat(dest)
		if err != nil || !os.SameFile(src, dst) {
			return
		}
		if current, err := os.Lstat(old); err == nil && os.SameFile(src, current) {
			_ = os.Remove(old)
		}
		return
	}
	if !src.IsDir() {
		return
	}
	if err := os.Mkdir(dest, src.Mode().Perm()); err != nil {
		if dst, err := os.Lstat(dest); err != nil || !dst.IsDir() {
			return
		}
	}
	entries, err := os.ReadDir(old)
	if err != nil {
		return
	}
	for _, entry := range entries {
		moveMissing(filepath.Join(old, entry.Name()), filepath.Join(dest, entry.Name()))
	}
	_ = os.Remove(old) // only succeeds if empty
}

// SetLocale resolves and caches the displayed language immediately. Register
// the supported languages first, before building menus or any prompts. MyGo
// refreshes its cache at Run without notifying OnLocaleChanged listeners.
func initialLanguage(app interface {
	SetLanguages(...string)
	ChosenLocale() string
	SetLocale(string)
	Locale() string
}, previous string) (string, bool) {
	app.SetLanguages(i18n.En, i18n.Hans, i18n.Hant)
	if previous != "" && app.ChosenLocale() == "" {
		app.SetLocale(previous)
	}
	return app.Locale(), app.ChosenLocale() != ""
}

func followLanguage(previous string) {
	lang, picked := initialLanguage(mygo.App, previous)
	i18n.Set(lang)
	languagePicked.Store(picked)
	mygo.App.OnLocaleChanged(func(lang string) {
		i18n.Set(lang)
		windowMu.Lock()
		w := mainWindow
		windowMu.Unlock()
		if w != nil {
			w.SetTitle(tr("记得"))
		}
		if appMenu != nil {
			appMenu = buildMenu()
			mygo.App.SetMenu(appMenu)
			relabelRecording()
		}
	})
}

// keepLanguage has a library from before the app had other languages stay in
// Simplified Chinese on a system in another, and its notes with it; a new one
// follows the system. Either way the settings can change it.
func keepLanguage(fresh bool) {
	if core.LoadSettings().Languages {
		return
	}
	if !fresh && !languagePicked.Load() && i18n.Lang() != i18n.Hans {
		if err := (Library{}).SetLanguage(i18n.Hans); err != nil {
			log.Printf("language: %v", err)
			return
		}
	}
	if _, err := core.UpdateSettings(func(s *core.Settings) { s.Languages = true }); err != nil {
		log.Printf("language: %v", err)
	}
}

// languagePicked says whether the user picked the language in the settings,
// rather than the system's.
var languagePicked atomic.Bool

func pickedLanguage() string {
	if !languagePicked.Load() {
		return ""
	}
	return i18n.Lang()
}

// SetLanguage has the app shown in one of its languages, or, with "", in the
// system's. The page loads again.
func (Library) SetLanguage(lang string) error {
	if lang != "" && !slices.Contains(i18n.Languages(), lang) {
		return i18n.Error("不支持此语言")
	}
	languagePicked.Store(lang != "")
	mygo.App.SetLocale(lang)
	return nil
}

// Old libraries and unrecognized values follow the system.
func appearanceSource(value string) mygo.ThemeSource {
	switch source := mygo.ThemeSource(value); source {
	case mygo.ThemeLight, mygo.ThemeDark:
		return source
	default:
		return mygo.ThemeSystem
	}
}

// SetAppearance changes the window and the page together, without reloading it.
func (Library) SetAppearance(value string) error {
	source := appearanceSource(value)
	if string(source) != value {
		return i18n.Error("不支持此外观")
	}
	if _, err := core.UpdateSettings(func(s *core.Settings) { s.Appearance = value }); err != nil {
		return err
	}
	mygo.Theme.SetSource(source)
	return nil
}

func tr(text string, a ...any) string { return i18n.T(text, a...) }

const shutdownTimeout = 5 * time.Second

func shutdownApp() {
	_ = shutdownAppWithTimeout(shutdownTimeout)
	if sessionEnding.Load() && postSessionEndQuit != nil {
		postSessionEndQuit()
	}
}

func runBounded(ctx context.Context, fn func()) bool {
	done := make(chan struct{})
	go func() {
		fn()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// shutdownAppWithTimeout stops all background loops, update checks, HTTP
// servers, the processing queue, DB close, and portable cleanup under a single
// bounded deadline. It closes core.DB only when every DB-using subsystem
// drained cleanly; on timeout it logs and leaves core.DB non-nil for process
// exit so no still-running goroutine can panic on a nil DB.
func shutdownAppWithTimeout(timeout time.Duration) bool {
	shuttingDown.Store(true)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		timedOut []string
	)
	record := func(name string, ok bool) {
		if ok {
			return
		}
		mu.Lock()
		timedOut = append(timedOut, name)
		mu.Unlock()
	}

	wg.Add(5)
	go func() {
		defer wg.Done()
		record("updates", runBounded(ctx, updates.stop))
	}()
	go func() {
		defer wg.Done()
		record("desktop loops", stopDesktopLoops(ctx))
	}()
	go func() {
		defer wg.Done()
		record("media server", stopMedia(ctx))
	}()
	go func() {
		defer wg.Done()
		record("agent server", stopAgents(ctx))
	}()
	go func() {
		defer wg.Done()
		record("queue", runBounded(ctx, core.Queue.Stop))
	}()
	wg.Wait()

	closedDB := false
	if len(timedOut) == 0 {
		if runBounded(ctx, core.Close) {
			closedDB = true
		} else {
			record("db close", false)
		}
	}
	if !runBounded(ctx, cleanupPortableHostWebViewDir) {
		record("portable cleanup", false)
	}
	if len(timedOut) > 0 {
		slices.Sort(timedOut)
		log.Printf("shutdown: timed out after %s waiting for %s; leaving process exit to OS", timeout, strings.Join(timedOut, ", "))
	}
	return closedDB
}

// File associations and deep links are desktop launches. Everything else
// with an argument belongs to the CLI, including a misspelled command.
func cliLaunch(args []string) bool {
	if len(args) == 0 {
		return false
	}
	arg := args[0]
	if _, ok := cliCommands[arg]; ok {
		return true
	}
	lower := strings.ToLower(arg)
	for _, prefix := range []string{"actaviva:", "jide:", "file:", "-psn_", "-nsdocumentrevisionsdebugmode", "-applelanguages", "-applelocale"} {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return !core.MediaExts[filepath.Ext(lower)] || strings.HasPrefix(arg, "-")
}

func main() {
	extendPath()
	cli := cliLaunch(os.Args[1:])
	initPortable(cli)
	var previous string
	if os.Getenv("MYGO_GENERATE") == "" {
		previous = appFolders(!cli)
	}
	followLanguage(previous)
	if cli && os.Getenv("MYGO_GENERATE") == "" {
		os.Exit(runCLI(os.Args[1:]))
	}
	mygo.Bind(Library{})
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if os.Getenv("MYGO_GENERATE") == "" {
		mygo.Theme.SetSource(appearanceSource(core.LoadSettings().Appearance))
	}
	appMenu = buildMenu()
	mygo.App.SetMenu(appMenu)
	mygo.App.OnWindowCreated(watchPage)
	mygo.App.OnOpenURL(func(raw string) { mygo.App.WhenReady(func() { openDeepLink(raw) }) })
	mygo.App.OnOpenFile(openFile)
	mygo.App.OnSecondInstance(func(args []string, workingDir string) { openMainWindow() })
	mygo.App.OnNotificationClick(func(id string) {
		if strings.HasPrefix(id, "rec/") {
			mygo.App.WhenReady(func() { navigate("#/r/" + strings.TrimPrefix(id, "rec/")) })
		}
	})
	// Only macOS has a persistent Dock entry and application menu.
	// Elsewhere let the last close invoke the normal shutdown hooks.
	if runtime.GOOS == "darwin" {
		mygo.App.OnWindowAllClosed(func() {})
	}
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openMainWindow()
		}
	})
	mygo.App.OnBeforeQuit(holdQuit)
	mygo.App.OnQuit(shutdownApp)
	mygo.App.WhenReady(func() {
		setupLogging()
		if !checkRuntimeReady() {
			mygo.App.Quit()
			return
		}
		if err := core.Open(); err != nil {
			mygo.Dialog.Error(tr("无法打开录音库"), err.Error())
			mygo.App.Quit()
			return
		}
		if err := core.SettingsError(); err != nil {
			mygo.Dialog.Error(tr("设置"), err.Error())
		}
		startMedia()
		startSpeech()
		fresh := core.FreshLibrary()
		firstRun()
		keepLanguage(fresh)
		updates.start()
		core.OnChange = recordingChanged
		core.OnLibraryChange = func() { recordingChanged("") }
		core.OnReady = notifyReady
		core.OnVoiceJob = func(j core.VoiceJob) {
			_ = VoiceJobChanged.Broadcast(j)
			if !j.Running {
				peopleChanged()
			}
		}
		serveMedia()
		serveAgents()
		if err := core.Queue.Start(); err != nil {
			log.Printf("queue: %v", err)
		} else {
			processing = true
		}
		startDesktopLoops(processing)
		updateBadge()
		openMainWindow()
		opened.Lock()
		opened.ready = true
		files := opened.files
		opened.files = nil
		opened.Unlock()
		for _, f := range files {
			openFile(f)
		}
	})
	if err := mygo.App.Run(); err != nil {
		reportRunError(err)
	}
}

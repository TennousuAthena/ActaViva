// ActaViva is a library of recordings on this Mac: it transcribes them, tells the
// voices apart, writes notes that cite what was said, and finds and answers
// from them. The same program is a command line and an MCP server for agents.
package main

import (
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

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
	log.SetOutput(io.MultiWriter(os.Stderr, f))
}

// appFolders keeps what MyGo remembers for the app, such as the window's
// place, apart from the library, whose folder has the app's name; what
// builds named 记得 kept (until 2026-12-27) comes along, and their logs, as
// the app opens; the command line leaves them, which such a build may be using.
func appFolders(opening bool) {
	config, err := os.UserConfigDir()
	if err != nil {
		return
	}
	move := func(old, now string) {
		if !opening {
			return
		}
		_ = os.Remove(now) // an empty one, which the command line made
		if _, err := os.Stat(now); errors.Is(err, fs.ErrNotExist) {
			_ = os.Rename(old, now)
		}
	}
	state := filepath.Join(config, "dev.actaviva.app")
	move(filepath.Join(config, "记得"), state) // i18n:off
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "darwin" {
		move(filepath.Join(home, "Library/Logs/记得"), filepath.Join(home, "Library/Logs/ActaViva")) // i18n:off
	}
	if os.MkdirAll(state, 0o755) == nil {
		mygo.App.SetPath(mygo.PathUserData, state)
	}
}

// followLanguage has texts said in the language the app shows: the user's,
// as far as the app has it, or the one picked in the settings. The page
// loads again by itself (src/i18n.ts); the menus are made again here.
func followLanguage() {
	// MyGo falls back to the first tag when no system language matches.
	mygo.App.SetLanguages(i18n.En, i18n.Hans, i18n.Hant)
	i18n.Set(mygo.App.Locale())
	languagePicked.Store(mygo.App.ChosenLocale() != "")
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
	if os.Getenv("MYGO_GENERATE") == "" {
		appFolders(!cli)
	}
	followLanguage()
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
	mygo.App.OnQuit(func() {
		updates.stop()
		stopAgents()
		core.Queue.Stop()
		core.Close()
	})
	mygo.App.WhenReady(func() {
		setupLogging()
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
		go flushChanges()
		go watchTouched()
		go recoverLive()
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
		log.Fatal(err)
	}
}

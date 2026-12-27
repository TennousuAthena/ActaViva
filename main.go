// 记得 is a library of recordings on this Mac: it transcribes them, tells the
// voices apart, writes notes that cite what was said, and finds and answers
// from them. The same program is a command line and an MCP server for agents.
package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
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
			mygo.Dialog.Error("导入失败", err.Error())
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

func main() {
	extendPath()
	if len(os.Args) > 1 && os.Getenv("MYGO_GENERATE") == "" {
		if handled, code := runCLI(os.Args[1:]); handled {
			os.Exit(code)
		}
	}
	mygo.Bind(Library{})
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	// DESIGN.md's colors are for the light appearance; keep it in dark mode too.
	mygo.Theme.SetSource(mygo.ThemeLight)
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
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openMainWindow()
		}
	})
	mygo.App.OnBeforeQuit(holdQuit)
	mygo.App.OnQuit(func() {
		stopAgents()
		core.Queue.Stop()
		core.Close()
	})
	mygo.App.WhenReady(func() {
		setupLogging()
		if err := core.Open(); err != nil {
			mygo.Dialog.Error("无法打开录音库", err.Error())
			mygo.App.Quit()
			return
		}
		startMedia()
		startSpeech()
		firstRun()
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

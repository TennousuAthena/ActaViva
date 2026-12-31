//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

const (
	portableMarker = "ActaViva.portable"
	msiMarker      = ".msi-managed"
)

var (
	portableDir         string
	portableHostWebView hostWebViewSnapshot
)

func isPortable() bool { return portableDir != "" }

func cleanupPortableHostWebViewDir() {
	if !isPortable() {
		return
	}
	portableHostWebView.cleanup()
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Dir(exe)
}

func hasMarkerFile(dir, name string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, name))
	return err == nil && !info.IsDir()
}

func isMSIManaged() bool { return hasMarkerFile(exeDir(), msiMarker) }

func probeWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_, werr := f.Write([]byte("ok"))
	cerr := f.Close()
	rerr := os.Remove(name)
	if werr != nil {
		return werr
	}
	if cerr != nil {
		return cerr
	}
	return rerr
}

func initPortable(cli bool) {
	if os.Getenv("MYGO_GENERATE") != "" {
		return
	}
	dir := exeDir()
	if !hasMarkerFile(dir, portableMarker) {
		return
	}
	dataDir := filepath.Join(dir, "data")
	if err := probeWritableDir(dataDir); err != nil {
		// Resolve UI language from system before showing the read-only error.
		mygo.App.SetLanguages(i18n.En, i18n.Hans, i18n.Hant)
		i18n.Set(mygo.App.Locale())
		title := tr("无法写入数据目录")
		msg := tr("绿色版需要在程序旁的 data 文件夹保存数据。当前位置为只读，请将整个文件夹移动到可写位置后再打开。")
		fmt.Fprintf(os.Stderr, "%s: %s (%v)\n", title, msg, err)
		if !cli {
			showNativeWin32Error(title, msg)
		}
		os.Exit(1)
	}
	portableDir = dir
	if !cli {
		portableHostWebView.capture(os.Getenv("LOCALAPPDATA"))
	}
	configurePortablePaths(dataDir)
}

func configurePortablePaths(dataDir string) {
	core.DisableLegacyMove()
	if os.Getenv("ACTAVIVA_HOME") == "" {
		core.Home = filepath.Join(dataDir, "library")
	}
	if os.Getenv("ACTAVIVA_VOICEPRINTS") == "" {
		core.VoiceprintDir = filepath.Join(core.Home, "voiceprints")
	}
	core.Secrets = core.NewDPAPISecretStore(filepath.Join(core.Home, "secrets"))
	stateDir := filepath.Join(dataDir, "state")
	logsDir := filepath.Join(dataDir, "logs")
	webviewDir := filepath.Join(dataDir, "webview2")
	_ = os.MkdirAll(core.Home, 0o755)
	_ = os.MkdirAll(stateDir, 0o700)
	_ = os.MkdirAll(logsDir, 0o755)
	_ = os.MkdirAll(webviewDir, 0o700)
	mygo.App.SetPath(mygo.PathUserData, stateDir)
	mygo.App.SetPath(mygo.PathLogs, logsDir)
	_ = os.Setenv("WEBVIEW2_USER_DATA_FOLDER", webviewDir)
}

var (
	user32DLL           = windows.NewLazySystemDLL("user32.dll")
	procMessageBoxW     = user32DLL.NewProc("MessageBoxW")
	procPostQuitMessage = user32DLL.NewProc("PostQuitMessage")
)

// finishSessionEndingExit posts WM_QUIT to the main UI thread when Windows
// closes the app via WM_ENDSESSION (including MSI Restart Manager with
// ENDSESSION_CLOSEAPP). MyGo's Windows wmEndSession handler runs Terminating()
// (endSession/finish/Exiting) without calling PostQuitMessage(0), which leaves
// Backend.Run()'s GetMessageW loop blocked after every window is destroyed.
func finishSessionEndingExit() {
	_, _, _ = procPostQuitMessage.Call(0)
}

func showNativeWin32Error(title, msg string) {
	const (
		mbOK        = 0x00000000
		mbIconError = 0x00000010
	)
	t, err1 := windows.UTF16PtrFromString(title)
	m, err2 := windows.UTF16PtrFromString(msg)
	if err1 != nil || err2 != nil {
		return
	}
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbOK|mbIconError)
}

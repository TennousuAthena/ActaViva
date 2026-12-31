package main

import (
	"os"
	"path/filepath"
	"sync"
)

// hostWebViewSnapshot remembers whether MyGo's default WebView2 cache folder
// under %LOCALAPPDATA%\ActaViva\WebView2 already existed before portable mode
// launched. MyGo unconditionally MkdirAlls that folder even when
// WEBVIEW2_USER_DATA_FOLDER redirects WebView2 into the portable data folder.
type hostWebViewSnapshot struct {
	mu             sync.Mutex
	appDir         string
	webviewDir     string
	appExisted     bool
	webviewExisted bool
	armed          bool
}

func pathExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func (s *hostWebViewSnapshot) capture(localAppData string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if localAppData == "" {
		s.armed = false
		return
	}
	s.appDir = filepath.Join(localAppData, "ActaViva")
	s.webviewDir = filepath.Join(s.appDir, "WebView2")
	s.appExisted = pathExists(s.appDir)
	s.webviewExisted = pathExists(s.webviewDir)
	s.armed = true
}

// cleanup removes only directories that did not exist before launch AND are
// still completely empty. Pre-existing or non-empty directories are never touched.
func (s *hostWebViewSnapshot) cleanup() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.armed {
		return
	}
	if !s.webviewExisted && isEmptyDir(s.webviewDir) {
		_ = os.Remove(s.webviewDir)
	}
	if !s.appExisted && isEmptyDir(s.appDir) {
		_ = os.Remove(s.appDir)
	}
}

func isEmptyDir(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(dir)
	return err == nil && len(entries) == 0
}

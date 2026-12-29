//go:build !windows

package main

import (
	"path/filepath"
	"runtime"
)

func migrateLogin(config string) {
	// Preserve the desktop's Hidden and GNOME enable flags. macOS owns its
	// per-app login permission and requires the user to choose again.
	if runtime.GOOS == "linux" {
		dir := filepath.Join(config, "autostart")
		moveMissing(filepath.Join(dir, previousID+".desktop"), filepath.Join(dir, desktopID+".desktop"))
	}
}

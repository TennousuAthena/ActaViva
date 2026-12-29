package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// MyGo stores both the command and Task Manager's enable/disable decision
// under the app ID. Never enable a disabled entry during migration.
func migrateLogin(_ string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	const base = "Software\\Microsoft\\Windows\\CurrentVersion\\"
	const access = registry.QUERY_VALUE | registry.SET_VALUE
	run, err := registry.OpenKey(registry.CURRENT_USER, base+"Run", access)
	if err != nil {
		return
	}
	defer run.Close()
	cmd, _, err := run.GetStringValue(previousID)
	if err != nil || !strings.EqualFold(cmd, "\""+exe+"\" --mygo-opened-at-login") {
		return
	}
	current, _, err := run.GetStringValue(desktopID)
	if err == nil && strings.EqualFold(current, cmd) {
		_ = run.DeleteValue(previousID)
		return
	}
	if !errors.Is(err, registry.ErrNotExist) {
		return
	}
	state, err := registry.OpenKey(registry.CURRENT_USER, base+"Explorer\\StartupApproved\\Run", access)
	if err == nil {
		defer state.Close()
		if _, _, err := state.GetBinaryValue(desktopID); errors.Is(err, registry.ErrNotExist) {
			value, _, err := state.GetBinaryValue(previousID)
			if err == nil {
				if state.SetBinaryValue(desktopID, value) != nil {
					return
				}
			} else if !errors.Is(err, registry.ErrNotExist) {
				return
			}
		} else if err != nil {
			return
		}
	} else if !errors.Is(err, registry.ErrNotExist) {
		return
	}
	if run.SetStringValue(desktopID, cmd) == nil && run.DeleteValue(previousID) == nil && state != 0 {
		_ = state.DeleteValue(previousID)
	}
}

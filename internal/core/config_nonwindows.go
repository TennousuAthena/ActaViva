//go:build !windows

package core

import "os/exec"

func hideWindow(*exec.Cmd) {}

func restrictSettings(string) error { return nil }

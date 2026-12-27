//go:build !windows

package core

func restrictSettings(string) error { return nil }

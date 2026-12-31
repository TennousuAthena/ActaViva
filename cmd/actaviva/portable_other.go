//go:build !windows

package main

func isPortable() bool               { return false }
func isMSIManaged() bool             { return false }
func initPortable(bool)              {}
func cleanupPortableHostWebViewDir() {}
func finishSessionEndingExit()       {}

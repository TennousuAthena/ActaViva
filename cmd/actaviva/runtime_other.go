//go:build !linux && !windows

package main

import "log"

func checkRuntimeReady() bool { return true }

func reportRunError(err error) { log.Fatal(err) }

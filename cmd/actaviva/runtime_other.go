//go:build !linux

package main

import "log"

func checkRuntimeReady() bool { return true }

func reportRunError(err error) { log.Fatal(err) }

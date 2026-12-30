//go:build harmony && harmony_test

package main

import "actaviva/internal/core"

func init() {
	// Test-only HAPs redirect TinyASR pack downloads to the loopback fixture.
	core.WaveLoopbackOnly = true
}

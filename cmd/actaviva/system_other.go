//go:build !linux && !darwin && !windows

package main

import "actaviva/internal/core"

func platformSpeech() core.SystemRecognizer { return nil }

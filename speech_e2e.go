//go:build e2e

package main

import (
	"errors"
	"os"

	"actaviva/modules/speech"
)

// An automation build started with ACTAVIVA_NO_SPEECH=1 has no speech
// engine, as a Mac off macOS 15 on Apple silicon, or Windows and Linux.
func init() {
	if os.Getenv("ACTAVIVA_NO_SPEECH") != "" {
		newEngine = func() (speech.Engine, error) { return nil, errors.ErrUnsupported }
	}
}

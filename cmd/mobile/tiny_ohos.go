//go:build mobile && linux && ohos

package main

import (
	"actaviva/internal/core"
	"actaviva/modules/tinyasr"
)

func init() {
	if tinyasr.Available() {
		core.NewTiny = func(vad, lid []byte) (core.TinyRuntime, error) { return tinyasr.New(vad, lid) }
	}
}

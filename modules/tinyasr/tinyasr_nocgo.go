//go:build (ios || (linux && ohos)) && !cgo

package tinyasr

func Available() bool { return false }

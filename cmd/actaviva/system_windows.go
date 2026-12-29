package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"actaviva/internal/core"
	"golang.org/x/sys/windows"
)

// Windows PowerShell ships with the .NET Framework's local SAPI adapter.
// No profile, downloaded runtime, cloud dictation, or default microphone.
//
//go:embed system_windows.ps1
var windowsRecognition string

type windowsSpeech struct{ shell string }

func platformSpeech() core.SystemRecognizer {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil
	}
	return windowsSpeech{filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe")}
}

type windowsResult struct {
	Status   string
	Segments []core.Segment
}

func (s windowsSpeech) run(ctx context.Context, wav, locale string) (windowsResult, error) {
	// Never interpolate a file name or a language into PowerShell source.
	cmd := exec.CommandContext(ctx, s.shell, "-NoLogo", "-NonInteractive", "-NoProfile", "-Command", windowsRecognition)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "ACTAVIVA_SPEECH_LOCALE="+locale, "ACTAVIVA_SPEECH_FILE="+wav)
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return windowsResult{}, ctx.Err()
	}
	if err != nil {
		return windowsResult{}, err
	}
	var reply windowsResult
	err = json.Unmarshal(raw, &reply)
	return reply, err
}

func (s windowsSpeech) Status(ctx context.Context, locale string, prepare bool) (string, error) {
	result, err := s.run(ctx, "", locale)
	return result.Status, err
}

func (s windowsSpeech) Recognize(ctx context.Context, audio core.SystemAudio, locale string, progress func(float64)) ([]core.Segment, error) {
	result, err := s.run(ctx, audio.Path, locale)
	if err != nil {
		return nil, err
	}
	if result.Status != "ready" {
		return nil, errors.ErrUnsupported
	}
	return result.Segments, nil
}

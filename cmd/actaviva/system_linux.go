package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"actaviva/internal/core"
)

// Linux has no standard dictation API. Only use the distribution's local
// PocketSphinx binary and matching data, never a program found via PATH.
type linuxSpeech struct{}

func platformSpeech() core.SystemRecognizer { return linuxSpeech{} }

const (
	sphinx       = "/usr/bin/pocketsphinx_continuous"
	englishModel = "/usr/share/pocketsphinx/model/en-us/"
)

func (linuxSpeech) Status(ctx context.Context, locale string, prepare bool) (string, error) {
	if locale == "" {
		locale = os.Getenv("LANG")
		if locale == "" || locale == "C" || strings.HasPrefix(locale, "C.") {
			locale = "en-US"
		}
	}
	if !strings.HasPrefix(strings.ToLower(locale), "en") {
		return "english", nil
	}
	for _, p := range []string{sphinx, englishModel + "en-us/mdef", englishModel + "en-us.lm.bin", englishModel + "cmudict-en-us.dict"} {
		if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() || (p == sphinx && info.Mode()&0111 == 0) {
			return "pocketsphinx", nil
		}
	}
	return "ready", nil
}

func (s linuxSpeech) Recognize(ctx context.Context, audio core.SystemAudio, locale string, progress func(float64)) ([]core.Segment, error) {
	if state, _ := s.Status(ctx, locale, false); state != "ready" {
		return nil, errors.ErrUnsupported
	}
	// Some versions assume a 44-byte WAV header. Pipe only the samples so
	// a LIST chunk, extra metadata or a non-ASCII file name is harmless.
	cmd := exec.CommandContext(ctx, sphinx, "-infile", "/dev/stdin", "-time", "yes", "-logfn", "/dev/null",
		"-hmm", englishModel+"en-us", "-lm", englishModel+"en-us.lm.bin", "-dict", englishModel+"cmudict-en-us.dict")
	cmd.Env = []string{"LC_ALL=C"}
	cmd.Stdin = audio.PCM
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	parts, err := sphinxPhrases(out, audio.Seconds, progress)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	if wait := cmd.Wait(); err == nil {
		err = wait
	}
	return parts, err
}

// Each hypothesis is followed by word timings. Keep the readable sentence
// and the first/last word times, skipping silence and pronunciation suffixes.
func sphinxPhrases(r io.Reader, duration float64, progress func(float64)) ([]core.Segment, error) {
	scan := bufio.NewScanner(r)
	scan.Buffer(nil, 1024*1024)
	var parts []core.Segment
	var current core.Segment
	flush := func() {
		if current.Text != "" && current.End > current.Start {
			parts = append(parts, current)
			if progress != nil && duration > 0 {
				progress(current.End / duration)
			}
		}
		current = core.Segment{}
	}
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 4 {
			start, e1 := strconv.ParseFloat(fields[1], 64)
			end, e2 := strconv.ParseFloat(fields[2], 64)
			if e1 == nil && e2 == nil {
				if strings.HasPrefix(fields[0], "<") || strings.HasPrefix(fields[0], "[") {
					continue
				}
				if current.End == 0 {
					current.Start = start
				}
				current.End = end
				continue
			}
		}
		flush()
		current.Text = line
	}
	flush()
	return parts, scan.Err()
}

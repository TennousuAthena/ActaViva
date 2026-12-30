package core

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"actaviva/internal/i18n"
)

// WaveCodec is optional. Unlike Media it never handles live capture or
// changes how a picked document is committed. Android supplies it for
// verified AAC archives, replaying and re-transcribing those archives.
var WaveCodec MediaEngine

func archivePending(r *Recording) bool {
	return WaveQueue && WaveCodec != nil && !r.IsSilentSample() && r.AudioFile == "audio.wav" && r.Stages["transcribe"] == "done" && ASRGapNotice(r.ID) == ""
}

func archiveWave(ctx context.Context, r *Recording) error {
	dir := RecDir(r.ID)
	wav := filepath.Join(dir, "audio.wav")
	dst := filepath.Join(dir, "audio.m4a")
	tmp := filepath.Join(dir, "archive.tmp.m4a")
	defer os.Remove(tmp)
	// A conversion is repeatable. Stop the codec promptly when its grant
	// ends and let the next job retry from the intact original.
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	managed := waveManaged
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-run.Done():
				return
			case <-ticker.C:
				if managed {
					if grant, _ := waveGrants.Load(r.ID); grant != "archive" {
						cancel()
						return
					}
				}
			}
		}
	}()
	err := WaveCodec.M4A(run, []string{wav}, tmp, 48)
	if run.Err() != nil {
		return errJobPaused
	}
	if err != nil {
		return err
	}
	if info, e := os.Stat(tmp); e != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return i18n.Error("无法读取此音频")
	}
	// The host checks every decoded frame and bounds the difference to
	// the original sample count before it acknowledges the conversion.
	hash, err := fileHash(tmp)
	if err != nil {
		return err
	}
	if err = os.Rename(tmp, dst); err != nil {
		return err
	}
	if after, e := fileHash(dst); e != nil || after != hash {
		return i18n.Error("无法读取此音频")
	}
	if err = UpdateRec(r.ID, F{"audio_file": "audio.m4a", "audio_hash": hash, "source_path": ""}); err != nil {
		return err
	}
	return os.Remove(wav)
}

// Decode only from a hash-checked archive. The temporary file is private
// to this caller and must not survive a failed decode.
func ArchivedWave(ctx context.Context, r *Recording, seconds float64) (string, error) {
	if WaveCodec == nil || r.AudioFile != "audio.m4a" || r.AudioHash == "" {
		return "", os.ErrInvalid
	}
	src := filepath.Join(RecDir(r.ID), "audio.m4a")
	if hash, e := fileHash(src); e != nil || hash != r.AudioHash {
		return "", i18n.Error("无法读取此音频")
	}
	dir := workDir(r.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, "audio16k.wav")
	if seconds > 0 {
		target = filepath.Join(dir, "sample.wav")
	}
	if err := WaveCodec.WAV(ctx, src, target, 16000, 0, seconds); err != nil || !usableWAV(target) {
		_ = os.Remove(target)
		return "", i18n.Error("无法读取此音频")
	}
	return target, nil
}

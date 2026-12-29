//go:build harmony

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"actaviva/internal/core"
)

type archiveResult struct {
	Status  string             `json:"status"`
	Skipped []core.LibrarySkip `json:"skipped,omitempty"`
}

func archiveStatus(err error) string {
	switch {
	case err == nil:
		return "done"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, syscall.ENOSPC):
		return "space"
	case errors.Is(err, core.ErrArchiveChanged):
		return "changed"
	case errors.Is(err, core.ErrArchiveDatabase):
		return "database"
	case errors.Is(err, core.ErrArchiveWrite):
		return "write"
	default:
		return "failed"
	}
}

// The native bridge duplicates only the picker file as fd 3. Requests have
// separate processes, so keep cancellation and progress scoped to this job.
func exportLibrary(r request) (archiveResult, error) {
	out := os.NewFile(3, "library export")
	if out == nil {
		return archiveResult{}, os.ErrInvalid
	}
	defer out.Close()
	if _, err := strconv.ParseUint(r.ID, 10, 64); err != nil {
		return archiveResult{}, err
	}
	marker := filepath.Join(core.Home, ".export-"+r.ID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var next time.Time
	skipped, err := core.ExportLibraryReport(ctx, out, core.LibraryPreferences{Language: r.Value, Appearance: r.Index}, func(done, total int64) {
		if done != total && time.Now().Before(next) {
			return
		}
		next = time.Now().Add(200 * time.Millisecond)
		if _, e := os.Stat(marker + ".cancel"); e == nil {
			cancel()
			return
		}
		if total > 0 {
			_ = os.WriteFile(marker, []byte(strconv.Itoa(int(99*float64(done)/float64(total)))), 0600)
		}
	})
	if err == nil {
		if e := out.Sync(); e != nil {
			err = errors.Join(core.ErrArchiveWrite, e)
		}
	}
	return archiveResult{Status: archiveStatus(err), Skipped: skipped}, nil
}

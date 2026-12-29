//go:build harmony

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"actaviva/internal/core"
)

// The native bridge duplicates only the picker file as fd 3. Requests have
// separate processes, so keep cancellation and progress scoped to this job.
func exportLibrary(r request) (bool, error) {
	out := os.NewFile(3, "library export")
	if out == nil {
		return false, os.ErrInvalid
	}
	defer out.Close()
	if _, err := strconv.ParseUint(r.ID, 10, 64); err != nil {
		return false, err
	}
	marker := filepath.Join(core.Home, ".export-"+r.ID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var next time.Time
	err := core.ExportLibrary(ctx, out, core.LibraryPreferences{Language: r.Value, Appearance: r.Index}, func(done, total int64) {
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
	if errors.Is(err, context.Canceled) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, out.Sync()
}

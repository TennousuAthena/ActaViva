//go:build harmony || mobile

package mobile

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

type ArchiveResult struct {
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

// ExportLibrary writes only to a handle explicitly provided by the host.
// On HarmonyOS the bridge also signals cancellation through the job marker.
func ExportLibrary(ctx context.Context, r Request, out *os.File) (ArchiveResult, error) {
	if _, err := strconv.ParseUint(r.ID, 10, 64); err != nil {
		return ArchiveResult{}, err
	}
	marker := filepath.Join(core.Home, ".export-"+r.ID)
	ctx, cancel := context.WithCancel(ctx)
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
			r.report(float64(done) / float64(total))
			_ = os.WriteFile(marker, []byte(strconv.Itoa(int(99*float64(done)/float64(total)))), 0600)
		}
	})
	if err == nil {
		if e := out.Sync(); e != nil {
			err = errors.Join(core.ErrArchiveWrite, e)
		}
	}
	return ArchiveResult{Status: archiveStatus(err), Skipped: skipped}, nil
}

// The picker copies a single archive to this private inbox. Never accept
// arbitrary paths or import while the user has an unsaved recording.
func restoreLibrary(ctx context.Context, r Request) (core.LibraryPreferences, error) {
	var empty core.LibraryPreferences
	if !r.Enabled {
		return empty, os.ErrInvalid
	}
	root, err := os.OpenRoot(core.Home)
	if err != nil {
		return empty, err
	}
	defer root.Close()
	const name = "incoming.actaviva"
	st, err := root.Lstat(name)
	if err != nil {
		return empty, err
	}
	if !st.Mode().IsRegular() {
		return empty, os.ErrInvalid
	}
	f, err := root.Open(name)
	if err != nil {
		return empty, err
	}
	defer f.Close()
	prefs, err := core.ImportLibrary(ctx, f, st.Size(), func(done, total int64) {
		if total > 0 {
			r.report(float64(done) / float64(total))
		}
	})
	if err == nil {
		_ = root.Remove(name)
	}
	return prefs, err
}

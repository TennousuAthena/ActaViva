//go:build harmony

package main

import (
	"context"
	"errors"
	"io"
	"syscall"
	"testing"

	"actaviva/internal/core"
)

func TestArchiveStatus(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status string
	}{
		{nil, "done"}, {context.Canceled, "cancelled"},
		{errors.Join(core.ErrArchiveWrite, syscall.ENOSPC), "space"},
		{core.ErrArchiveChanged, "changed"},
		{core.ErrArchiveDatabase, "database"},
		{errors.Join(core.ErrArchiveWrite, io.ErrShortWrite), "write"},
		{io.EOF, "failed"},
	} {
		if got := archiveStatus(tc.err); got != tc.status {
			t.Errorf("%v gave %s, want %s", tc.err, got, tc.status)
		}
	}
}

//go:build harmony || mobile

package mobile

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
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

func TestRestoreFromPrivateInbox(t *testing.T) {
	a := launch(t, t.TempDir(), &app{mediaOnly: true})
	raw, err := os.ReadFile("../core/testdata/library-0.9.0.actaviva")
	if err != nil {
		t.Fatal(err)
	}
	incoming := filepath.Join(core.Home, "incoming.actaviva")
	if err = os.WriteFile(incoming, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a.reject("restoreLibrary", nil)
	var dir string
	a.call("start", core.F{"mic": true}, &dir)
	a.reject("restoreLibrary", core.F{"enabled": true})
	if core.GetRec("synthetic") != nil {
		t.Fatal("restored during capture")
	}
	a.reject("finish", core.F{"value": dir}) // no samples
	var prefs core.LibraryPreferences
	a.call("restoreLibrary", core.F{"enabled": true}, &prefs)
	if prefs.Language != "zh-Hans" || prefs.Appearance != 1 || len(core.GetLines("synthetic")) != 1 || core.GetRec("missing") == nil {
		t.Fatal("incomplete restore")
	}
	if _, err = os.Stat(incoming); !os.IsNotExist(err) {
		t.Fatal("archive not removed after commit")
	}
	a.reject("restoreLibrary", core.F{"enabled": true})
}

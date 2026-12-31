//go:build linux

package main

import (
	"errors"
	"strings"
	"testing"

	"actaviva/internal/i18n"
)

func TestFormatLinuxRunError(t *testing.T) {
	prev := i18n.Lang()
	t.Cleanup(func() { i18n.Set(prev) })
	i18n.Set(i18n.En)

	title, msg := formatLinuxRunError(errors.New("dlopen libgtk-4.so.1: cannot open shared object file"))
	if title != "Missing libraries" {
		t.Fatalf("title = %q, want Missing libraries", title)
	}
	if !strings.Contains(msg, "libgtk-4-1") || !strings.Contains(msg, "gtk4") {
		t.Fatalf("msg = %q, want distro package hints", msg)
	}

	title, msg = formatLinuxRunError(errors.New("GTK 4.12.0 is too old: MyGo needs GTK 4.14 or later"))
	if title != "Missing libraries" || !strings.Contains(msg, "GTK 4.14") {
		t.Fatalf("unexpected old GTK message: %q / %q", title, msg)
	}

	title, msg = formatLinuxRunError(errors.New("cannot open display"))
	if title != "Cannot open window" || msg != "cannot open display" {
		t.Fatalf("unexpected generic error: %q / %q", title, msg)
	}
}

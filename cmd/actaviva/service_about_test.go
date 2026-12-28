package main

import (
	"errors"
	"os"
	"testing"
)

func TestOpenProjectRejectsURLs(t *testing.T) {
	for _, page := range []string{"", "https://example.com", "file:///", "latest/other"} {
		if err := (Library{}).OpenProject(page); !errors.Is(err, os.ErrInvalid) {
			t.Errorf("accepted %q", page)
		}
	}
}

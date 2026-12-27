package main

import (
	"os"
	"testing"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

func TestAppearanceSource(t *testing.T) {
	for saved, want := range map[string]mygo.ThemeSource{
		"":       mygo.ThemeSystem, // before the appearance setting existed
		"system": mygo.ThemeSystem,
		"light":  mygo.ThemeLight,
		"dark":   mygo.ThemeDark,
		"other":  mygo.ThemeSystem,
	} {
		if got := appearanceSource(saved); got != want {
			t.Errorf("appearanceSource(%q) = %q, want %q", saved, got, want)
		}
	}
}

func TestAppearanceRejected(t *testing.T) {
	isolatedHome(t)
	app := Library{}
	before := mygo.Theme.Source()
	for _, value := range []string{"", "other"} {
		if err := app.SetAppearance(value); err == nil {
			t.Errorf("accepted unsupported appearance %q", value)
		}
	}
	// Make saving fail even with access to the parent directory.
	if err := os.Mkdir(core.SettingsPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := app.SetAppearance("dark"); err == nil {
		t.Error("discarded the settings write failure")
	}
	if mygo.Theme.Source() != before {
		t.Error("a rejected change altered the window appearance")
	}
}

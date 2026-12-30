package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreviousLanguage(t *testing.T) {
	state := t.TempDir()
	plist := filepath.Join(state, "example.plist")
	for _, lang := range []string{"fr", "zh-Hant"} {
		data := "<plist version=\"1.0\"><dict><key>AppleLanguages</key><array><string>" + lang + "</string></array></dict></plist>"
		if err := os.WriteFile(plist, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := previousLanguage(state, plist); (lang == "fr" && got != "") || (lang == "zh-Hant" && got != lang) {
			t.Fatalf("%s became %q", lang, got)
		}
	}
	if err := os.WriteFile(filepath.Join(state, "window-state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if previousLanguage(state, plist) != "" {
		t.Fatal("restored a language after migration")
	}
}

// Like MyGo before App.Run, resolve the choice when SetLocale is called.
type startupLocale struct {
	supported     []string
	chosen, shown string
}

func (a *startupLocale) SetLanguages(tags ...string) { a.supported = tags }
func (a *startupLocale) ChosenLocale() string        { return a.chosen }
func (a *startupLocale) Locale() string              { return a.shown }
func (a *startupLocale) SetLocale(tag string) {
	a.chosen = tag
	for _, lang := range a.supported {
		if tag == lang {
			a.shown = lang
		}
	}
}
func TestFirstLaunchLanguage(t *testing.T) {
	for _, tc := range []struct {
		chosen, previous, want string
		picked                 bool
	}{
		{"", "zh-Hans", "zh-Hans", true}, {"", "zh-Hant", "zh-Hant", true}, {"en", "zh-Hans", "en", true}, {"", "", "en", false},
	} {
		app := &startupLocale{chosen: tc.chosen, shown: "en"}
		if got, picked := initialLanguage(app, tc.previous); got != tc.want || picked != tc.picked {
			t.Fatalf("%+v: %q %v", tc, got, picked)
		}
	}
}

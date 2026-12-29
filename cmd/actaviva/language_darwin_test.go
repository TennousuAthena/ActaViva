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

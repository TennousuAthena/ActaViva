// Package i18n says the app's texts in the language it shows. The code is
// written in Simplified Chinese, and those texts are the keys: zh-Hant.json
// and en.json have each of them in the other languages, for Go here and for
// the page (src/i18n.ts). A text that isn't there shows as it is written;
// scripts/strings.ts says which are missing. A word that means two things
// says which after @@, for the translations only: 关闭@@状态 is Off, 关闭 Close.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
)

// The languages of the app, its own first.
const (
	Hans = "zh-Hans"
	Hant = "zh-Hant"
	En   = "en"
)

// Languages are the languages the app shows, its own first.
func Languages() []string { return []string{Hans, Hant, En} }

//go:embed en.json zh-Hant.json
var files embed.FS

var tables = map[string]map[string]string{}

var now atomic.Value // the language shown

func init() {
	now.Store(Hans)
	for _, lang := range []string{Hant, En} {
		raw, err := files.ReadFile(lang + ".json")
		if err != nil {
			panic(err)
		}
		t := map[string]string{}
		if err := json.Unmarshal(raw, &t); err != nil {
			panic(lang + ".json: " + err.Error())
		}
		tables[lang] = t
	}
}

// Set has texts said in a language of Languages; another is the app's own.
func Set(lang string) {
	if lang != Hant && lang != En {
		lang = Hans
	}
	now.Store(lang)
}

// Lang is the language texts are said in.
func Lang() string { return now.Load().(string) }

// T says a text in the language the app shows. It is a format when there
// are arguments, as fmt.Sprintf's.
func T(text string, a ...any) string { return In(Lang(), text, a...) }

// In says a text in one language.
func In(lang, text string, a ...any) string {
	s := tables[lang][text]
	if s == "" {
		s, _, _ = strings.Cut(text, "@@")
	}
	if len(a) == 0 {
		return s
	}
	return fmt.Sprintf(plural(s, a), a...)
}

// All is a text in every language, the app's own first, for telling
// whatever was kept in one of them.
func All(text string) []string {
	out := []string{}
	for _, l := range Languages() {
		out = append(out, In(l, text))
	}
	return out
}

// Is says whether s is a text in any of the languages.
func Is(s, text string) bool {
	for _, x := range All(text) {
		if s == x {
			return true
		}
	}
	return false
}

// {0|file|files} is the first when argument 0 is 1, else the second.
var plurals = regexp.MustCompile(`\{(\d)\|([^|{}]*)\|([^|{}]*)\}`)

func plural(s string, a []any) string {
	if !strings.Contains(s, "|") {
		return s
	}
	return plurals.ReplaceAllStringFunc(s, func(m string) string {
		p := plurals.FindStringSubmatch(m)
		if n := int(p[1][0] - '0'); n < len(a) && fmt.Sprint(a[n]) == "1" {
			return p[2]
		}
		return p[3]
	})
}

// Text is an error said in the language the app shows when it is read, so
// one made once, as the program starts, follows it.
type Text struct {
	format string
	args   []any
}

func (e *Text) Error() string { return T(e.format, e.args...) }

// Unwrap is the error among the arguments, if any.
func (e *Text) Unwrap() error {
	for _, a := range e.args {
		if err, ok := a.(error); ok {
			return err
		}
	}
	return nil
}

// Error is an error that says a text; %v of an error in it unwraps to it.
func Error(text string, a ...any) error { return &Text{text, a} }

// Is says whether err, or one it wraps, says a text.
func (e *Text) Is(target error) bool {
	t, ok := target.(*Text)
	return ok && (t == e || t.format == e.format && len(t.args) == 0)
}

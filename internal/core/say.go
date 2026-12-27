package core

// Texts for the user, in the language the app shows (internal/i18n).

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"actaviva/internal/i18n"
)

// tr says a text in the language the app shows.
func tr(text string, a ...any) string { return i18n.T(text, a...) }

// labeled is 名称：内容, or Name: content.
func labeled(label, s string) string { return tr("%s：%s", label, s) }

// inBrackets is what follows a text in brackets of the language's.
func inBrackets(s string) string { return tr("（%s）", s) }

// listed joins things as the language does: 甲、乙 or A, B.
func listed(xs []string) string {
	if i18n.Lang() == i18n.En {
		return strings.Join(xs, ", ")
	}
	return strings.Join(xs, "、")
}

// writeIn is the language the AI writes notes and answers in, as prompts
// say it: the one the app shows.
func writeIn() string {
	switch i18n.Lang() {
	case i18n.En:
		return "English"
	case i18n.Hant:
		return "Traditional Chinese (as written in Taiwan)"
	}
	return "Simplified Chinese"
}

// atMost is a length for prompts: so many Chinese characters, or about as
// much in English words.
func atMost(chars int) string {
	if i18n.Lang() == i18n.En {
		return strconv.Itoa(chars/2) + " words"
	}
	return strconv.Itoa(chars) + " Chinese characters"
}

// weekday is 星期五, or Friday.
func weekday(t time.Time) string {
	if i18n.Lang() == i18n.En {
		return t.Weekday().String()
	}
	return "星期" + string([]rune("日一二三四五六")[t.Weekday()]) // i18n:off
}

// unnamed is a voice without a name yet, 说话人3, in any of the languages.
var unnamed = regexp.MustCompile(`^(?:说话人|說話者|Speaker )(\d+)$`) // i18n:off

// voiceLabels are what a voice without a name is called, in each language.
func voiceLabels(speaker int) []string {
	out := []string{}
	for _, l := range i18n.Languages() {
		out = append(out, i18n.In(l, "说话人%d", speaker+1))
	}
	return out
}

// isCalled says whether a voice is called name: its own, or for one without,
// what it shows as in any language.
func isCalled(name string, speaker int, speakers map[string]string, owner string) bool {
	label := SpeakerLabel(speaker, speakers, owner)
	return label == name || unnamed.MatchString(label) && slices.Contains(voiceLabels(speaker), name)
}

// nameLen is how long a name is, in Chinese characters: a letter is half of one.
func nameLen(s string) int {
	n := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || r > 0x2E80 {
			n += 2
		} else {
			n++
		}
	}
	return (n + 1) / 2
}

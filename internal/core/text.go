package core

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	pinyin "github.com/mozillazg/go-pinyin"
	"golang.org/x/text/unicode/norm"
)

var pyArgs = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	return a
}()

var pyCache sync.Map

// runePinyin is the toneless reading of one Han character, or "".
func runePinyin(r rune) string {
	if v, ok := pyCache.Load(r); ok {
		return v.(string)
	}
	p := ""
	if unicode.Is(unicode.Han, r) {
		if ps := pinyin.SinglePinyin(r, pyArgs); len(ps) > 0 {
			p = ps[0]
		}
	}
	pyCache.Store(r, p)
	return p
}

// charKey is what one character adds to a pinyin key.
func charKey(r rune) string {
	if p := runePinyin(r); p != "" {
		return p
	}
	if r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
		return strings.ToLower(string(r))
	}
	return ""
}

// PinyinKey is toneless pinyin with everything but letters and digits
// removed: "Jiahui 说的" -> "jiahuishuode". Homophones share a key, so 家辉 and
// 嘉慧 match each other and the romanised name.
func PinyinKey(text string) string {
	var b strings.Builder
	for _, r := range text {
		b.WriteString(charKey(r))
	}
	return b.String()
}

// Clock formats seconds as mm:ss or h:mm:ss.
func Clock(t float64) string {
	if t < 0 {
		t = 0
	}
	n := int(t)
	h, m, s := n/3600, (n%3600)/60, n%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func ClockPtr(t *float64) string {
	if t == nil {
		return ""
	}
	return Clock(*t)
}

func IsCJK(r rune) bool {
	return (r >= 0x3040 && r <= 0x9FFF) || (r >= 0xAC00 && r <= 0xD7AF) || (r >= 0xF900 && r <= 0xFAFF)
}

// CJKRatio is the share of letters that are Chinese, Japanese or Korean.
func CJKRatio(text string) float64 {
	letters, cjk := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
			if IsCJK(r) {
				cjk++
			}
		}
	}
	if letters == 0 {
		return 1
	}
	return float64(cjk) / float64(letters)
}

func HasCJK(text string) bool {
	for _, r := range text {
		if IsCJK(r) {
			return true
		}
	}
	return false
}

// Norm folds width and case for matching.
func Norm(s string) string {
	return strings.ToLower(strings.TrimSpace(norm.NFKC.String(s)))
}

var unsafeName = regexp.MustCompile(`[/\\:*?"<>|#^\[\]\x00-\x1f]`)
var spaces = regexp.MustCompile(`\s+`)

// SafeFilename is the rule Cicada uses for exported Markdown names.
func SafeFilename(name string) string {
	name = unsafeName.ReplaceAllString(name, " ")
	name = strings.Trim(spaces.ReplaceAllString(name, " "), " .")
	if len(name) > 120 {
		cut := 120
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut]
	}
	return strings.Trim(name, " .")
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// runeSlice is s[a:b] in characters.
func runeSlice(s string, a, b int) string {
	rs := []rune(s)
	if a < 0 {
		a = 0
	}
	if b > len(rs) {
		b = len(rs)
	}
	if a >= b {
		return ""
	}
	return string(rs[a:b])
}

func truncate(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n])
}

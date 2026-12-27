package i18n

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

func say(t *testing.T, lang string) {
	t.Helper()
	Set(lang)
	t.Cleanup(func() { Set(Hans) })
}

func TestLanguages(t *testing.T) {
	for lang, want := range map[string]string{Hans: "已更正 2 行：甲 → 乙。", Hant: "已更正 2 行：甲 → 乙。", En: "Corrected 2 lines: 甲 → 乙."} {
		if got := In(lang, "已更正 %d 行：%s → %s。", 2, "甲", "乙"); got != want {
			t.Errorf("%s: %q", lang, got)
		}
	}
	if got := In(En, "已更正 %d 行：%s → %s。", 1, "a", "b"); got != "Corrected 1 line: a → b." {
		t.Errorf("one: %q", got)
	}
	if got := In(En, "没有这一条"); got != "没有这一条" {
		t.Errorf("not translated: %q", got)
	}
	if a, b := In(Hans, "关闭@@状态"), In(En, "关闭@@状态"); a != "关闭" || b != "Off" || In(En, "关闭") != "Close" {
		t.Errorf("two meanings: %q %q", a, b)
	}
}

func TestSetFallsBack(t *testing.T) {
	say(t, "fr")
	if Lang() != Hans {
		t.Fatal(Lang())
	}
}

// An error made once says its text in the language shown when it is read,
// and is still the same error.
func TestErrorFollowsLanguage(t *testing.T) {
	err := Error("录音不存在")
	wrapped := fmt.Errorf("x: %w", err)
	say(t, En)
	if err.Error() != "Recording not found" {
		t.Fatal(err)
	}
	if !errors.Is(wrapped, err) || !errors.Is(Error("无法打开录音库：%v", fs.ErrNotExist), fs.ErrNotExist) {
		t.Fatal("not the same error")
	}
	if !Is("Speaker", "说话人") || !Is("说话人", "说话人") || Is("Someone", "说话人") {
		t.Fatal("in any language")
	}
}

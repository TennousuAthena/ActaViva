package main

import (
	"strings"
	"testing"
)

func TestSphinxPhrases(t *testing.T) {
	input := "a meeting\n<s> 0.000 0.030 1\na 0.040 0.140 1\nmeeting(2) 0.150 0.570 1\n</s> 0.580 0.900 1\n\nnext\n<sil> 1.000 1.400 1\nnext 1.410 1.690 1\n"
	parts, err := sphinxPhrases(strings.NewReader(input), 2, nil)
	if err != nil || len(parts) != 2 || parts[0].Text != "a meeting" || parts[0].Start != 0.04 || parts[0].End != 0.57 || parts[1].Start != 1.41 || parts[1].End != 1.69 {
		t.Fatal(parts, err)
	}
	if state, _ := platformSpeech().Status(t.Context(), "zh-CN", false); state == "ready" {
		t.Fatal("must not transcribe Chinese through an English model")
	}
}

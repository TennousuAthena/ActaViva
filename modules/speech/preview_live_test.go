package speech

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// The clip is the same synthetic voice used by the settings test.
func TestLivePreview(t *testing.T) {
	if os.Getenv("ACTAVIVA_PREVIEW_LIVE") == "" {
		t.Skip("requires cached speech models on macOS")
	}
	wav, err := os.ReadFile("../../internal/core/asr-test.wav")
	if err != nil {
		t.Fatal(err)
	}
	data := bytes.Index(wav, []byte("data"))
	if data < 0 {
		t.Fatal("no PCM")
	}
	engine, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for run := 0; run < 2; run++ {
		p, err := engine.OpenPreview(ctx, Options{Language: "English"})
		if err != nil {
			t.Fatal(err)
		}
		audio := append(bytes.Clone(wav[data+8:]), make([]byte, 32000)...)
		partial := false
		var text string
		for len(audio) > 0 {
			n := min(3200, len(audio))
			captions, err := p.Feed(ctx, audio[:n])
			if err != nil {
				t.Fatal(err)
			}
			audio = audio[n:]
			for _, c := range captions {
				t.Logf("final=%v, text=%q", c.Final, c.Text)
				if c.Final {
					text += c.Text
				} else if c.Text != "" {
					partial = true
				}
			}
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		if !partial || !strings.Contains(strings.ToLower(text), "test") {
			t.Fatalf("partial %v final %q", partial, text)
		}
	}
}

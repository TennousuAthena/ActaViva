package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestTinyPreviewPacksAndTiming(t *testing.T) {
	gapFixture(t)
	if !LocalPreview(ASRSettings{Provider: "builtin", Model: TinyModel}) {
		t.Fatal("installed pack not offered for preview")
	}
	if _, err := OpenTinyPreview("English"); !TinyMissingPack(err) {
		t.Fatalf("manual selection: %v", err)
	}
	p, err := OpenTinyPreview("auto")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var starts []int
	notices := 0
	feed := func(pcm []byte) {
		// Split at arbitrary sample boundaries, including within a 10 ms frame.
		for len(pcm) > 0 {
			n := min(2398, len(pcm))
			err := p.Feed(t.Context(), pcm[:n], func(text string, start, end int) {
				if !strings.HasPrefix(text, "zh") || end <= start {
					t.Fatalf("caption %s %d–%d", text, start, end)
				}
				starts = append(starts, start)
			}, func(message string) {
				notices++
				if !strings.Contains(message, LanguageName("en")) {
					t.Fatalf("wrong pack: %s", message)
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			pcm = pcm[n:]
		}
	}
	feed(gapPCM(0, 20, 6000, 30, 0, 4))
	if len(starts) != 0 {
		t.Fatal("finalized before pause")
	}
	feed(gapPCM(0, 6, 10000, 30, 0, 10, 10000, 30, 0, 10, 6000, 30, 0, 10))
	if notices != 1 || len(starts) != 2 || starts[0] != 2*tinyRate || starts[1] != 14*tinyRate {
		t.Fatalf("starts %v, notices %d", starts, notices)
	}
	feed(gapPCM(6000, 225, 0, 10))
	if len(starts) < 5 || len(p.pcm) > tinyRate {
		t.Fatalf("continuous speech: %v, buffered %d", starts, len(p.pcm))
	}
	// Trailing voiced audio with less than 450 ms of silence stays buffered
	// during Feed and is emitted by Flush without altering mid-stream clauses.
	before := len(starts)
	feed(gapPCM(6000, 25, 0, 2))
	if len(starts) != before {
		t.Fatalf("expected trailing speech to stay buffered before Flush: %d -> %d", before, len(starts))
	}
	if err := p.Flush(t.Context(), func(text string, start, end int) {
		if !strings.HasPrefix(text, "zh") || end <= start {
			t.Fatalf("flush caption %s %d–%d", text, start, end)
		}
		starts = append(starts, start)
	}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if len(starts) != before+1 || p.voiced || len(p.pcm) != 0 {
		t.Fatalf("Flush did not emit and clear trailing speech: starts=%d voiced=%v pcm=%d", len(starts), p.voiced, len(p.pcm))
	}
	// Flushing an already quiet buffer is a no-op.
	if err := p.Flush(t.Context(), func(string, int, int) { t.Fatal("unexpected caption on empty flush") }, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.Feed(ctx, make([]byte, 3200), nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

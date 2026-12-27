package media

import (
	"context"
	"io"
)

// Dictation uses Apple's on-device recognizers. Only an explicit action in
// Settings may request access or install a language. No microphone is opened.
//
//mygo:native
type Dictation interface {
	Status(ctx context.Context, locale string, prepare bool) (string, error)
	Recognize(ctx context.Context, path, locale string, progress func(float64) error) ([]Phrase, error)
	Listen(ctx context.Context, locale string) (DictationStream, error)
}

// DictationStream consumes the recorder's 16 kHz mono PCM. A tentative
// phrase replaces the previous tentative phrase until it becomes final.
type DictationStream interface {
	io.Closer
	Feed(ctx context.Context, pcm []byte) ([]Phrase, error)
}

type Phrase struct {
	Start, End float64
	Text       string
	Final      bool
}

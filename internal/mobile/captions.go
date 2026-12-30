//go:build harmony || mobile

package mobile

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

type previewSession interface {
	Feed(ctx context.Context, pcm []byte, caption func(string, int, int), warn func(string)) error
	Flush(ctx context.Context, caption func(string, int, int), warn func(string)) error
	Close()
}

// PreviewBatch carries confirmed turns, optional warnings, and the consumed
// sample frame count produced by one incremental TinyPreview pass.
type PreviewBatch struct {
	Turns  []core.Line `json:"turns"`
	Warn   string      `json:"warn,omitempty"`
	Frames int64       `json:"frames"`
}

// Only the reader owns the recognizer. Neither the writer nor FinishLive
// takes this mutex. A cancelled read can finish after capture has stopped.
type captions struct {
	sync.Mutex
	dir       string
	token     uint64
	lastToken uint64
	offset    int64
	baseFrame int64
	model     previewSession
	open      func(string) (previewSession, error)
}

func (c *captions) close() {
	if c.model != nil {
		c.model.Close()
	}
	c.model = nil
	c.dir = ""
	c.token = 0
	c.offset = 0
	c.baseFrame = 0
	if runtime.GOOS == "ios" {
		debug.FreeOSMemory()
	}
}

func (c *captions) stopAll() {
	c.Lock()
	defer c.Unlock()
	c.close()
}

func (c *captions) read(ctx context.Context, dir string, stop bool) (string, error) {
	batch, err := c.readTurns(ctx, dir, "", 0, true, false, stop, false)
	if err != nil {
		return "", err
	}
	var text []string
	for _, t := range batch.Turns {
		text = append(text, t.Text)
	}
	if batch.Warn != "" {
		text = append(text, batch.Warn)
	}
	return strings.Join(text, "\n"), nil
}

func (c *captions) readTurns(ctx context.Context, dir, session string, fromFrame int, mic, system, stop, flush bool) (PreviewBatch, error) {
	c.Lock()
	defer c.Unlock()
	if core.NewTiny == nil {
		return PreviewBatch{}, os.ErrInvalid
	}
	var token uint64
	if session != "" {
		var err error
		token, err = strconv.ParseUint(session, 10, 64)
		if err != nil || token == 0 {
			return PreviewBatch{}, os.ErrInvalid
		}
	}
	collect := func(batch *PreviewBatch) (func(string, int, int), func(string)) {
		return func(text string, start, end int) {
				batch.Turns = append(batch.Turns, core.Line{
					Start:   float64(c.baseFrame+int64(start)) / 16000,
					End:     float64(c.baseFrame+int64(end)) / 16000,
					Speaker: -1,
					Text:    text,
				})
			}, func(w string) {
				batch.Warn = w
			}
	}
	if stop {
		match := false
		if token > 0 {
			match = c.token == token
		} else {
			match = dir == "" || dir == c.dir
		}
		if !match {
			return PreviewBatch{}, nil
		}
		defer c.close()
		if c.model == nil || c.dir == "" || dir == "" || ctx.Err() != nil {
			return PreviewBatch{}, nil
		}
		if !mic && !system {
			mic = true
		}
		batch := PreviewBatch{Frames: c.offset / 2}
		onCaption, onWarn := collect(&batch)
		if buf, err := readLivePCM(c.dir, c.offset, mic, system); err == nil && len(buf) > 0 {
			c.offset += int64(len(buf))
			batch.Frames = c.offset / 2
			if err := c.model.Feed(ctx, buf, onCaption, onWarn); err != nil {
				return PreviewBatch{}, err
			}
		}
		if err := c.model.Flush(ctx, onCaption, onWarn); err != nil {
			return PreviewBatch{}, err
		}
		return batch, nil
	}
	if dir == "" {
		return PreviewBatch{}, os.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return PreviewBatch{}, err
	}
	if token > 0 && token < c.lastToken {
		return PreviewBatch{}, context.Canceled
	}
	if dir != c.dir || (token > 0 && token != c.token) {
		if !slices.Contains(core.PendingLive(""), dir) {
			return PreviewBatch{}, os.ErrInvalid
		}
		c.close()
		s := core.LoadSettings()
		if !core.TinySelected(s.ASR) {
			return PreviewBatch{}, os.ErrInvalid
		}
		openFn := c.open
		if openFn == nil {
			openFn = func(lang string) (previewSession, error) { return core.OpenTinyPreview(lang) }
		}
		model, err := openFn(s.Language)
		if err != nil {
			return PreviewBatch{}, err
		}
		start := int64(max(0, fromFrame))
		c.model, c.dir, c.token, c.baseFrame, c.offset = model, dir, token, start, start*2
		if token > c.lastToken {
			c.lastToken = token
		}
	}
	if !mic && !system {
		mic = true
	}
	buf, err := readLivePCM(dir, c.offset, mic, system)
	if err != nil {
		c.close()
		return PreviewBatch{}, err
	}
	batch := PreviewBatch{Frames: c.offset / 2}
	onCaption, onWarn := collect(&batch)
	if len(buf) > 0 {
		c.offset += int64(len(buf))
		batch.Frames = c.offset / 2
		if err := c.model.Feed(ctx, buf, onCaption, onWarn); err != nil {
			c.close()
			return PreviewBatch{}, err
		}
	}
	if flush {
		if err := c.model.Flush(ctx, onCaption, onWarn); err != nil {
			c.close()
			return PreviewBatch{}, err
		}
	}
	return batch, nil
}

// readLivePCM reads new 16 kHz mono PCM16 bytes starting at offset from the
// active track(s), mixing mic and system on the fly without blocking capture.
func readLivePCM(dir string, offset int64, mic, system bool) ([]byte, error) {
	var names []string
	if mic {
		names = append(names, "mic.pcm")
	}
	if system {
		names = append(names, "system.pcm")
	}
	type track struct {
		f    *os.File
		size int64
	}
	var open []track
	defer func() {
		for _, t := range open {
			_ = t.f.Close()
		}
	}()
	for _, name := range names {
		f, err := os.Open(filepath.Join(dir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		open = append(open, track{f: f, size: st.Size()})
	}
	if len(open) == 0 {
		return nil, nil
	}
	avail := open[0].size
	if len(open) == 2 {
		// Wait for both tracks unless one hasn't produced samples while the
		// other is >400 ms ahead.
		lo, hi := min(open[0].size, open[1].size), max(open[0].size, open[1].size)
		if lo > offset || hi-offset <= 12800 {
			avail = lo
		} else {
			avail = hi
		}
	}
	n := (avail - offset) &^ 1
	if n > 32000*15 || n < 0 {
		return nil, i18n.Error("字幕已暂停，录音继续。")
	}
	if n == 0 {
		return nil, nil
	}
	out := make([]byte, n)
	tmp := make([]byte, n)
	for i, t := range open {
		can := min(n, max(0, (t.size-offset)&^1))
		if can == 0 {
			continue
		}
		readN, err := t.f.ReadAt(tmp[:can], offset)
		if err != nil && readN == 0 {
			return nil, err
		}
		readN &^= 1
		if i == 0 {
			copy(out[:readN], tmp[:readN])
			continue
		}
		for j := 0; j < readN; j += 2 {
			sum := int(int16(binary.LittleEndian.Uint16(out[j:]))) + int(int16(binary.LittleEndian.Uint16(tmp[j:])))
			binary.LittleEndian.PutUint16(out[j:], uint16(max(-32768, min(32767, sum))))
		}
	}
	return out, nil
}

// RunTinyPreviewLoop runs an incremental TinyPreview worker for the HarmonyOS
// PC child process, emitting batches until cancelled or an error occurs.
func RunTinyPreviewLoop(ctx context.Context, r Request, emit func(PreviewBatch)) error {
	var c captions
	defer c.close()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		batch, err := c.readTurns(ctx, r.Value, r.Was, r.Index, r.Mic, r.System, false, false)
		if err != nil {
			return err
		}
		if len(batch.Turns) > 0 || batch.Warn != "" {
			emit(batch)
		}
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if tail, err := c.readTurns(flushCtx, r.Value, r.Was, r.Index, r.Mic, r.System, true, false); err == nil && (len(tail.Turns) > 0 || tail.Warn != "") {
				emit(tail)
			}
			return nil
		case <-ticker.C:
		}
	}
}

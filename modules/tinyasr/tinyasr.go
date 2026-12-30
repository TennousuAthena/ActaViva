// Package tinyasr binds the vendored TinyASR v10 C ABI. MyGo packages the
// cdylib on desktop. Ordinary Go builds without it keep working without cgo.
package tinyasr

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"runtime"

	"github.com/egoist/mygo/ffi"
)

//go:embed mygo-plugin.json
var manifest []byte
var library = ffi.New("tinyasr", manifest)
var api struct {
	TinyasrVersion    func() uint32
	TinyasrLoad       func(*byte, uintptr, *byte, uintptr, *byte, uintptr) uintptr
	TinyasrSetThreads func(uintptr, uint32)
	TinyasrFree       func(uintptr)
	TinyasrFileNew    func(uintptr, string, uint32, *byte, uintptr) uintptr
	TinyasrFilePush   func(uintptr, *float32, uintptr)
	TinyasrFileFinish func(uintptr)
	TinyasrFileNext   func(uintptr) string
	TinyasrFileFree   func(uintptr)
	TinylidLoad       func(*byte, uintptr) uintptr
	TinylidSetThreads func(uintptr, uint32)
	TinylidSetVad     func(uintptr, *byte, uintptr) int32
	TinylidDetect     func(uintptr, *float32, uintptr, string, *byte, uintptr, *float32) int32
	TinylidFree       func(uintptr)
	ActavivaVad       func(*byte, uintptr, *float32, uintptr, *float32, uintptr) int32
}

func Available() bool { return library.Bind(&api) == nil && api.TinyasrVersion() == 10 }

// Engine owns native objects for one recording, used by one goroutine.
// Close frees all packs even on cancellation or a language switch failure.
type Engine struct {
	vad    []byte
	lid    uintptr
	models []model
}

type model struct {
	name   string
	handle uintptr
}

var invalid = errors.New("invalid TinyASR model or audio")

func threads() uint32 { return uint32(min(4, runtime.GOMAXPROCS(0))) }
func New(vad, lid []byte) (*Engine, error) {
	if !Available() {
		return nil, errors.ErrUnsupported
	}
	if len(vad) == 0 {
		return nil, invalid
	}
	e := &Engine{vad: vad}
	if len(lid) > 0 {
		e.lid = api.TinylidLoad(&lid[0], uintptr(len(lid)))
		if e.lid == 0 || api.TinylidSetVad(e.lid, &vad[0], uintptr(len(vad))) != 0 {
			e.Close()
			return nil, invalid
		}
		api.TinylidSetThreads(e.lid, threads())
	}
	return e, nil
}

func (e *Engine) Close() {
	for _, m := range e.models {
		api.TinyasrFree(m.handle)
	}
	e.models = nil
	if e.lid != 0 {
		api.TinylidFree(e.lid)
		e.lid = 0
	}
}

func (e *Engine) VAD(pcm []float32) ([]float32, error) {
	p := make([]float32, len(pcm)/512)
	if len(p) > 0 && api.ActavivaVad(&e.vad[0], uintptr(len(e.vad)), &pcm[0], uintptr(len(pcm)), &p[0], uintptr(len(p))) != 0 {
		return nil, invalid
	}
	return p, nil
}

func (e *Engine) Detect(pcm []float32, candidates string) (string, float32, error) {
	var buf [32]byte
	var p float32
	if len(pcm) == 0 || e.lid == 0 || api.TinylidDetect(e.lid, &pcm[0], uintptr(len(pcm)), candidates, &buf[0], 32, &p) < 0 {
		return "", 0, invalid
	}
	return string(bytes.TrimRight(buf[:], "\x00")), p, nil
}

func (e *Engine) load(name string, read func() ([]byte, error)) (uintptr, error) {
	for i, m := range e.models {
		if m.name == name {
			copy(e.models[i:], e.models[i+1:])
			e.models[len(e.models)-1] = m
			return m.handle, nil
		}
	}
	if len(e.models) == 3 {
		api.TinyasrFree(e.models[0].handle)
		e.models = e.models[1:]
	}
	data, err := read()
	if err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, invalid
	}
	h := api.TinyasrLoad(&data[0], uintptr(len(data)), &e.vad[0], uintptr(len(e.vad)), nil, 0)
	if h == 0 {
		return 0, invalid
	}
	api.TinyasrSetThreads(h, threads())
	e.models = append(e.models, model{name, h})
	return h, nil
}

func (e *Engine) Decode(ctx context.Context, pcm []float32, lang, pack string, read func() ([]byte, error), emit func(string) error) error {
	m, err := e.load(pack, read)
	if err != nil {
		return err
	}
	f := api.TinyasrFileNew(m, lang, 4, nil, 0)
	if f == 0 {
		return invalid
	}
	defer api.TinyasrFileFree(f)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		done := len(pcm) == 0
		if done {
			api.TinyasrFileFinish(f)
		} else {
			n := min(len(pcm), 16000)
			api.TinyasrFilePush(f, &pcm[0], uintptr(n))
			pcm = pcm[n:]
		}
		for {
			s := api.TinyasrFileNext(f)
			if s == "" {
				break
			}
			if err := emit(s); err != nil {
				return err
			}
		}
		if done {
			return nil
		}
	}
}

//go:build harmony

// The ArkUI host on a PC runs one scoped request over stdin/stdout, inside
// the app sandbox. Phones and tablets may not start programs: there the same
// requests go through cmd/mobile, in the app's process.
package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"actaviva/internal/core"
	"actaviva/internal/mobile"
)

type request = mobile.Request

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		os.Exit(2)
	}
	method := os.Args[1]
	streaming := len(os.Args) == 3 && os.Args[2] == "stream"
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	var r request
	err := json.NewDecoder(io.LimitReader(os.Stdin, 32<<20)).Decode(&r)
	if err == nil {
		initTinyASR()
		err = mobile.OpenOnce(r)
	}
	var outMu sync.Mutex
	enc := json.NewEncoder(os.Stdout)
	emit := func(v any) {
		outMu.Lock()
		defer outMu.Unlock()
		_ = enc.Encode(v)
	}
	if err == nil {
		defer core.Close()
		if streaming && method == "tinyPreviewLoop" {
			err = mobile.RunTinyPreviewLoop(ctx, r, func(batch mobile.PreviewBatch) {
				emit(batch)
			})
			if err != nil {
				emit(map[string]string{"error": err.Error()})
				return
			}
			emit(map[string]any{"data": true})
			return
		}
		if streaming {
			last := -1.0
			r.SetProgress(func(done float64) {
				if done = min(1, max(0, done)); done-last >= .01 || (done == 1 && last != 1) {
					last = done
					emit(map[string]float64{"progress": done})
				}
			})
		}
		var data any
		data, err = run(ctx, method, r)
		if err != nil {
			emit(map[string]string{"error": err.Error()})
			return
		}
		emit(map[string]any{"data": data})
		return
	}
	emit(map[string]string{"error": err.Error()})
}

func run(ctx context.Context, method string, r request) (any, error) {
	switch method {
	case "exportLibrary":
		// The native bridge duplicates the picker-provided file as fd 3.
		out := os.NewFile(3, "library export")
		if out == nil {
			return nil, os.ErrInvalid
		}
		defer out.Close()
		return mobile.ExportLibrary(ctx, r, out)
	case "agentListen", "agentSet", "agentInfo", "agentCopy", "agentRotate":
		return localAgent(ctx, method, r)
	}
	return mobile.Run(ctx, method, r)
}

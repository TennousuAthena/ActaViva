package tinyasr

import (
	"context"
	"slices"
	"testing"
)

func TestEngineSingleModelCacheEvictsBeforeLoad(t *testing.T) {
	savedAPI, savedMax := api, maxModels
	t.Cleanup(func() { api, maxModels = savedAPI, savedMax })

	var events []string
	var nextHandle uintptr = 100
	api.TinyasrLoad = func(*byte, uintptr, *byte, uintptr, *byte, uintptr) uintptr {
		nextHandle++
		events = append(events, "load")
		return nextHandle
	}
	api.TinyasrSetThreads = func(uintptr, uint32) {}
	api.TinyasrFree = func(uintptr) { events = append(events, "free") }
	api.TinylidFree = func(uintptr) { events = append(events, "lid_free") }
	api.TinyasrFileNew = func(uintptr, string, uint32, *byte, uintptr) uintptr { return 1 }
	api.TinyasrFilePush = func(uintptr, *float32, uintptr) {}
	api.TinyasrFileFinish = func(uintptr) {}
	api.TinyasrFileNext = func(uintptr) string { return "" }
	api.TinyasrFileFree = func(uintptr) {}

	maxModels = 1
	e := &Engine{vad: []byte{1}, lid: 99}
	read := func(tag string) func() ([]byte, error) {
		return func() ([]byte, error) {
			events = append(events, "read:"+tag)
			return []byte{1, 2, 3}, nil
		}
	}
	if err := e.Decode(context.Background(), []float32{0.1}, "zh-Hans", "zh.tzf.gz", read("zh"), func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(e.models) != 1 {
		t.Fatalf("expected 1 cached model, got %d", len(e.models))
	}
	// Switching to a second pack must free the first native model BEFORE reading/loading the next.
	if err := e.Decode(context.Background(), []float32{0.1}, "ja", "ja.tzf.gz", read("ja"), func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(e.models) != 1 || e.models[0].name != "ja.tzf.gz" {
		t.Fatalf("unexpected cache state: %+v", e.models)
	}
	e.Close()
	if len(e.models) != 0 || e.lid != 0 || e.vad != nil {
		t.Fatalf("Close did not release engine state")
	}
	want := []string{"read:zh", "load", "free", "read:ja", "load", "free", "lid_free"}
	if !slices.Equal(events, want) {
		t.Fatalf("events=%v want=%v", events, want)
	}
}

package main

import (
	"reflect"
	"testing"

	"actaviva/modules/speech"
)

func TestDiarizeProgressSendsHeartbeatDuringFetchAndLoad(t *testing.T) {
	var got []float64
	cb := diarizeProgress(func(v float64) { got = append(got, v) })
	stages := []speech.Progress{
		{Stage: speech.Fetching, Fraction: 0.25},
		{Stage: speech.Loading, Fraction: 0},
		{Stage: speech.Running, Fraction: 0.4},
		{Stage: speech.Running, Fraction: 1.0},
	}
	for _, p := range stages {
		if err := cb(p); err != nil {
			t.Fatal(err)
		}
	}
	want := []float64{-1, -1, 0.4, 1.0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diarizeProgress emitted %v, want %v", got, want)
	}
	// Nil callback must be safe.
	if err := diarizeProgress(nil)(speech.Progress{Stage: speech.Fetching}); err != nil {
		t.Fatal(err)
	}
}

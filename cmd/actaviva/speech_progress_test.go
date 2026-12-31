package main

import (
	"reflect"
	"testing"

	"actaviva/internal/core"
	"actaviva/modules/speech"
)

func TestStagedDiarizeProgressMapsStagesAndRunningHidesFetchLoad(t *testing.T) {
	type ev struct {
		stage core.DiarizeStage
		frac  float64
	}
	var got []ev
	cb := stagedDiarizeProgress(func(stage core.DiarizeStage, fraction float64) {
		got = append(got, ev{stage, fraction})
	})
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
	want := []ev{
		{core.DiarizeFetching, 0.25},
		{core.DiarizeLoading, 0},
		{core.DiarizeRunning, 0.4},
		{core.DiarizeRunning, 1.0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stagedDiarizeProgress emitted %v, want %v", got, want)
	}
	if err := stagedDiarizeProgress(nil)(speech.Progress{Stage: speech.Fetching}); err != nil {
		t.Fatal(err)
	}

	var runVals []float64
	rcb := running(func(v float64) { runVals = append(runVals, v) })
	for _, p := range stages {
		if err := rcb(p); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(runVals, []float64{0.4, 1.0}) {
		t.Fatalf("running emitted %v, want [0.4 1]", runVals)
	}
}

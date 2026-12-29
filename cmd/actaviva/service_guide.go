package main

// The first-run guide (src/guide.ts): what it needs to know, and its end.

import (
	"context"
	"log"
	"path/filepath"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
)

// GuideInfo says whether to show the guide, and on which recording.
type GuideInfo struct {
	// Show is true until a new library's guide was seen or skipped, and
	// after it was asked for again.
	Show bool `json:"show"`
	// Sample is the sample recording, "" until it is made.
	Sample   string `json:"sample"`
	HasAudio bool   `json:"has_audio"`
}

// GuideChanged is sent when the guide is asked for, and when its sample is there.
var GuideChanged = mygo.NewEvent[GuideInfo]("guide:changed")

// firstRun sets a new library up: the guide, the sample recording, and the
// user's oMLX for transcribing when it is running.
func firstRun() {
	if !core.FreshLibrary() {
		if core.LoadSettings().Guide == "new" {
			go makeSample()
		}
		return
	}
	if err := core.BeginGuide(); err != nil {
		log.Printf("guide: %v", err)
		return
	}
	go core.PreferOMLX(context.Background())
	go makeSample()
}

func makeSample() {
	if _, err := core.AddSample(context.Background()); err != nil {
		log.Printf("guide: no sample: %v", err)
	}
	_ = GuideChanged.Broadcast(guideInfo())
}

func guideInfo() GuideInfo {
	id := core.SampleID()
	return GuideInfo{Show: core.LoadSettings().Guide == "new", Sample: id, HasAudio: id != "" && fileExists(filepath.Join(core.RecDir(id), "audio.m4a"))}
}

// Guide says whether to show the first-run guide.
func (Library) Guide() GuideInfo { return guideInfo() }

// EndGuide is called when the guide was seen or skipped.
func (Library) EndGuide() error { return core.EndGuide() }

// showGuide shows the guide again, with a sample if that was deleted.
func showGuide() {
	openMainWindow()
	if err := core.BeginGuide(); err != nil {
		log.Printf("guide: %v", err)
		return
	}
	_ = GuideChanged.Broadcast(guideInfo())
	go makeSample()
}

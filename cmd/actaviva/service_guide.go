package main

// The first-run guide (src/guide.ts): what it needs to know, and its end.

import (
	"context"
	"log"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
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

// GuideChanged is sent when Help requests a fresh walkthrough.
var GuideChanged = mygo.NewEvent[GuideInfo]("guide:changed")

// firstRun starts the guide and looks for a local transcription service.
func firstRun() {
	if !core.FreshLibrary() {
		return
	}
	if err := core.BeginGuide(); err != nil {
		log.Printf("guide: %v", err)
		return
	}
	go core.PreferOMLX(context.Background())
}

// ImportSample is called only after the user chooses Import in the guide.
func (Library) ImportSample(ctx context.Context) (GuideInfo, error) {
	id, err := core.AddSample(ctx)
	if err != nil {
		log.Printf("guide: import sample: %v", err)
		return GuideInfo{}, i18n.Error("示例录音导入失败")
	}
	return guideInfoFor(id), nil
}

func guideInfo() GuideInfo { return guideInfoFor(core.SampleID()) }

func guideInfoFor(id string) GuideInfo {
	return GuideInfo{Show: core.LoadSettings().Guide == "new", Sample: id, HasAudio: id != "" && playbackFile(core.GetRec(id)) != ""}
}

// Guide says whether to show the first-run guide.
func (Library) Guide() GuideInfo { return guideInfo() }

// EndGuide is called when the guide was seen or skipped.
func (Library) EndGuide() error { return core.EndGuide() }

// showGuide starts over, reusing an existing sample if present.
func showGuide() {
	openMainWindow()
	if err := core.BeginGuide(); err != nil {
		log.Printf("guide: %v", err)
		return
	}
	_ = GuideChanged.Broadcast(guideInfo())
}

package main

import (
	"testing"

	"actaviva/internal/core"
)

// A transcription key saved for one address isn't used at another.
func TestASRKeyStaysWithItsAddress(t *testing.T) {
	s := core.Settings{Keys: map[string]string{}}
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: "https://a.example/v1", Model: "m", APIKey: "ka"})
	if s.ASR.APIKey != "ka" {
		t.Fatalf("typed key not kept: %q", s.ASR.APIKey)
	}
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: "https://a.example/v1", Model: "m2"})
	if s.ASR.APIKey != "ka" {
		t.Fatalf("saved key lost at its own address: %q", s.ASR.APIKey)
	}
	applyASR(&s, ASRInput{Provider: "custom", BaseURL: "https://b.example/v1", Model: "m"})
	if s.ASR.APIKey != "" {
		t.Fatalf("key of a.example went to b.example: %q", s.ASR.APIKey)
	}
}

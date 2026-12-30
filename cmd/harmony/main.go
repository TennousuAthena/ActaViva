//go:build harmony

// The ArkUI host runs one scoped request over stdin/stdout, inside the app sandbox.
package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	var r request
	err := json.NewDecoder(io.LimitReader(os.Stdin, 32<<20)).Decode(&r)
	if err == nil {
		err = openLibrary(r)
	}
	var data any
	if err == nil {
		defer core.Close()
		data, err = run(os.Args[1], r)
	}
	enc := json.NewEncoder(os.Stdout)
	if err != nil {
		_ = enc.Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = enc.Encode(map[string]any{"data": data})
}

type request struct {
	MoveHeard     map[string][]string
	Gone          core.FolderGone
	Word          core.VocabEntry
	Corrections   []int64
	UTCOffset     int
	Home          string
	Locale        string
	ID            string
	Value         string
	Was           string
	Index         int
	Folder        string
	Mic           bool
	System        bool
	DisableSystem bool
	CanFallback   bool
	ASR           service
	LLM           service
	Lines         []core.Line
	Parts         []core.EditPart
	History       []core.Turn
	Turns         []core.LiveLine
	Voices        core.LiveVoices
	Topics        []core.LiveBranch
	Model         string
	Values        []string
	Enabled       bool
}

func openLibrary(r request) error {
	if !filepath.IsAbs(r.Home) {
		return errors.New("Missing application directory")
	}
	if r.UTCOffset >= -840 && r.UTCOffset <= 840 {
		time.Local = time.FixedZone("", r.UTCOffset*60)
	}
	core.Home = r.Home
	if err := os.MkdirAll(r.Home, 0700); err != nil {
		return err
	}
	os.Setenv("TMPDIR", r.Home)
	core.VoiceprintDir = filepath.Join(core.Home, "voiceprints")
	i18n.Set(r.Locale)
	// DNS is owned by HarmonyOS, not a Linux resolv.conf.
	os.Setenv("GODEBUG", "netdns=cgo")
	os.Setenv("SSL_CERT_DIR", "/etc/ssl/certs:/etc/security/certificates:/system/etc/security/certificates")
	if err := os.Setenv("ACTAVIVA_NO_FFMPEG", "1"); err != nil {
		return err
	}
	return core.Open()
}

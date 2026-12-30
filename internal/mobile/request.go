//go:build harmony || mobile

// Package mobile is the library as the native clients see it: requests by
// name with JSON in and out. On phones and tablets a Session stays open in
// the app's process. The HarmonyOS PC client runs one request per process.
package mobile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// Request holds the arguments of every method. A client sends those it needs.
type Request struct {
	MoveHeard         map[string][]string
	Gone              core.FolderGone
	UTCOffset         int
	Home              string
	Locale            string
	Zone              string
	ID                string
	Value             string
	Was               string
	Index             int
	Folder            string
	Mic               bool
	System            bool
	DisableSystem     bool
	CanFallback       bool
	ASR               service
	LLM               service
	Lines             []core.Line
	Parts             []core.EditPart
	History           []core.Turn
	Turns             []core.LiveLine
	Voices            core.LiveVoices
	Topics            []core.LiveBranch
	Model             string
	Values            []string
	Enabled           bool
	Word              core.VocabEntry
	Corrections       []int64
	Color, Icon, Note string

	progress func(float64)
}

type request = Request

func (r Request) report(done float64) {
	if r.progress != nil {
		r.progress(done)
	}
}

func (r *Request) SetProgress(fn func(float64)) {
	r.progress = fn
}

// OpenOnce opens the library for a process that answers a single request.
func OpenOnce(r Request) error {
	if err := settle(r.Home, r.Home, r.Locale, "", r.UTCOffset); err != nil {
		return err
	}
	return core.Open()
}

// settle points the shared core at an app's sandbox.
func settle(home, temp, locale, zone string, offset int) error {
	if !filepath.IsAbs(home) {
		return errors.New("Missing application directory")
	}
	setZone(zone, offset)
	core.Home = home
	core.VoiceprintDir = filepath.Join(home, "voiceprints")
	for _, dir := range []string{home, temp} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	i18n.Set(locale)
	env := map[string]string{"TMPDIR": temp, "ACTAVIVA_NO_FFMPEG": "1"}
	// Names are resolved by the system, not a Linux resolv.conf, and
	// certificates are where each system keeps them.
	switch runtime.GOOS {
	case "android":
		env["GODEBUG"] = "netdns=cgo"
		env["SSL_CERT_DIR"] = strings.Join([]string{"/apex/com.android.conscrypt/cacerts", "/system/etc/security/cacerts"}, ":")
	case "ios":
	default:
		env["GODEBUG"] = "netdns=cgo"
		env["SSL_CERT_DIR"] = strings.Join([]string{"/etc/ssl/certs", "/etc/security/certificates", "/system/etc/security/certificates"}, ":")
	}
	for name, value := range env {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}

// setZone prefers the zone's name: an offset is wrong on the other side of a
// change to summer time.
func setZone(zone string, offset int) {
	if zone != "" {
		if loc, err := time.LoadLocation(zone); err == nil {
			time.Local = loc
			return
		}
	}
	if offset >= -840 && offset <= 840 {
		time.Local = time.FixedZone("", offset*60)
	}
}

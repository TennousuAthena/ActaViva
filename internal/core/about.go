package core

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Pride Versioning: PROUD.DEFAULT.SHAME. Keep package versions numeric.
const Version = "0.8.4"

const websiteURL = "https://actaviva.kiwi.moe"
const githubURL = "https://github.com/TennousuAthena/ActaViva"
const releasesURL = githubURL + "/releases"

// Only the release build passes a verified tag via -ldflags -X.
var releaseTag string

type ProjectInfo struct {
	Version     string `json:"version"`
	Commit      string `json:"commit"`
	Build       string `json:"build"`
	Development bool   `json:"development"`
	Website     string `json:"website"`
	GitHub      string `json:"github"`
	Releases    string `json:"releases"`
}

func Project() ProjectInfo {
	// Read the compiler's metadata, never a repository on the user's computer.
	var revision string
	var modified bool
	if meta, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range meta.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				modified = setting.Value == "true"
			}
		}
	}
	return projectInfo(revision, modified, releaseTag)
}

func projectInfo(revision string, modified bool, tag string) ProjectInfo {
	p := ProjectInfo{Version: Version, Build: Version, Website: websiteURL, GitHub: githubURL, Releases: releasesURL}
	if _, err := hex.DecodeString(revision); err == nil && (len(revision) == 40 || len(revision) == 64) {
		p.Commit = revision[:7]
	}
	p.Development = tag != "v"+Version || modified || p.Commit == ""
	if p.Development {
		p.Build += "-dev"
	}
	if p.Commit != "" {
		p.Build += "+" + p.Commit
		if modified {
			p.Build += ".dirty"
		}
	}
	return p
}

type UpdatePreference struct {
	Enabled  bool `json:"enabled"`
	Answered bool `json:"answered"`
}

func UpdateChecks() UpdatePreference {
	v := LoadSettings().AutoCheckUpdates
	return UpdatePreference{Enabled: v != nil && *v, Answered: v != nil}
}

func SetUpdateChecks(enabled bool) error {
	_, err := UpdateSettings(func(s *Settings) { s.AutoCheckUpdates = &enabled })
	return err
}

type UpdateResult struct {
	Version string `json:"version"` // Only populated for a validated stable release on offer.
	State   string `json:"state"`   // available, current, ahead or unpublished
	Text    string `json:"text"`
}

// Read GitHub's stable release redirect without following it or fetching an installer.
// An explicit manual check is independent of the startup preference.
func CheckUpdate(ctx context.Context) (UpdateResult, error) {
	return checkUpdate(ctx, http.DefaultTransport, Project())
}

func checkUpdate(ctx context.Context, transport http.RoundTripper, installed ProjectInfo) (UpdateResult, error) {
	c := http.Client{Timeout: 10 * time.Second, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, releasesURL+"/latest", nil)
	if err != nil {
		return UpdateResult{}, err
	}
	req.Header.Set("User-Agent", "ActaViva")
	resp, err := c.Do(req)
	if err != nil {
		return UpdateResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusTemporaryRedirect && resp.StatusCode != http.StatusSeeOther {
		return UpdateResult{}, errors.New("unexpected release response")
	}
	loc, err := resp.Location()
	if err != nil {
		return UpdateResult{}, err
	}
	if loc.String() == releasesURL {
		return UpdateResult{State: "unpublished", Text: tr("暂无正式版本")}, nil
	}
	tag, matched := strings.CutPrefix(loc.String(), releasesURL+"/tag/")
	latest := strings.TrimPrefix(tag, "v")
	remote, ok := versionParts(latest)
	local, valid := versionParts(installed.Version)
	if !matched || !ok || !valid {
		return UpdateResult{}, errors.New("unrecognized release version")
	}
	cmp := slices.Compare(remote[:], local[:])
	switch {
	case cmp > 0 || (cmp == 0 && installed.Development):
		return UpdateResult{State: "available", Version: latest, Text: tr("发现新版本 %s", latest)}, nil
	case cmp < 0:
		return UpdateResult{State: "ahead", Text: tr("当前版本高于正式版 %s", latest)}, nil
	default:
		return UpdateResult{State: "current", Text: tr("已是最新版本")}, nil
	}
}

// Stable tags use vPROUD.DEFAULT.SHAME. Do not compare build metadata.
func versionParts(s string) ([3]uint64, bool) {
	var parts [3]uint64
	fields := strings.Split(s, ".")
	if len(fields) != len(parts) {
		return parts, false
	}
	for i, f := range fields {
		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != f {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

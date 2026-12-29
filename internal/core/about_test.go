package core

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBuildIdentity(t *testing.T) {
	const rev = "abc0123456789012345678901234567890123456"
	for _, tc := range []struct {
		revision, tag string
		dirty, dev    bool
		want          string
	}{
		{rev, "v" + Version, false, false, Version + "+abc0123"},
		{rev, "", false, true, Version + "-dev+abc0123"},
		{rev, "v" + Version, true, true, Version + "-dev+abc0123.dirty"},
		{rev, "v" + Version + "-rc1", false, true, Version + "-dev+abc0123"},
		{rev, "v0.0.1", false, true, Version + "-dev+abc0123"},
		{"", "v" + Version, false, true, Version + "-dev"},
		{"not a hash", "", false, true, Version + "-dev"},
	} {
		p := projectInfo(tc.revision, tc.dirty, tc.tag)
		if p.Development != tc.dev || p.Build != tc.want || (p.Commit != "" && p.Commit != "abc0123") {
			t.Fatalf("%+v: got %+v", tc, p)
		}
	}
	p := Project()
	if p.Website != "https://actaviva.kiwi.moe" || p.GitHub != "https://github.com/TennousuAthena/ActaViva" || p.Releases != p.GitHub+"/releases" {
		t.Fatalf("incorrect links: %+v", p)
	}
}

func TestStableReleaseReplacesDevelopmentBuild(t *testing.T) {
	rt := releaseTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{Request: r, StatusCode: 302, Body: http.NoBody, Header: http.Header{"Location": {releasesURL + "/tag/v" + Version}}}, nil
	})
	p := projectInfo(strings.Repeat("a", 40), false, "")
	if update, err := checkUpdate(t.Context(), rt, p); err != nil || update.State != "available" {
		t.Fatalf("same-number development build: %+v, %v", update, err)
	}
}

func TestUpdatePreference(t *testing.T) {
	library(t)
	if pref := UpdateChecks(); pref.Answered || pref.Enabled || !FreshLibrary() {
		t.Fatalf("fresh: %+v", pref)
	}
	if _, err := UpdateSettings(func(s *Settings) { s.AgentNet = "off"; s.Guide = "done" }); err != nil {
		t.Fatal(err)
	}
	if pref := UpdateChecks(); pref.Answered || pref.Enabled {
		t.Fatalf("older settings: %+v", pref)
	}
	for _, enabled := range []bool{false, true, false} {
		if err := SetUpdateChecks(enabled); err != nil {
			t.Fatal(err)
		}
		if err := BeginGuide(); err != nil {
			t.Fatal(err)
		}
		if err := EndGuide(); err != nil {
			t.Fatal(err)
		}
		if pref := UpdateChecks(); !pref.Answered || pref.Enabled != enabled || LoadSettings().AgentNet != "off" {
			t.Fatalf("guide replay changed settings: %+v", pref)
		}
	}
}

func TestCheckUpdate(t *testing.T) {
	const tag = releasesURL + "/tag/"
	for _, tc := range []struct {
		status         int
		location, want string
	}{
		{302, releasesURL, "unpublished"},
		{302, tag + "v0.9.10", "current"},
		{302, tag + "0.10.0", "available"},
		{302, tag + "v1.0.0", "available"},
		{302, "/TennousuAthena/ActaViva/releases/tag/v0.9.11", "available"},
		{302, tag + "v0.9.9", "ahead"},
		{302, tag + "v0.10.0-rc1", ""},
		{302, tag + "01.02.03", ""},
		{302, tag + "v1.2", ""},
		{302, tag + "v1.2.3?next=other", ""},
		{302, "https://example.com/releases/tag/v1.0.0", ""},
		{302, "/login", ""},
		{302, "", ""},
		{200, tag + "v1.0.0", ""},
		{404, "", ""},
		{429, "", ""},
		{503, "", ""},
	} {
		t.Run(http.StatusText(tc.status)+tc.location, func(t *testing.T) {
			calls := 0
			rt := releaseTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodHead || r.URL.String() != releasesURL+"/latest" || r.Body != nil ||
					r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Fatal("unexpected release request")
				}
				if _, ok := r.Context().Deadline(); !ok {
					t.Fatal("missing timeout")
				}
				return &http.Response{Request: r, StatusCode: tc.status, Body: http.NoBody,
					Header: http.Header{"Location": {tc.location}}}, nil
			})
			v, err := checkUpdate(t.Context(), rt, ProjectInfo{Version: "0.9.10"})
			if (v.Version != "") != (v.State == "available") || (v.Version != "" && !strings.HasSuffix(tc.location, v.Version)) {
				t.Fatalf("invalid install version: %+v", v)
			}
			if calls != 1 || (err != nil) != (tc.want == "") || v.State != tc.want || (err == nil && v.Text == "") {
				t.Fatalf("got %+v, %v in %d calls, want %q", v, err, calls, tc.want)
			}
		})
	}
}

func TestUpdateOffline(t *testing.T) {
	rt := releaseTransport(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })
	if v, err := checkUpdate(t.Context(), rt, Project()); !errors.Is(err, context.DeadlineExceeded) || v.State != "" {
		t.Fatalf("unexpected offline result: %+v, %v", v, err)
	}
}

func TestAppVersionsAgree(t *testing.T) {
	if _, ok := versionParts(Version); !ok {
		t.Fatal("invalid app version")
	}
	for path, field := range map[string]string{
		"../../mygo.config.ts":                                                `version: "`,
		"../../harmony/AppScope/app.json5":                                    `"versionName": "`,
		"../../harmony/entry/oh-package.json5":                                `"version": "`,
		"../../harmony/entry/src/main/cpp/types/libactaviva/oh-package.json5": `"version": "`,
	} {
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), field+Project().Version+`"`) {
			t.Errorf("%s must match About version %s: %v", path, Version, err)
		}
	}
}

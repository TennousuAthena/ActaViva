package main

import (
	"testing"
	"time"

	"actaviva/modules/recorder"
)

func TestEndWatchFollowsTheMeetingApp(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local)
	w := &endWatch{lastSound: t0, inCall: map[string]string{}}
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }
	zoom := map[string]string{"us.zoom.xos": "Zoom"}
	if why := w.tick(at(2), zoom, true, false); why != "" {
		t.Fatalf("stopped in a call: %q", why)
	}
	// Muted in the app: it lets the microphone go, but the others go on talking.
	for s := 4.0; s < 60; s += 2 {
		if why := w.tick(at(s), map[string]string{}, true, false); why != "" {
			t.Fatalf("stopped while people talk, at %.0f s: %q", s, why)
		}
	}
	if e := w.ending(at(60)); e != nil {
		t.Fatalf("an ending shown while people talk: %+v", e)
	}
	// Hung up: nothing more is heard.
	why := ""
	s := 60.0
	for ; s < 120 && why == ""; s += 0.1 {
		calls := map[string]string(nil)
		if int(s*10)%20 == 0 {
			calls = map[string]string{}
		}
		if e := w.ending(at(s)); e != nil && (e.Reason != "app" || e.App != "Zoom" || e.Seconds > 20) {
			t.Fatalf("ending %+v", e)
		}
		why = w.tick(at(s), calls, false, false)
	}
	if why != "app" || s < 87.9 || s > 88.5 { // the last word at 58 s, then appGrace
		t.Fatalf("stopped for %q at %.1f s", why, s)
	}
}

func TestEndWatchSilenceAndKeepGoing(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local)
	w := &endWatch{lastSound: t0, inCall: map[string]string{}}
	after := func(d time.Duration) time.Time { return t0.Add(d) }
	if why := w.tick(after(silenceAfter-time.Second), map[string]string{}, false, false); why != "" || w.ending(after(silenceAfter-time.Second)) != nil {
		t.Fatalf("too early: %q", why)
	}
	w.tick(after(silenceAfter), nil, false, false)
	if e := w.ending(after(silenceAfter)); e == nil || e.Reason != "silence" || e.Seconds != 60 {
		t.Fatalf("no countdown: %+v", e)
	}
	w.keepGoing(after(silenceAfter + 10*time.Second))
	if why := w.tick(after(silenceAfter+20*time.Second), nil, false, false); why != "" || w.ending(after(silenceAfter+20*time.Second)) != nil {
		t.Fatal("kept going, still ending")
	}
	again := silenceAfter + 10*time.Second + silenceAfter
	w.tick(after(again), nil, false, false)
	if why := w.tick(after(again+silenceCountdown), nil, false, false); why != "silence" {
		t.Fatalf("silence didn't end it: %q", why)
	}
	// Paused, it never ends for silence.
	p := &endWatch{lastSound: t0, inCall: map[string]string{}}
	for d := time.Duration(0); d < 3*silenceAfter; d += time.Minute {
		if why := p.tick(after(d), nil, false, true); why != "" {
			t.Fatalf("paused, stopped for %q", why)
		}
	}
}

func TestClockTitleKeepsItsWidth(t *testing.T) {
	for in, want := range map[float64]string{0: "\u20070:00", 245: "\u20074:05", 754: "12:34", 3723: "1:02:03"} {
		if got := clockTitle(in); got != want {
			t.Fatalf("%v: %q, want %q", in, got, want)
		}
	}
}

func TestSourceProblemMapping(t *testing.T) {
	cases := []struct {
		in     recorder.Source
		denied bool
		want   string
	}{
		{recorder.Source{On: true, Problem: recorder.Working}, false, ""},
		{recorder.Source{On: true, Problem: recorder.Quiet}, false, "quiet"},
		{recorder.Source{On: true, Problem: recorder.Silent}, false, "silent"},
		{recorder.Source{On: true, Problem: recorder.Failed}, false, "failed"},
		{recorder.Source{On: true, Problem: recorder.NotAllowed}, false, "denied"},
		{recorder.Source{On: true, Problem: recorder.Working}, true, "denied"},
	}
	for _, tc := range cases {
		if got := source(tc.in, tc.denied).Problem; got != tc.want {
			t.Fatalf("source(%+v, %v).Problem = %q, want %q", tc.in, tc.denied, got, tc.want)
		}
	}
}

package main

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestPageTimeout(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stopAt int
		want   string
	}{
		{"rendered or closed", 0, ""},
		{"rendered after retry", 1, "reload"},
		{"still blank", 3, "reload warn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// Run posted callbacks on the same thread as stop, like MyGo.
				posted := make(chan func(), 1)
				var actions string
				stop := pageTimeout(func(f func()) { posted <- f }, func() { actions += "reload" }, func() { actions += " warn" })
				for i := range 4 {
					time.Sleep(pageDeadline - time.Millisecond)
					synctest.Wait()
					if len(posted) != 0 {
						t.Fatal("early timeout")
					}
					if i == tc.stopAt {
						stop()
					}
					time.Sleep(time.Millisecond)
					synctest.Wait()
					if len(posted) > 0 {
						(<-posted)()
					}
				}
				if actions != tc.want {
					t.Fatalf("got %q, want %q", actions, tc.want)
				}
			})
		})
	}
}

func TestPageClosedWithTimeoutQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var queued func()
		unexpected := func() { t.Error("acted on a closed window") }
		stop := pageTimeout(func(f func()) { queued = f }, unexpected, unexpected)
		time.Sleep(pageDeadline)
		synctest.Wait()
		stop()
		queued()
	})
}

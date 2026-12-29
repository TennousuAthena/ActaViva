package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"actaviva/internal/core"
)

func TestUpdateSchedule(t *testing.T) {
	isolatedHome(t)
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		m := &updateManager{latest: func(context.Context) (core.UpdateResult, error) {
			calls++
			if calls == 2 {
				return core.UpdateResult{}, context.DeadlineExceeded
			}
			return core.UpdateResult{State: "available", Version: "1.0.0"}, nil
		}, installer: signedInstaller}
		defer m.stop()
		m.start()
		time.Sleep(48 * time.Hour) // virtual time
		synctest.Wait()
		if calls != 0 {
			t.Fatal("checked without consent")
		}
		if err := m.setChecks(true); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if calls != 1 || m.state.Result.Version != "1.0.0" || m.state.CanInstall {
			t.Fatalf("unexpected first result: %+v", m.state)
		}
		if err := m.install("1.0.0"); err == nil {
			t.Fatal("installation without a manifest")
		}
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if calls != 2 || m.state.Problem != "check" || m.state.Result.Version != "1.0.0" {
			t.Fatalf("lost available version on failure: %+v", m.state)
		}
		if err := m.setChecks(false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if calls != 2 {
			t.Fatal("checking after opt-out")
		}
		m.checkLocked(false)
		synctest.Wait()
		if calls != 3 || m.state.Preference.Enabled || core.UpdateChecks().Enabled {
			t.Fatal("manual check changed consent")
		}
	})
}

func TestDisableDuringUpdateCheck(t *testing.T) {
	isolatedHome(t)
	if err := core.SetUpdateChecks(true); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		m := &updateManager{latest: func(ctx context.Context) (core.UpdateResult, error) {
			calls++
			<-ctx.Done()
			return core.UpdateResult{State: "current"}, nil
		}}
		defer m.stop()
		m.start()
		synctest.Wait()
		if m.state.Phase != "checking" || calls != 1 {
			t.Fatal("no startup check")
		}
		m.checkLocked(false)
		if err := m.setChecks(false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if calls != 1 || m.state.Result.State != "" || m.state.Phase != "" {
			t.Fatalf("stale result: %+v", m.state)
		}
	})
}

func TestInstallOnlySelectedRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		latest, installs := "1.0.0", 0
		m := &updateManager{latest: func(context.Context) (core.UpdateResult, error) {
			return core.UpdateResult{State: "available", Version: latest}, nil
		}, installer: func(ctx context.Context, version string) installFunc {
			return func(ctx context.Context, progress func(int64, int64)) error {
				installs++
				progress(3, 4)
				if installs == 1 {
					return errors.New("bad signature")
				}
				return nil
			}
		}}
		defer m.stop()
		m.checkLocked(false)
		synctest.Wait()
		if installs != 0 || !m.state.CanInstall || m.install("2.0.0") == nil {
			t.Fatal("unapproved update")
		}
		latest = "1.0.1"
		if err := m.install("1.0.0"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if installs != 0 || m.state.Problem != "install" {
			t.Fatal("stale release installed")
		}
		m.checkLocked(false)
		synctest.Wait()
		if err := m.install(latest); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if m.state.Phase != "" || m.state.Problem != "install" || m.state.Percent != 75 {
			t.Fatalf("failed installation: %+v", m.state)
		}
		if err := m.install(latest); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if m.state.Phase != "ready" || installs != 2 || m.install(latest) == nil {
			t.Fatalf("install retry: %+v", m.state)
		}
	})
}

func TestRestartAfterUpdate(t *testing.T) {
	isolatedHome(t)
	if err := core.Open(); err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if !restartSafe() || (Library{}).RestartForUpdate() == nil {
		t.Fatal("restart without a pending update")
	}
	live.Lock()
	live.saving = true
	live.Unlock()
	busy := !restartSafe()
	live.Lock()
	live.saving = false
	live.Unlock()
	if !busy {
		t.Fatal("restart while saving")
	}
	if _, err := core.DB.X("INSERT INTO recordings (id,status,created_at,updated_at) VALUES ('test','processing','now','now')"); err != nil {
		t.Fatal(err)
	}
	if restartSafe() {
		t.Fatal("restart with an active job")
	}
}

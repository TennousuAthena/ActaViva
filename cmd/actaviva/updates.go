package main

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"actaviva/internal/core"
	"actaviva/internal/i18n"
)

// The app owns the check and installation, even when the user closes About
// (or the last Mac window). The web view never selects a feed or archive.
type UpdateStatus struct {
	Revision   int                   `json:"revision"`
	Preference core.UpdatePreference `json:"preference"`
	Result     core.UpdateResult     `json:"result"`
	CanInstall bool                  `json:"can_install"`
	Phase      string                `json:"phase"` // checking, installing, ready, or idle (empty)
	Percent    int                   `json:"percent"`
	Problem    string                `json:"problem"` // check, install, rollback
}

var UpdateChanged = mygo.NewEvent[UpdateStatus]("update:changed")
var updates = updateManager{latest: core.CheckUpdate, installer: signedInstaller}

type installFunc func(context.Context, func(int64, int64)) error

type updateManager struct {
	mu         sync.Mutex
	state      UpdateStatus
	timer      *time.Timer
	cancel     context.CancelFunc
	background bool
	stopped    bool
	latest     func(context.Context) (core.UpdateResult, error)
	installer  func(context.Context, string) installFunc
}

// MyGo accepts only newer versions and checks the archive signature against
// the embedded key, app ID, version and platform before replacing anything.
func signedInstaller(ctx context.Context, version string) installFunc {
	if version == core.Version || !mygo.Updater.Enabled() {
		return nil
	}
	if runtime.GOOS == "windows" && (isPortable() || isMSIManaged()) {
		return nil
	}
	if runtime.GOOS == "linux" {
		// Even a privileged launch must leave system packages to their manager.
		exe, err := os.Executable()
		if err != nil || strings.HasPrefix(exe, "/opt/") || strings.HasPrefix(exe, "/usr/") {
			return nil
		}
	}
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil || up.Version != version {
		return nil
	}
	return up.Install
}

func (m *updateManager) publishLocked() {
	m.state.Revision++
	_ = UpdateChanged.Broadcast(m.state)
}

func (m *updateManager) start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.Preference = core.UpdateChecks()
	if mygo.Updater.RolledBack() != "" {
		m.state.Problem = "rollback"
	}
	if m.state.Preference.Enabled {
		m.scheduleLocked()
	}
}

func (m *updateManager) stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	if m.timer != nil {
		m.timer.Stop()
	}
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *updateManager) scheduleLocked() {
	if m.stopped || !m.state.Preference.Enabled {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(24*time.Hour, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.timer == timer {
			m.scheduleLocked()
		}
	})
	m.timer = timer
	m.checkLocked(true)
}

func (Library) UpdateStatus() UpdateStatus {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	return updates.state
}

func (Library) SetUpdateChecks(enabled bool) error { return updates.setChecks(enabled) }

func (m *updateManager) setChecks(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := core.SetUpdateChecks(enabled); err != nil {
		return err
	}
	m.state.Preference = core.UpdatePreference{Enabled: enabled, Answered: true}
	if m.timer != nil {
		m.timer.Stop()
	}
	if !enabled && m.background {
		m.cancel()
		m.state.Phase = ""
		m.background = false
	}
	m.publishLocked()
	if enabled {
		m.scheduleLocked()
	}
	return nil
}

func (Library) CheckUpdate() {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	updates.checkLocked(false)
}

func (m *updateManager) checkLocked(background bool) {
	if m.stopped || m.state.Phase != "" || (background && !m.state.Preference.Enabled) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	m.cancel, m.background = cancel, background
	m.state.Phase = "checking"
	m.publishLocked()
	go func() {
		defer cancel()
		result, err := m.latest(ctx)
		canInstall := err == nil && result.State == "available" && m.installer(ctx, result.Version) != nil
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.stopped || errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		m.state.Phase, m.background = "", false
		if err == nil {
			m.state.Result, m.state.CanInstall = result, canInstall
		}
		// Offline checks keep the last known release. A background retry
		// must not hide the explanation for a previous rollback.
		if !background || m.state.Problem != "rollback" {
			m.state.Problem = ""
			if err != nil {
				m.state.Problem = "check"
			}
		}
		m.publishLocked()
	}()
}

func (Library) InstallUpdate(version string) error { return updates.install(version) }

func (m *updateManager) install(version string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := &m.state
	if m.stopped || s.Phase != "" || !s.CanInstall || version == "" || s.Result.Version != version {
		return i18n.Error("请重新检查更新")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	m.cancel = cancel
	s.Phase, s.Percent, s.Problem = "installing", 0, ""
	m.publishLocked()
	go func() {
		defer cancel()
		// The release may have changed or been withdrawn since the last check.
		latest, err := m.latest(ctx)
		var install installFunc
		if err == nil && latest.State == "available" && latest.Version == version {
			install = m.installer(ctx, version)
		}
		ok := install != nil && install(ctx, m.progress) == nil
		m.mu.Lock()
		defer m.mu.Unlock()
		if ok {
			s.Phase = "ready"
		} else {
			s.Phase, s.Problem = "", "install"
		}
		m.publishLocked()
	}()
	return nil
}

func (m *updateManager) progress(done, total int64) {
	if total <= 0 {
		return
	}
	percent := min(100, int(100*float64(done)/float64(total)))
	m.mu.Lock()
	defer m.mu.Unlock()
	if percent != m.state.Percent {
		m.state.Percent = percent
		m.publishLocked()
	}
}

func restartSafe() bool {
	live.Lock()
	busy := live.dir != "" || live.saving
	live.Unlock()
	if busy || core.VoiceJobState().Running {
		return false
	}
	row, err := core.DB.Q1("SELECT 1 FROM recordings WHERE status IN ('queued','processing') OR notes_status IN ('queued','processing','running') LIMIT 1")
	return err == nil && row == nil
}

func (l Library) RestartForUpdate() error {
	if l.UpdateStatus().Phase != "ready" {
		return i18n.Error("请重新检查更新")
	}
	if !restartSafe() {
		return i18n.Error("请在录音和处理完成后重启")
	}
	// Do not replay a file association or deep link from the original launch.
	mygo.App.Relaunch("actaviva://")
	return nil
}

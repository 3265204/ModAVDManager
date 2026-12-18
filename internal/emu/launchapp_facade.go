package emu

import (
	"context"
	"time"

	"modavd/internal/adb"
	"modavd/internal/emu/launchapp"
)

// Thin facade forwarding app launch APIs to internal/emu/launchapp.
const (
	AppLaunchTimeout    = launchapp.AppLaunchTimeout
	AppLaunched         = launchapp.AppLaunched
	AppResumed          = launchapp.AppResumed
	AppAlreadyRunning   = launchapp.AppAlreadyRunning
	foregroundTopScript = launchapp.ForegroundTopScript
)

type (
	AppTarget    = launchapp.AppTarget
	AppLaunch    = launchapp.AppLaunch
	LaunchResult = launchapp.LaunchResult
	appGuest     = launchapp.Guest
)

func ParseAppTarget(s string) (AppTarget, error) { return launchapp.ParseAppTarget(s) }

func parseLauncherComponent(pkg, out string) (string, bool) {
	return launchapp.ParseLauncherComponent(pkg, out)
}

// appGuestOf is how openApp reaches the guest; tests replace it with a fake guest.
var appGuestOf = (*Manager).appGuest

func (m *Manager) appGuest(i int) appGuest {
	return appGuest{
		Shell: func(ctx context.Context, command string, timeout time.Duration) adb.Result {
			return m.shell(ctx, i, command, timeout)
		},
		Timeout: AppLaunchTimeout,
	}
}

func (m *Manager) appLauncher() *launchapp.Service {
	return &launchapp.Service{
		Log: m.Log,
		CheckTarget: func(i int) error {
			_, err := m.instance(i)
			return err
		},
		Stopping:     m.stopping,
		LockHeld:     m.lockHeld,
		BridgeTaskLk: bridgeTaskLock,
		Running: func(i int) (bool, error) {
			_, running, err := m.qemuOf(i)
			return running, err
		},
		NotCreated: m.creationAttempt().RequireReady,
		GuestOf:    func(i int) launchapp.Guest { return appGuestOf(m, i) },
	}
}

func (m *Manager) openApp(ctx context.Context, i int, t AppTarget) *AppLaunch {
	return m.appLauncher().OpenApp(ctx, i, t)
}

func (m *Manager) LaunchApp(ctx context.Context, i int, t AppTarget) (*LaunchResult, error) {
	return m.appLauncher().LaunchApp(ctx, i, t)
}

package emu

import (
	"context"
	"time"

	"modavd/internal/adb"
	"modavd/internal/emu/apkinstall"
	"modavd/internal/emu/launchapp"
	"modavd/internal/host"
)

// Thin facade forwarding single-APK install APIs to internal/emu/apkinstall.
const apkInstallTimeout = apkinstall.APKInstallTimeout

type InstallResult = apkinstall.Result

var (
	installGuestLockWait = 30 * time.Second
	installGuestLockPoll = 200 * time.Millisecond
)

func checkAPKPath(apkPath string) (string, error) { return apkinstall.CheckAPKPath(apkPath) }

func installResultLine(s string) string { return apkinstall.ResultLine(s) }

func (m *Manager) apkInstallService() *apkinstall.Service {
	return &apkinstall.Service{
		Root: m.Root,
		Log:  m.Log,
		ADB:  m.ADB,
		CheckInstance: func(i int) error {
			_, err := m.instance(i)
			return err
		},
		GuestLockPath: m.guestLockPath,
		QemuRunning: func(i int) (bool, error) {
			_, running, err := m.qemuOf(i)
			return running, err
		},
		BootCompleted: m.bootCompleted,
		GuestLockWait: installGuestLockWait,
		GuestLockPoll: installGuestLockPoll,
	}
}

func (m *Manager) InstallAPK(ctx context.Context, i int, apkPath string) (*InstallResult, error) {
	return m.apkInstallService().Install(ctx, i, apkPath)
}

func (m *Manager) lockGuestForInstall(ctx context.Context, i int) (*host.FileLock, error) {
	return m.apkInstallService().LockGuest(ctx, i)
}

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

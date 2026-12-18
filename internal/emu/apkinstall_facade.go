package emu

import (
	"context"
	"time"

	"modavd/internal/emu/apkinstall"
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

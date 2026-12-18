package emu

import (
	"context"

	"modavd/internal/avd"
	"modavd/internal/emu/approot"
	"modavd/internal/host"
)

// Thin facade forwarding Next app-root APIs to internal/emu/approot.
const (
	appRootActive    = approot.StateActive
	appRootPending   = approot.StatePending
	appRootCleared   = approot.StateCleared
	managerPackage   = approot.ManagerPackage
	managerVersion   = approot.ManagerVersion
	managerList      = approot.ManagerList
	managerHash      = approot.ManagerHash
	managerUninstall = approot.ManagerUninstall
	clearAppGrants   = approot.ClearAppGrants
)

type (
	AppRootStatus       = approot.Status
	appRootInstallError = approot.InstallError
)

var appRootRestart = (*Manager).coldRestart

func appRootPath(in *avd.Instance) string { return approot.Path(in) }

func readAppRoot(in *avd.Instance) (string, error) { return approot.Read(in) }

func markAppRoot(in *avd.Instance, state string) error { return approot.Mark(in, state) }

func (m *Manager) appRootService() *approot.Service {
	return &approot.Service{
		Root:             m.Root,
		Log:              m.Log,
		RequireLifecycle: requireLifecycle,
		Instance:         m.instance,
		ReadStatusInfo: func(ctx context.Context, i int) (*AppRootStatus, bool, error) {
			info, err := m.Info(ctx, i)
			if err != nil {
				return nil, false, err
			}
			return info.NextAppRoot, info.Booted, nil
		},
		LockBridgeOperation: m.lockBridgeOperation,
		WatchStartLock:      m.watchStartLock,
		NotCreated:          m.creationAttempt().RequireReady,
		QemuOf:              m.qemuOf,
		BootCompleted:       m.bootCompleted,
		BootRecordRootOff: func(i int, p *host.Process) bool {
			if p == nil {
				return false
			}
			rec, _ := m.readBootRecord(i)
			return rec.Names(*p) && rec.NextRootOff
		},
		GuestIOOf: func(ctx context.Context, i int) approot.GuestIO {
			g := m.guestIO(ctx, i)
			return approot.GuestIO{Shell: g.shell, ADB: g.adb}
		},
		QemuWindowedOf: m.qemuWindowedOf,
		ColdRestart: func(ctx context.Context, i int, window bool, expect *host.Process) error {
			_, err := appRootRestart(m, ctx, i, StartOptions{Window: window, nextRestarted: true, bridgeLocked: true}, expect)
			return err
		},
	}
}

func (m *Manager) appRootStatus(ctx context.Context, in *avd.Instance, p *host.Process, probeManager bool) *AppRootStatus {
	return m.appRootService().StatusOf(ctx, in, p, probeManager)
}

func (m *Manager) syncAppRoot(ctx context.Context, in *avd.Instance, p host.Process, on, mayRestart bool) (bool, error) {
	return m.appRootService().Sync(ctx, in, p, on, mayRestart)
}

func (m *Manager) AppRoot(ctx context.Context, i int, action string) (*AppRootStatus, error) {
	return m.appRootService().Run(ctx, i, action)
}

package emu

import (
	"context"
	"fmt"

	"modavd/internal/avd"
	emuplaystore "modavd/internal/emu/playstore"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/jsonord"
	"modavd/internal/root"
)

// Thin facade forwarding Google Play Store APIs to internal/emu/playstore.
const (
	playStoreMetaKey           = emuplaystore.MetaKey
	playStoreInstalled         = emuplaystore.ResultInstalled
	playStorePartial           = emuplaystore.ResultPartial
	playStoreAbsent            = emuplaystore.ResultAbsent
	playStoreReboot            = emuplaystore.ResultReboot
	playStoreGone              = emuplaystore.ResultGone
	playStoreNotWritable       = emuplaystore.ResultNotWritable
	playStoreFailure           = emuplaystore.ResultFailure
	playStoreOK                = emuplaystore.ResultOK
	playStoreNoID              = emuplaystore.ResultNoID
	playStoreUndoneAtBoot      = emuplaystore.UndoneAtBoot
	PlayStoreUncertifiedURL    = emuplaystore.UncertifiedURL
	PlayStoreReasonFiles       = emuplaystore.ReasonFiles
	PlayStoreReasonNoBridge    = emuplaystore.ReasonNoBridge
	PlayStoreReasonUnsupported = emuplaystore.ReasonUnsupported
	PlayStoreReasonNoGSFID     = emuplaystore.ReasonNoGSFID
)

type (
	PlayStoreResult      = emuplaystore.Result
	PlayStoreGSFIDResult = emuplaystore.GSFIDResult
	playStoreRun         = emuplaystore.ScriptRun
)

// Hooks for the tests (PlayStore without an emulator).
var (
	playStoreFindQemu = (*Manager).findQemu
	playStoreStart    = (*Manager).Start
	playStoreStop     = func(m *Manager, ctx context.Context, i int) ([]string, error) {
		sr, err := m.Stop(ctx, i, StopOptions{})
		if err != nil {
			return nil, err
		}
		return sr.Warnings, m.waitQemuGone(ctx, i)
	}
	playStoreScript     = (*Manager).runPlayStoreScript
	playStoreFilesReady = func(dir string) bool { return root.PlayStoreComponent().Complete(dir) }
)

func playStoreRecord(meta *jsonord.Obj) string { return emuplaystore.Record(meta) }

func parsePlayStoreRun(out string) playStoreRun { return emuplaystore.ParseRun(out) }

func playStoreNotRunning(i int) error { return emuplaystore.NotRunning(i) }

func (m *Manager) playStoreWanted(i int) bool { return m.playStoreBaseService().Wanted(i) }

func (m *Manager) setPlayStoreWanted(i int, on bool) error {
	return m.playStoreBaseService().SetWanted(i, on)
}

func (m *Manager) playStoreBridgeError(i int, cfg *avd.Ini) error {
	if !bridgeGuestSupported(cfg) {
		return errs.WithDetail(errs.New(errs.Unsupported, "arm64 客体没有 Google Play 商店这一项"),
			errs.Reason, PlayStoreReasonUnsupported)
	}
	if err := m.overlayPendingError(i); err != nil {
		return err
	}
	if !m.bridgeWanted(i, cfg) || !regularFile(bridgeMarker(m.Root, i)) {
		e := errs.Newf(errs.NotReady, "实例 %d 没有 arm64 执行桥，不按可写系统镜像开机，放不进 Google Play 商店", i).
			WithAdvice(fmt.Sprintf("先运行 modavd bridge %d install 装上执行桥，再补全商店", i))
		return errs.WithDetail(e, errs.Reason, PlayStoreReasonNoBridge)
	}
	return nil
}

func (m *Manager) runPlayStoreScript(ctx context.Context, i int, action string) (playStoreRun, error) {
	return m.playStoreBaseService().RunScript(ctx, i, action)
}

func (m *Manager) playStoreBaseService() *emuplaystore.Service {
	return &emuplaystore.Service{
		Root:                  m.Root,
		Log:                   m.Log,
		ADB:                   m.ADB,
		Shell:                 m.shell,
		RequireWindows:        requireWindows,
		Instance:              m.instance,
		StrictEngineAt:        func(i int, action string) (engine.Spec, error) { return strictEngineAt(m, i, action) },
		RequireBootableEngine: requireBootableEngine,
		RequireEngineFeature:  requireEngineFeature,
		NotCreated:            m.creationAttempt().RequireReady,
		BridgeError:           m.playStoreBridgeError,
		FilesReady:            func(dir string) bool { return playStoreFilesReady(dir) },
		LockBridgeOperation:   m.lockBridgeOperation,
		OverlayPendingError:   m.overlayPendingError,
		FindQemu:              func(i int) (host.Process, bool, error) { return playStoreFindQemu(m, i) },
		QemuWindowed:          qemuWindowed,
		StartBridgeLocked: func(ctx context.Context, i int, window bool) ([]string, error) {
			sr, err := playStoreStart(m, ctx, i, StartOptions{Window: window, bridgeLocked: true})
			if sr == nil {
				return nil, err
			}
			return sr.Warnings, err
		},
		StopInstance:            func(ctx context.Context, i int) ([]string, error) { return playStoreStop(m, ctx, i) },
		InstallerXNeedsRecovery: installerXNeedsRecovery,
	}
}

func (m *Manager) playStoreService() *emuplaystore.Service {
	s := m.playStoreBaseService()
	s.RunScriptOverride = func(ctx context.Context, i int, action string) (playStoreRun, error) {
		return playStoreScript(m, ctx, i, action)
	}
	return s
}

func (m *Manager) PlayStoreCheck(i int, action string) error {
	return m.playStoreService().Check(i, action)
}

func (m *Manager) PlayStore(ctx context.Context, i int, action string) (*PlayStoreResult, error) {
	return m.playStoreService().Run(ctx, i, action)
}

func (m *Manager) PlayStoreGSFID(ctx context.Context, i int) (*PlayStoreGSFIDResult, error) {
	return m.playStoreService().GSFID(ctx, i)
}

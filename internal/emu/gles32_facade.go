package emu

import (
	"context"
	"fmt"

	"modavd/internal/avd"
	"modavd/internal/emu/gles32"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/jsonord"
)

// Thin facade forwarding GLES 3.2 switch APIs to internal/emu/gles32.
const (
	gles32MetaKey          = gles32.MetaKey
	gles32ResultOn         = gles32.ResultOn
	gles32ResultOff        = gles32.ResultOff
	gles32ResultPendingOn  = gles32.ResultPendingOn
	gles32ResultPendingOff = gles32.ResultPendingOff
	gles32ResultReboot     = gles32.ResultReboot
	gles32ResultAlready    = gles32.ResultAlready
	gles32ResultNotWriting = gles32.ResultNotWriting
	GLES32ReasonNoBridge   = gles32.ReasonNoBridge
	GLES32PlayStoreNote    = gles32.PlayStoreNote
)

type GLES32Result = gles32.Result

// gles32Script is one run of the guest script (a hook for the tests).
var gles32Script = (*Manager).runGLES32Script

func gles32Record(meta *jsonord.Obj) bool { return gles32.Record(meta) }

func (m *Manager) gles32Wanted(i int) bool { return m.gles32Service().Wanted(i) }

func (m *Manager) setGLES32Wanted(i int, on bool) error { return m.gles32Service().SetWanted(i, on) }

func (m *Manager) gles32BridgeError(i int, cfg *avd.Ini) error {
	if !bridgeGuestSupported(cfg) {
		return errs.WithDetail(errs.New(errs.Unsupported, "arm64 客体没有「报告 GLES 3.2」这一项"),
			errs.Reason, PlayStoreReasonUnsupported)
	}
	if err := m.overlayPendingError(i); err != nil {
		return err
	}
	if !m.bridgeWanted(i, cfg) || !regularFile(bridgeMarker(m.Root, i)) {
		e := errs.Newf(errs.NotReady, "实例 %d 没有 arm64 执行桥，不按可写系统镜像开机，改不了它报的 GLES 版本", i).
			WithAdvice(fmt.Sprintf("先运行 modavd bridge %d install 装上执行桥，再开这个开关", i))
		return errs.WithDetail(e, errs.Reason, GLES32ReasonNoBridge)
	}
	return nil
}

func (m *Manager) runGLES32Script(ctx context.Context, i int, action string) (playStoreRun, error) {
	run, err := m.gles32BaseService().RunScript(ctx, i, action)
	return playStoreRun{Ran: run.Ran, Result: run.Result, Lines: run.Lines}, err
}

func (m *Manager) gles32BaseService() *gles32.Service {
	return &gles32.Service{
		Root:                m.Root,
		Log:                 m.Log,
		ADB:                 m.ADB,
		Shell:               m.shell,
		Instance:            m.instance,
		NotCreated:          m.creationAttempt().RequireReady,
		StrictEngine:        strictEngine,
		BridgeCheck:         m.gles32BridgeError,
		LockBridgeOperation: m.lockBridgeOperation,
		OverlayPendingError: m.overlayPendingError,
		FindQemu:            func(i int) (host.Process, bool, error) { return playStoreFindQemu(m, i) },
		QemuWindowed:        qemuWindowed,
		NotRunningErr:       playStoreNotRunning,
		StartBridgeLocked: func(ctx context.Context, i int, window bool) ([]string, error) {
			sr, err := playStoreStart(m, ctx, i, StartOptions{Window: window, bridgeLocked: true})
			if sr == nil {
				return nil, err
			}
			return sr.Warnings, err
		},
		StopInstance:            func(ctx context.Context, i int) ([]string, error) { return playStoreStop(m, ctx, i) },
		InstallerXNeedsRecovery: installerXNeedsRecovery,
		PlayStoreWanted:         m.playStoreWanted,
		ParseRun: func(out string) gles32.ScriptRun {
			r := parsePlayStoreRun(out)
			return gles32.ScriptRun{Ran: r.Ran, Result: r.Result, Lines: r.Lines}
		},
	}
}

func (m *Manager) gles32Service() *gles32.Service {
	s := m.gles32BaseService()
	s.RunScriptOverride = func(ctx context.Context, i int, action string) (gles32.ScriptRun, error) {
		r, err := gles32Script(m, ctx, i, action)
		return gles32.ScriptRun{Ran: r.Ran, Result: r.Result, Lines: r.Lines}, err
	}
	return s
}

func (m *Manager) GLES32Check(i int, action string) error {
	return m.gles32Service().Check(i, action)
}

func (m *Manager) GLES32(ctx context.Context, i int, action string) (*GLES32Result, error) {
	return m.gles32Service().Run(ctx, i, action)
}

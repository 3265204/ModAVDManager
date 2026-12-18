package emu

import (
	"context"
	"strings"
	"time"

	"modavd/internal/adb"
	emudisk "modavd/internal/emu/disk"
	emureclaim "modavd/internal/emu/reclaim"
	"modavd/internal/errs"
	"modavd/internal/host"
)

// Thin facade forwarding DiskReclaim APIs to internal/emu/reclaim.
const (
	reclaimTrimWait       = emureclaim.TrimWait
	reclaimTrimPoll       = emureclaim.TrimPoll
	reclaimLogcatLines    = emureclaim.LogcatLines
	reclaimCommandTimeout = emureclaim.CommandTimeout
	trimLogPending        = emureclaim.TrimLogPending
	trimLogDone           = emureclaim.TrimLogDone
	trimLogFailed         = emureclaim.TrimLogFailed
)

type (
	DiskReclaimOptions = emureclaim.Options
	DiskReclaimResult  = emureclaim.Result
	voldLine           = emureclaim.VoldLine
	trimLogState       = emureclaim.TrimLogState
	trimWaitResult     = emureclaim.TrimWaitResult
	reclaimHistory     = emureclaim.History
	reclaimStage       = emureclaim.Stage
	reclaimBar         = emureclaim.Bar
)

// Hooks for the tests in package emu (DiskReclaim without an emulator).
var (
	reclaimFindQemu = (*Manager).findQemu
	reclaimStart    = (*Manager).Start
	reclaimStop     = func(m *Manager, ctx context.Context, i int, expect *host.Process) ([]string, error) {
		sr, err := m.Stop(ctx, i, StopOptions{expect: expect})
		if err != nil {
			return nil, err
		}
		if sr.Method == "kept" {
			return sr.Warnings, errs.WithDetails(errs.Newf(errs.Busy,
				"ModAVD 实例 %d 在整理期间换了新的模拟器进程，没有关掉它", i),
				map[string]string{errs.Reason: "running"})
		}
		return sr.Warnings, m.waitQemuGone(ctx, i)
	}
	reclaimTrim      = (*Manager).DiskTrim
	reclaimWaitTrim  = (*Manager).waitTrimDone
	reclaimCompact   = (*Manager).diskCompact
	reclaimWindowed  = (*Manager).qemuWindowedOf
	reclaimMarker    = (*Manager).guestMarker
	reclaimPreflight = (*Manager).reclaimPreflight
	reclaimHasRoot   = func(m *Manager, ctx context.Context, i int) bool {
		res := m.su(ctx, i, "id -u", reclaimCommandTimeout)
		return res.Code == 0 && strings.TrimSpace(res.Out) == "0"
	}
	reclaimGuest = func(m *Manager, ctx context.Context, i int, command string) adb.Result {
		return m.shell(ctx, i, command, reclaimCommandTimeout)
	}
)

func parseVoldTrimLog(text string) []voldLine { return emureclaim.ParseVoldTrimLog(text) }

func trimLogStateOf(lines []voldLine, marker float64) (trimLogState, string) {
	return emureclaim.TrimLogStateOf(lines, marker)
}

func (m *Manager) reclaimHistoryPath(i int) string {
	return emureclaim.HistoryPath(m.Root, i)
}

func (m *Manager) reclaimBaseService() *emureclaim.Service {
	return &emureclaim.Service{
		Root:              m.Root,
		Log:               m.Log,
		RequireLifecycle:  requireLifecycle,
		Instance:          m.instance,
		NotCreated:        m.creationAttempt().RequireReady,
		RequireDiskEngine: requireDiskEngine,
		BootSettings:      m.bootSettings,
		BootEstimate:      func(i int) time.Duration { return m.bootProgressStore().Estimate(i) },
		WriteFileReplace:  writeFileReplace,
		NewRound:          newRound,
		FindQemu:          func(i int) (host.Process, bool, error) { return reclaimFindQemu(m, i) },
		Windowed:          func(i int, p host.Process) (bool, bool) { return reclaimWindowed(m, i, p) },
		HasRoot:           func(ctx context.Context, i int) bool { return reclaimHasRoot(m, ctx, i) },
		Start: func(ctx context.Context, i int, window, headless, noAutoTrim bool, progress func(Progress)) (*emureclaim.StartOutcome, error) {
			sr, err := reclaimStart(m, ctx, i, StartOptions{Window: window, Headless: headless, noAutoTrim: noAutoTrim, Progress: progress})
			if sr == nil {
				return nil, err
			}
			return &emureclaim.StartOutcome{Launched: sr.Launched, Qemu: sr.qemu, Launcher: sr.launcher, Warnings: sr.Warnings}, err
		},
		Stop: func(ctx context.Context, i int, expect *host.Process) ([]string, error) {
			return reclaimStop(m, ctx, i, expect)
		},
		WaitLauncherQemu: func(ctx context.Context, i int, launcher host.Process, onQemu func(context.Context, host.Process)) error {
			return m.waitLauncherQemu(ctx, startedBoot{index: i, launcher: launcher}, onQemu)
		},
		Trim: func(ctx context.Context, i int) (*emudisk.TrimResult, error) { return reclaimTrim(m, ctx, i) },
		Compact: func(ctx context.Context, i int, progress func(Progress)) (*emudisk.CompactOutcome, error) {
			return reclaimCompact(m, ctx, i, progress)
		},
		GuestShell:              func(ctx context.Context, i int, command string) adb.Result { return reclaimGuest(m, ctx, i, command) },
		InstallerXNeedsRecovery: installerXNeedsRecovery,
	}
}

func (m *Manager) reclaimService() *emureclaim.Service {
	s := m.reclaimBaseService()
	s.PreflightOverride = func(ctx context.Context, i int, willBoot bool) error { return reclaimPreflight(m, ctx, i, willBoot) }
	s.MarkerOverride = func(ctx context.Context, i int) (float64, bool) { return reclaimMarker(m, ctx, i) }
	s.WaitTrimOverride = func(ctx context.Context, i int, marker float64) trimWaitResult {
		return reclaimWaitTrim(m, ctx, i, marker)
	}
	return s
}

func (m *Manager) reclaimPreflight(ctx context.Context, i int, willBoot bool) error {
	return m.reclaimBaseService().Preflight(ctx, i, willBoot)
}

func (m *Manager) guestMarker(ctx context.Context, i int) (float64, bool) {
	return m.reclaimBaseService().GuestMarker(ctx, i)
}

func (m *Manager) waitTrimDone(ctx context.Context, i int, marker float64) trimWaitResult {
	return m.reclaimBaseService().WaitTrimDone(ctx, i, marker)
}

func (m *Manager) newReclaimBar(i int, running, noRoot bool, send func(Progress)) *reclaimBar {
	return m.reclaimBaseService().NewBar(i, running, noRoot, send)
}

func (m *Manager) DiskReclaim(ctx context.Context, i int, opt DiskReclaimOptions) (*DiskReclaimResult, error) {
	return m.reclaimService().Run(ctx, i, opt)
}

package emu

import (
	"context"
	"io"
	"time"

	"modavd/internal/emu/contract"
	emuoverlay "modavd/internal/emu/overlay"
	"modavd/internal/engine"
	"modavd/internal/host"
	"modavd/internal/logx"
	"modavd/internal/root"
)

// Thin facade forwarding boot-overlay APIs to internal/emu/overlay.
const (
	BootOverlayArg   = emuoverlay.BootOverlayArg
	overlayLogName   = emuoverlay.LogName
	overlayDoneCap   = emuoverlay.DoneCap
	overlayQemuGrace = emuoverlay.QemuGrace
)

type (
	overlayWindows = emuoverlay.Windows
	overlayWin     = emuoverlay.Win
	overlayMark    = emuoverlay.Mark
	windowKeeper   = emuoverlay.Keeper
	overlayHandle  = emuoverlay.Handle
	overlayIn      = emuoverlay.In
	overlayOut     = emuoverlay.Out
	overlayMachine = emuoverlay.Machine
	qemuID         = emuoverlay.QemuID
)

func init() {
	emuoverlay.HardCap = func() time.Duration { return DefaultBootTimeout + bootSetupCap }
	emuoverlay.BridgeScriptTimeout = func() time.Duration { return bridgeScriptTimeout }
}

// Hooks for tests in package emu (forwarded through overlayService).
var (
	overlayMarkWrite = func(m *Manager, i int, k overlayMark) error {
		return m.overlayBaseService().DefaultWriteMark(i, k)
	}
	spawnBootOverlay = func(m *Manager, i int, round string) (host.Process, error) {
		return m.overlayBaseService().DefaultSpawn(i, round)
	}
)

func newRound() string { return emuoverlay.NewRound() }

func setEnabledChecked(ops overlayWindows, w overlayWin, on bool, d time.Duration) (ok, timedOut, skipped bool) {
	return emuoverlay.SetEnabledChecked(ops, w, on, d)
}

func newWindowKeeper(m *Manager, i int, ops overlayWindows, log *logx.Logger, round string, self host.Process,
	guardian func(q host.Process) bool) *windowKeeper {
	return emuoverlay.NewKeeper(m.overlayService(), i, ops, log, round, self, guardian)
}

func (m *Manager) overlayBaseService() *emuoverlay.Service {
	return &emuoverlay.Service{
		Root:             m.Root,
		Log:              m.Log,
		LockPath:         m.lockPath,
		LockHeld:         m.lockHeld,
		WriteFileReplace: writeFileReplace,
		RotateLog:        rotateLog,
		ReadSetupMarker: func(i int) (emuoverlay.SetupMarkerView, bool) {
			mk, ok := m.readSetupMarker(i)
			return emuoverlay.SetupMarkerView{Round: mk.Round, Orientation: mk.Orientation}, ok
		},
		ReadReadyRound: func(i int) (string, bool) {
			rec, ok := m.readReady(i)
			return rec.Round, ok
		},
		ReadBridgeBoot: m.readBridgeBoot,
		ReadBootProgress: func(i int) (contract.BootProgressSnapshot, bool) {
			bar, ok := m.readBootProgress(i)
			return contract.BootProgressSnapshot{Round: bar.Round, Step: bar.Step, Done: bar.Done}, ok
		},
		BootSetupOf:     m.bootSetupOf,
		WatchRunningFor: m.watchRunningFor,
		FindQemu:        m.findQemu,
		BootProbe:       m.bootProbe,
		GuestBootID: func(ctx context.Context, i int) string {
			_, id, _ := m.guestBoot(ctx, i, false)
			return id
		},
		WindowProgramOf: m.windowProgramOf,
		IsNextEngine: func(i int) bool {
			kind, ok := instanceEngine(m.Root, i)
			return ok && kind == engine.Next
		},
		WindowTitle: func(i int) string {
			if in, err := m.instance(i); err == nil {
				return orText(in.Title, in.Name)
			}
			return ""
		},
	}
}

func (m *Manager) overlayService() *emuoverlay.Service {
	s := m.overlayBaseService()
	s.MarkWrite = func(i int, k overlayMark) error { return overlayMarkWrite(m, i, k) }
	s.Spawn = func(i int, round string) (host.Process, error) { return spawnBootOverlay(m, i, round) }
	return s
}

func (m *Manager) overlayMarkPath(i int) string { return m.overlayBaseService().MarkPath(i) }

func (m *Manager) readOverlayMark(i int) (overlayMark, bool) {
	return m.overlayBaseService().ReadMark(i)
}

func (m *Manager) writeOverlayMark(i int, k overlayMark) error {
	return m.overlayService().WriteMark(i, k)
}

func (m *Manager) removeOverlayMark(i int) error {
	return m.overlayBaseService().RemoveMark(i)
}

func (m *Manager) overlayMarkLock(i int) (*host.FileLock, bool) {
	return m.overlayBaseService().MarkLock(i)
}

func (m *Manager) recoverOverlayMark(i int, round string, ops overlayWindows) (int, bool) {
	return m.overlayService().RecoverMark(i, round, ops)
}

func (m *Manager) RecoverOverlay(i int) bool { return m.overlayService().Recover(i) }

func (m *Manager) startBootOverlay(i int, round string) *overlayHandle {
	return m.overlayService().Start(i, round)
}

// RunBootOverlay is `<exe> __bootoverlay <root> <i> <start pid> <start created> <round>` (Windows only).
func RunBootOverlay(args []string, w io.Writer) int {
	return emuoverlay.RunBootOverlay(args, w, func(r *root.Root, log *logx.Logger) *emuoverlay.Service {
		return New(r, log).overlayService()
	})
}

package emu

import (
	"context"
	"io"
	"time"

	"modavd/internal/adb"
	"modavd/internal/emu/contract"
	emuoverlay "modavd/internal/emu/overlay"
	emuwatch "modavd/internal/emu/watch"
	"modavd/internal/engine"
	"modavd/internal/host"
	"modavd/internal/instsettings"
	"modavd/internal/logx"
	"modavd/internal/root"
)

// Thin facade forwarding boot watch, host sample watch, and resource file watch
// APIs to internal/emu/watch.
const (
	BootWatchArg                  = emuwatch.BootWatchArg
	overlayOnlyArg                = emuwatch.OverlayOnlyArg
	bootWatchLogName              = emuwatch.LogName
	bootWatchLogMax               = emuwatch.LogMax
	guestBootTimeout              = emuwatch.GuestBootTimeout
	bootWatchReregisterAfter      = emuwatch.ReregisterAfter
	guestBootScript               = emuwatch.GuestBootScript
	bootWatchMemorySampleInterval = emuwatch.MemorySampleInterval
	bootWatchMemoryInterval       = emuwatch.MemoryInterval
	bootWatchMemoryChange         = emuwatch.MemoryChange
	resWatchTimeout               = emuwatch.ResWatchTimeout
)

type (
	bootRecord = contract.BootRecord
	watchInfo  = emuwatch.WatchInfo
)

// Test hooks kept in package emu and bridged live into internal/emu/watch.
var (
	guestBootRead         func(i int, reregister bool) (booted bool, bootID string, missing bool)
	bootWatchArgv         = emuwatch.Argv
	processMemory         = host.GetProcessMemory
	systemMemory          = host.GetSystemMemory
	shareDefaultAdbServer = adb.ShareWithDefaultServer
	privateServerIdentity = func(m *Manager) (starts uint64, pid uint32) {
		if m.ADB == nil {
			return 0, 0
		}
		return m.ADB.ServerStarts(), m.ADB.ServerPID()
	}
	scriptServerUp     = func(m *Manager) (bool, error) { return m.ADB.ScriptServerUp() }
	ensureScriptServer = func(ctx context.Context, m *Manager) (bool, error) {
		return m.ADB.EnsureScriptServer(ctx, scriptServerWait)
	}
	shareScriptServer = func(ctx context.Context, m *Manager, console int) (bool, error) {
		return m.ADB.ShareWithScriptServer(ctx, console)
	}
)

func init() {
	watchStartHook = func(m *Manager, ctx context.Context, i int, q host.Process) (float64, int, error) {
		res, err := m.Start(ctx, i, StartOptions{watchQemu: &q})
		if err != nil {
			return 0, 0, err
		}
		return res.TotalSeconds, len(res.Warnings), nil
	}
	watchRecoverHook = func(m *Manager, i int) { m.RecoverOverlay(i) }
	watchMarkHook = func(m *Manager, i int) (emuoverlay.Mark, bool) { return m.readOverlayMark(i) }
	defaultArgv := bootWatchArgv
	emuwatch.Argv = func(rootDir string, i int, q host.Process) ([]string, error) {
		if bootWatchArgv == nil {
			return defaultArgv(rootDir, i, q)
		}
		return bootWatchArgv(rootDir, i, q)
	}
	emuwatch.ProcessMemory = func(p host.Process) (host.ProcessMemory, error) { return processMemory(p) }
	emuwatch.SystemMemory = func() (host.SystemMemory, error) { return systemMemory() }
	emuwatch.ShareDefaultAdbServer = func(ctx context.Context, console int) (bool, error) {
		return shareDefaultAdbServer(ctx, console)
	}
}

// Hooks set in init so watchService does not statically reference Start/overlay (avoids init cycles).
var (
	watchStartHook   func(m *Manager, ctx context.Context, i int, q host.Process) (float64, int, error)
	watchRecoverHook func(m *Manager, i int)
	watchMarkHook    func(m *Manager, i int) (emuoverlay.Mark, bool)
)

func (m *Manager) watchService() *emuwatch.Service {
	var guestRead func(int, bool) (bool, string, bool)
	if guestBootRead != nil {
		guestRead = func(i int, reregister bool) (bool, string, bool) {
			return guestBootRead(i, reregister)
		}
	}
	return &emuwatch.Service{
		Root:              m.Root,
		Log:               m.Log,
		ADB:               m.ADB,
		LockPath:          m.lockPath,
		LockHeld:          m.lockHeld,
		Stopping:          m.stopping,
		Wait:              m.Wait,
		SpawnBootProcess:  spawnBootProcess,
		ReadOverlayMark:   func(i int) (emuoverlay.Mark, bool) { return watchMarkHook(m, i) },
		RecoverOverlay:    func(i int) { watchRecoverHook(m, i) },
		ReadStoppedQemu:   m.readStoppedQemu,
		OpenLogFile:       openLogFile,
		NewestEmulatorLog: m.newestEmulatorLog,
		StartForWatch: func(ctx context.Context, i int, q host.Process) (float64, int, error) {
			return watchStartHook(m, ctx, i, q)
		},
		PushGuestScript: m.pushGuestScript,
		Shell:           m.shell,
		GuestBootRead:   guestRead,
		ServerIdentity:  func() (uint64, uint32) { return privateServerIdentity(m) },
		ScriptServerUp:  func() (bool, error) { return scriptServerUp(m) },
		EnsureScriptSrv: func(ctx context.Context) (bool, error) { return ensureScriptServer(ctx, m) },
		ShareScriptSrv:  func(ctx context.Context, console int) (bool, error) { return shareScriptServer(ctx, m, console) },
	}
}

func rotateLog(path string, max int64)         { contract.RotateLog(path, max) }
func parseGuestBoot(out string) (bool, string) { return emuwatch.ParseGuestBoot(out) }
func isUUID(s string) bool                     { return contract.IsBootID(s) }
func shortBootID(id string) string             { return emuwatch.ShortBootID(id) }
func resWatchReport(i int, started, status string) (bool, string) {
	return emuwatch.ResWatchReport(i, started, status)
}

func RunBootWatch(args []string, w io.Writer) int {
	return emuwatch.RunBootWatch(args, w, func(r *root.Root, log *logx.Logger) *emuwatch.Service {
		return New(r, log).watchService()
	})
}

func (m *Manager) guestBoot(ctx context.Context, i int, reregister bool) (bool, string, bool) {
	return m.watchService().GuestBoot(ctx, i, reregister)
}
func (m *Manager) bootRecordPath(i int) string { return m.watchService().BootRecordPath(i) }
func (m *Manager) readBootRecord(i int) (bootRecord, bool) {
	return m.watchService().ReadBootRecord(i)
}
func (m *Manager) writeBootRecord(i int, r bootRecord) { m.watchService().WriteBootRecord(i, r) }
func (m *Manager) removeBootRecord(i int)              { m.watchService().RemoveBootRecord(i) }
func (m *Manager) startBootWatch(i int, q host.Process, kind engine.Kind) {
	m.watchService().StartBootWatch(i, q, kind)
}
func (m *Manager) watchInfoPath(i int) string             { return m.watchService().WatchInfoPath(i) }
func (m *Manager) writeWatchInfo(i int, w watchInfo)      { m.watchService().WriteWatchInfo(i, w) }
func (m *Manager) removeWatchInfo(i int, me host.Process) { m.watchService().RemoveWatchInfo(i, me) }
func (m *Manager) readWatchInfo(i int) (watchInfo, bool)  { return m.watchService().ReadWatchInfo(i) }
func (m *Manager) watchRunningFor(i int, q host.Process) bool {
	return m.watchService().WatchRunningFor(i, q)
}
func (m *Manager) watchStartLock(i int) (*host.FileLock, error) {
	return m.watchService().WatchStartLock(i)
}
func (m *Manager) setupResWatch(ctx context.Context, i int, settings instsettings.Settings) {
	m.watchService().SetupResWatch(ctx, i, settings)
}

// bootWatch wraps emuwatch.BootWatch for existing package-emu tests that build &bootWatch{m: m, i: i, q: q}.
type bootWatch struct {
	m     *Manager
	i     int
	q     host.Process
	inner *emuwatch.BootWatch
}

func (w *bootWatch) ensure() *emuwatch.BootWatch {
	if w.inner == nil {
		w.inner = &emuwatch.BootWatch{S: w.m.watchService(), I: w.i, Q: w.q}
	} else {
		w.inner.S = w.m.watchService()
		w.inner.I = w.i
		w.inner.Q = w.q
	}
	return w.inner
}

func (w *bootWatch) watchOverlayMarks(ctx context.Context, every time.Duration) {
	w.ensure().WatchOverlayMarks(ctx, every)
}
func (w *bootWatch) shareDefaultAdb(ctx context.Context, ticks <-chan time.Time) {
	w.ensure().ShareDefaultAdb(ctx, ticks)
}
func (w *bootWatch) shareDefaultAdbOnce(ctx context.Context) bool {
	return w.ensure().ShareDefaultAdbOnce(ctx)
}
func (w *bootWatch) scriptServerOnce(ctx context.Context) { w.ensure().ScriptServerOnce(ctx) }
func (w *bootWatch) tick(ctx context.Context, now time.Time) {
	w.ensure().Tick(ctx, now)
}

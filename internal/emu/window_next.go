package emu

import (
	"context"
	"time"

	"modavd/internal/avd"
	"modavd/internal/emu/windowproc"
	"modavd/internal/engine"
	"modavd/internal/host"
	"modavd/internal/windowrec"
)

const (
	windowProgramName     = windowrec.ProgramName
	windowProgramExitWait = windowproc.ExitWait
	windowProgramShowWait = windowproc.ShowWait
)

type windowRecord = windowrec.Record

func (m *Manager) windowProcess() *windowproc.Service {
	return windowproc.New(windowproc.Dependencies{
		Root: m.Root, Log: m.Log, EngineEnv: func(i int) ([]string, error) { return m.emulatorEnv(engine.Next, i, m.Root.ShaderCacheDir()) },
		LockWindow: func(ctx context.Context, i int, wait time.Duration) (*host.FileLock, error) {
			return m.lock(ctx, i, "window", wait, "正在打开窗口")
		},
		BootIdentity: m.windowBootIdentity, WriteAtomic: writeFileReplace,
	}, windowproc.ProcessOps{
		Find: windowProgramFind, Image: windowProgramImagePath, Command: windowProgramCommandLine, Wait: windowProgramWaited,
		Kill: windowProgramKill, Exited: windowProgramExited, ExitCode: windowProgramExitCode, Alive: windowProgramAlive,
		Spawn: windowProgramSpawn, Shown: windowProgramWindowsShown,
	}, windowProgramStartWait, windowProgramWindowGrace)
}

func (m *Manager) windowRecordPath(i int) string { return windowrec.Path(m.Root, i) }
func (m *Manager) removeWindowRecord(i int)      { m.windowProcess().Remove(i) }
func (m *Manager) windowProgramOf(i int, q *host.Process) (host.Process, bool) {
	return m.windowProcess().Find(i, q)
}
func (m *Manager) windowProgramCheck(i int, q *host.Process) (host.Process, windowRecord, error) {
	return m.windowProcess().Check(i, q)
}
func (m *Manager) startWindowProgram(ctx context.Context, in *avd.Instance, q host.Process) (host.Process, bool) {
	return m.windowProcess().Start(ctx, in, q)
}
func (m *Manager) settleWindowProgram(i int, q host.Process, d time.Duration, verified func()) {
	m.windowProcess().Settle(i, q, d, verified)
}
func (m *Manager) windowProgramWindowClosing(i int, q host.Process) bool {
	return m.windowProcess().Closing(i, q)
}

// windowBootIdentity is what a window program of engine process q is recorded as belonging
// to: the setup marker's identity when it names q (the launcher the window was started next
// to, or qemu itself), else q's own (when a running instance is adopted or its window
// attached, q is the qemu startFindQemu handed over).
func (m *Manager) windowBootIdentity(i int, q host.Process) windowrec.Record {
	if mk, ok := m.readSetupMarker(i); ok {
		sameLauncher := mk.EmulatorPID != 0 && mk.EmulatorPID == q.PID && mk.EmulatorCreated == q.Created
		if sameLauncher || mk.matches(q) {
			return windowrec.Record{QemuPID: mk.QemuPID, QemuCreated: mk.QemuCreated,
				EmulatorPID: mk.EmulatorPID, EmulatorCreated: mk.EmulatorCreated}
		}
	}
	return windowrec.Record{QemuPID: q.PID, QemuCreated: q.Created}
}

// The process side of the window program, replaceable by tests (which use a fake process table
// instead of starting anything).
var (
	windowProgramFind        = host.FindProcess
	windowProgramImagePath   = func(p host.Process) (string, error) { return p.ImagePath() }
	windowProgramCommandLine = func(p host.Process) ([]string, error) { return p.CommandLine() }
	windowProgramWaited      = func(p host.Process, d time.Duration) bool { return p.Wait(d) }
	windowProgramKill        = host.KillTree
	windowProgramExited      = func(p host.Process, d time.Duration) bool { return p.Wait(d) }
	windowProgramExitCode    = func(p host.Process) (uint32, bool) { return p.ExitCode() }
	windowProgramAlive       = func(p host.Process) bool { return p.Alive() }
)

// windowProgramSpawn starts the window program (a variable for the tests).
var windowProgramSpawn = func(exe string, args []string, opt host.StartOptions) (host.Process, error) {
	return host.StartOrphan(exe, args, opt)
}

var (
	windowProgramStartWait   = windowproc.DefaultStartWait
	windowProgramWindowGrace = windowproc.DefaultWindowGrace
)

// bootWindowClosingFor: bootWindowClosing of the engine's window for instance i. The classic engine's
// qemu window keeps its own event; the new engine's window belongs to the window program.
func (m *Manager) bootWindowClosingFor(i int, q host.Process) bool {
	if k, ok := instanceEngine(m.Root, i); ok && k == engine.Next {
		return m.windowProgramWindowClosing(i, q)
	}
	return bootWindowClosing(q)
}

// attachWindow starts the window program of running instance i when it has none (a no-op when it
// already has one or the engine is not the new one). It returns the window program process when one
// runs afterwards.
func (m *Manager) attachWindow(ctx context.Context, in *avd.Instance, q host.Process) (host.Process, bool) {
	if in.Engine != engine.Next {
		return host.Process{}, false
	}
	return m.startWindowProgram(ctx, in, q)
}

// windowTargetOf is the process whose windows belong to instance i running qemu p: qemu itself for
// the classic engine, the window program for the new one. windowed: it has a window now. known=false
// when that cannot be told.
func (m *Manager) windowTargetOf(i int, p host.Process) (pid uint32, windowed, known bool) {
	if k, ok := instanceEngine(m.Root, i); ok && k == engine.Next {
		wp, ok := m.windowProgramOf(i, &p)
		return wp.PID, ok, true
	}
	w, known := qemuWindowed(p)
	return p.PID, w, known
}

// windowsShownOf / setWindowsVisibleOf: the window API of instance i's target process.
func (m *Manager) windowsShownOf(i int, pid uint32) (bool, int, error) {
	if k, ok := instanceEngine(m.Root, i); ok && k == engine.Next {
		return windowProgramWindowsShown(pid)
	}
	return emulatorWindowsShown(pid)
}

func (m *Manager) setWindowsVisibleOf(i int, pid uint32, visible bool) (int, error) {
	if k, ok := instanceEngine(m.Root, i); ok && k == engine.Next {
		return setWindowProgramWindowsVisible(pid, visible)
	}
	return setEmulatorWindowsVisible(pid, visible)
}

// The window APIs above, replaceable by tests.
var (
	windowProgramWindowsShown      = host.WindowProgramWindowsShown
	setWindowProgramWindowsVisible = host.SetWindowProgramWindowsVisible
)

package emu

import (
	"modavd/internal/emu/bridgeboot"
	"modavd/internal/emu/contract"
	emuoverlay "modavd/internal/emu/overlay"
	"modavd/internal/host"
)

const (
	bridgeTaskLock = bridgeboot.TaskLock
	bridgeBootLock = bridgeboot.RestartLock
)

type bridgeBootContextKey struct{}
type bridgeBootState = contract.BridgeBootState

// The Manager retains the overlay and rollback references shared with Start and
// bridge recovery. Only bridgeboot.Task publishes status or takes the restart lock.
type bridgeBoot struct {
	m *Manager
	i int
	*bridgeboot.Task
	overlay      *overlayHandle
	backupLock   *host.FileLock
	confirmQemu  *host.Process
	releaseClose func()
}

func (m *Manager) bridgeBootStore() bridgeboot.Store {
	return bridgeboot.Store{Root: m.Root, Log: m.Log, WriteAtomic: writeFileReplace,
		TaskHeld: func(i int) bool { return m.lockHeld(i, bridgeTaskLock) }}
}

func (m *Manager) newBridgeBoot(i int, state bridgeBootState, forward func(Progress)) *bridgeBoot {
	job := bridgeboot.New(i, m.bridgeBootStore(), state, forward,
		func() (*host.FileLock, bool, error) { return m.tryOperationLock(i, bridgeBootLock) },
		func() (bool, error) { _, running, err := m.qemuOf(i); return running, err })
	return &bridgeBoot{m: m, i: i, Task: job}
}

func (m *Manager) bridgeBootPath(i int) string                  { return m.bridgeBootStore().Path(i) }
func (m *Manager) readBridgeBoot(i int) (bridgeBootState, bool) { return m.bridgeBootStore().Read(i) }
func (m *Manager) clearBridgeBoot(i int)                        { m.bridgeBootStore().Clear(i) }

// A create, a boot watch, and the task's child boots do not take a second task lock.
func ownsBridgeTask(opt StartOptions) bool {
	return opt.bridgeBoot == nil && opt.watchQemu == nil && !opt.bridgeLocked && !opt.creating
}

func (b *bridgeBoot) restart() error {
	if b == nil {
		return nil
	}
	return b.Task.Restart()
}

func (b *bridgeBoot) setUp() {
	if b != nil {
		b.Task.SetUp()
	}
}

// A verification boot belongs to this task even after it publishes ready.
// Keep its process-specific close signal alive until verification finishes.
func (b *bridgeBoot) keepCloseEvent(q host.Process) {
	if b == nil {
		return
	}
	release := retainBootCloseEvent(q)
	if b.releaseClose != nil {
		b.releaseClose()
	}
	b.releaseClose = release
}

// finish ends the task (the start that owns it returns res, err): the boot screen gives the windows back now, and a
// stop is no longer busy.
func (b *bridgeBoot) finish(res *StartResult, err error) {
	if b.releaseClose != nil {
		b.releaseClose()
	}
	if b.backupLock != nil {
		b.m.discardUnusedBridgeBackup(b.i)
		b.backupLock.Unlock()
	}
	b.m.clearBridgeBoot(b.i)
	defer func() {
		b.overlay.Release()
		b.Task.ReleaseRestart()
	}()
	if err == nil && res != nil {
		b.overlay.Confirm(emuoverlay.ConfirmWait)
		b.Task.Complete(res.TotalSeconds)
	}
}

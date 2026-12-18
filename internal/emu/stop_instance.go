package emu

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"slices"
	"time"

	"modavd/internal/avd"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/root"
)

func (m *Manager) readStoppedQemu(i int) bootRecord {
	f, err := root.OpenShared(m.stoppedQemuPath(i))
	if err != nil {
		return bootRecord{}
	}
	defer f.Close()
	const maxBytes = 1024
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	var r bootRecord
	if err != nil || len(b) > maxBytes || json.Unmarshal(b, &r) != nil {
		return bootRecord{}
	}
	return r
}

func (m *Manager) recordStoppedQemu(i int, q host.Process) bool {
	r := bootRecord{QemuPID: q.PID, QemuCreated: q.Created}
	if !r.Names(q) {
		return false
	}
	b, err := json.Marshal(r)
	return err == nil && writeFileReplace(m.stoppedQemuPath(i), b, "stop") == nil
}

func (m *Manager) bootStopped(i int, q host.Process) bool {
	return q.PID != 0 && q.Created != 0 && m.readStoppedQemu(i).Names(q) && (m.stopping(i) || !q.Alive())
}

// waitStartingQemu polls find every poll, for up to wait, while starting() says a start holds the start lock.
// found: its qemu appeared. stillStarting: no qemu, and the start lock is still held at the end; false when the start
// let go without one (it failed, or was canceled before launching), so the instance is simply offline. A cancel ends
// the wait with errs.Canceled.
func waitStartingQemu(ctx context.Context, wait, poll time.Duration, find func() (host.Process, bool, error),
	starting func() bool) (p host.Process, found, stillStarting bool, err error) {
	deadline := time.Now().Add(wait)
	for {
		if p, ok, err := find(); err != nil {
			return host.Process{}, false, false, err
		} else if ok {
			return p, true, false, nil
		}
		if !starting() {
			// A start that launched qemu and then failed leaves it running (a cancel never ends qemu): look once
			// more, it may have appeared between the two checks.
			p, ok, err := find()
			return p, ok, false, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return host.Process{}, false, true, nil
		}
		select {
		case <-ctx.Done():
			return host.Process{}, false, true, ctxErr(ctx)
		case <-time.After(min(poll, left)):
		}
	}
}

// unregisteredLauncherOf: no qemu is registered for i, but the setup marker of this round names a launcher
// (emulator.exe: PID and creation time) that is still alive. Only that recorded identity is looked at, never a
// process name; a launcher that is gone (or whose PID now names another process) is none. Stop and StopTargets share
// this one judgement of "it may still be running".
func (m *Manager) unregisteredLauncherOf(i int) (host.Process, bool) {
	mk, ok := m.readSetupMarker(i)
	if !ok || mk.EmulatorPID == 0 || mk.EmulatorCreated == 0 {
		return host.Process{}, false
	}
	p := host.Process{PID: mk.EmulatorPID, Created: mk.EmulatorCreated}
	if !p.Alive() {
		return host.Process{}, false
	}
	return p, true
}

// unregisteredLauncher: no qemu is registered for i, but the launcher recorded by this round's setup marker is still
// alive. Its qemu may register yet, so the shutdown state is unknown and already_offline would be a lie (this is the
// case the create cleanup runs into when it is canceled between the launcher starting and qemu registering).
func (m *Manager) unregisteredLauncher(i int) error {
	p, ok := m.unregisteredLauncherOf(i)
	if !ok {
		return nil
	}
	return errs.Newf(errs.Timeout, "实例 %d 的启动器（pid %d）还在运行，但 qemu 没登记，关机状态不确定", i, p.PID).
		WithAdvice("等启动器退出后再试；它退出后实例会自己关机")
}

// justLaunched: qemu p, found while waiting for a start that began waiting at waitStarted, is that start's freshly
// launched one. The start holds the boot lock from just before the launch until sys.boot_completed (booting), and a
// qemu launched during the wait was created after it began (2 s of slack for the clocks of the snapshot).
func justLaunched(p host.Process, waitStarted time.Time, booting bool) bool {
	if booting {
		return true
	}
	at := p.StartedAt()
	return !at.IsZero() && !at.Before(waitStarted.Add(-2*time.Second))
}

// StopTargets is a sorted snapshot of this root's running instances and instances
// busy with creation, a bridge task's restart or a launcher that is still alive
// without a registered qemu, including gaps without qemu. The process scan,
// metadata, locks and the launcher identity need no adb: List would start the
// private server and ask each instance, up to 5 s out of a 30 s shutdown budget.
func (m *Manager) StopTargets(ctx context.Context) ([]int, error) {
	if err := requireLifecycle(); err != nil {
		return nil, err
	}
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	insts, err := avd.List(m.Root)
	if err != nil {
		return nil, err
	}
	indexes := make([]int, len(insts))
	for k, in := range insts {
		indexes[k] = in.Index
	}
	procs, err := m.qemus(indexes)
	if err != nil {
		return nil, err
	}
	targets := make([]int, 0, len(indexes))
	for _, i := range indexes {
		if _, ok := procs[i]; !ok {
			if state, _, _ := m.creationAttempt().State(i); state != creationCreating && !m.lockHeld(i, bridgeBootLock) {
				// Same judgement as Stop's unregisteredLauncher: a launcher that is still alive may register its
				// qemu yet, so the instance is a target and Stop reports the real (uncertain) result.
				_, alive := m.unregisteredLauncherOf(i)
				// A window program left running without its engine is stopped too.
				_, windowed := m.windowProgramOf(i, nil)
				if !alive && !windowed {
					continue
				}
			}
		}
		targets = append(targets, i)
	}
	slices.Sort(targets)
	return slices.Compact(targets), nil
}

func (m *Manager) stoppedQemuPath(i int) string {
	return filepath.Join(m.Root.AvdHome(), "."+root.AvdName(i)+".last-stop")
}

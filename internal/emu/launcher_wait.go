package emu

import (
	"context"
	"time"

	"modavd/internal/emu/bootwait"
	"modavd/internal/engine"
	"modavd/internal/host"
)

// startedBoot is one boot this process launched: how to recognize it later.
type startedBoot struct {
	index    int
	qemu     host.Process // the qemu this round launched or saw
	launcher host.Process // the emulator.exe this round started, named until qemu registers
}

// names: q is the process of this boot. A recorded qemu is the same judgement Stop uses for one boot
// (differentBootProcess). Only the launcher recorded: q is its child and not older than it, as setupMarker.matches
// judges a marker written at the launch.
func (b startedBoot) names(q host.Process) bool {
	if q.PID == 0 || q.Created == 0 {
		return false
	}
	if b.qemu.PID != 0 {
		return !differentBootProcess(b.qemu, q)
	}
	return b.launcher.PID != 0 && b.launcher.Created != 0 && q.PPID == b.launcher.PID && q.Created >= b.launcher.Created
}

// bootLauncherAlive and bootKillTree are how a launcher that never registered its qemu is judged and ended; tests
// replace them.
var (
	bootLauncherAlive = func(p host.Process) bool { return p.Alive() }
	bootKillTree      = host.KillTree
)

// waitLauncherQemu waits (bounded) for the qemu the launcher of b starts, and hands it to stop only when the
// registration names it as that launcher's child (startedBoot.names): never a stop of whatever runs as the
// instance now. A launcher that registers none is ended by its own tree after the wait; the returned error is
// that kill's. Whether stop ended the qemu is the stop's own to report.
func (m *Manager) waitLauncherQemu(ctx context.Context, b startedBoot, stop func(context.Context, host.Process)) error {
	deadline := time.Now().Add(startingQemuWait)
	stopRegistered := func() bool {
		q, running, err := m.qemuOf(b.index)
		if err != nil || !running || !b.names(q) {
			return false
		}
		stop(ctx, q)
		return true
	}
	for {
		if stopRegistered() {
			return nil
		}
		if !bootLauncherAlive(b.launcher) {
			// The launcher may have started qemu and exited between the scan and the liveness check.
			stopRegistered()
			return nil
		}
		if time.Now().After(deadline) {
			return bootKillTree(b.launcher)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(startingQemuPoll):
		}
	}
}

// A managed shutdown or window-close request cancels both the boot probe and setup. An ordinary
// process exit during waitBoot follows its existing adoption/relaunch rules.
func (m *Manager) watchBootProcess(ctx context.Context, i int, q host.Process, cancel context.CancelCauseFunc, setup bool) {
	if q.PID == 0 || q.Created == 0 {
		return
	}
	go func() {
		for {
			if m.bootStopped(i, q) {
				cancel(errBootStopped)
				return
			}
			// The classic window's close event is cheap to poll here. The new engine's window
			// program is checked by the boot wait (once a second) and after qemu exits, not
			// four times a second.
			if k, ok := instanceEngine(m.Root, i); !ok || k != engine.Next {
				if bootWindowClosing(q) {
					cancel(errBootClosing)
					return
				}
			}
			if !q.Alive() {
				if setup {
					cancel(nil)
				}
				return
			}
			if !sleepOrDone(ctx, 250*time.Millisecond) {
				return
			}
		}
	}()
}

func differentBootProcess(old, now host.Process) bool { return bootwait.DifferentProcess(old, now) }

// A scan can supply a missing identity, but a replacement process cannot
// finish setup on behalf of the one that booted.
func qemuAfterSetup(old, now host.Process, found bool) (host.Process, bool) {
	if found {
		if differentBootProcess(old, now) {
			return old, true
		}
		if old.Created == 0 {
			return now, false
		}
	}
	return old, !old.Alive()
}

// errAdoptedGone is the cause of waitBoot's error when the qemu it adopted exited before Android was up.

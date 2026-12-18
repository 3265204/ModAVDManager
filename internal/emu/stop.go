package emu

import (
	"context"
	"fmt"
	"os"
	"time"

	"modavd/internal/emu/shutdown"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/logx"
)

// stopBudget is the worst case of every stop path, counted from the first look for qemu (see the shutdown constants
// in manager.go; the caller in AUTO-MAS gives close 30 s in all).
const stopBudget = shutdown.Budget

// guestShutdownCommand asks Android to shut down through its framework (see the header comment).
const guestShutdownCommand = "svc power shutdown"

// guestShutdownProbe is the look at the guest after a shutdown command that came back with 0 (gracefulShutdown): the
// two properties Android's shutdown sets, labeled (adb trims the output, so position says nothing about an empty one),
// and a last line that says the shell ran to the end. sys.shutdown.requested is set by the ShutdownThread as it begins
// (before the shutdown broadcast), sys.powerctl at its low-level shutdown, which hands over to init; both are cleared
// by the next boot. Readable as shell, no su.
const guestShutdownProbe = shutdown.ProbeCommand

const shutdownProbeEnd = shutdown.ProbeEnd

// shutdownProbeTimeout bounds guestShutdownProbe (it is answered in tens of ms by a guest that runs normally); it
// counts against the graceful window, which stays within gracefulDeadline.
const shutdownProbeTimeout = shutdown.ProbeTimeout

// guestHomeCommand presses HOME unless nothing or the home screen is in front (the top resumed activity is the home
// activity's package), and says which: "app" when it pressed it, "home" when not.
const guestHomeCommand = `home=$(cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.HOME | tail -n 1); ` +
	`top=$(dumpsys activity activities | grep -m 1 topResumedActivity); ` +
	`case "$top" in ""|*=null*|*" ${home%%/*}/"*) echo home ;; *) input keyevent KEYCODE_HOME && echo app ;; esac`

// An extra "dldisk" line indicates a download disk to release before sync (both engines have one now).
const guestHomeScript = downloadDiskProbe + guestHomeCommand

// startingQemuWait / startingQemuPoll: how long and how often a stop looks for the qemu of a start that holds the
// start lock but has not launched it yet. homeWait: how long an app sent home gets before the sync (see the header
// comment). Variables for tests.
var (
	startingQemuWait = 10 * time.Second
	startingQemuPoll = 500 * time.Millisecond
	homeWait         = shutdown.DefaultPolicy().HomeWait
	// shutdownResends is how many times gracefulShutdown sends the shutdown command again when the guest took no
	// notice of it, shutdownResendGap how long it waits before each (ModAVD/ModAVD#320). Both inside the graceful
	// window, so no limit moves.
	shutdownResends   = shutdown.DefaultPolicy().Resends
	shutdownResendGap = shutdown.DefaultPolicy().ResendGap
	// shutdownResendMinLeft is the least that must be left of the window for a resend to go out after the pause.
	shutdownResendMinLeft = shutdown.DefaultPolicy().ResendMinLeft
)

// stopOpsOf builds the side effects of a stop on qemu p (Manager.stopOpsFor); a variable so a test can drive Stop
// without an emulator.
var stopOpsOf = (*Manager).stopOpsFor

// CancelStartForStop interrupts the manager's start with the same cause as
// a stop seen by the boot watcher. The boot must not add setup advice that
// assumes the emulator will keep running.
func CancelStartForStop(cancel context.CancelCauseFunc) {
	cancel(errBootStopped)
}

func bridgeRestartBusy(i int) error {
	return errs.WithDetail(errs.Newf(errs.Busy, "ModAVD 实例 %d 正在为执行桥重新开机，稍后再关", i), errs.Reason, "starting")
}

// CheckBridgeRestart lets the manager reject a stop before creating a job,
// even while the bridge itself holds the stop lock. Progress is best effort.
// Stop must still acquire the restart lock before calling BeforeShutdown.
func (m *Manager) CheckBridgeRestart(i int) error {
	if state, ok := m.readBridgeBoot(i); ok && state.Restarting && m.lockHeld(i, bridgeBootLock) {
		return bridgeRestartBusy(i)
	}
	return nil
}

// Stop shuts instance i down (see StopResult.Method). Stopping an offline instance is not an error, but stopping one
// whose start has not launched qemu yet is errs.Busy (see shutdown.WaitStartingQemu). errs.Internal when Windows refuses to
// end qemu (see qemuNotEnded). An external stop of a creating instance is errs.Busy unless CancelCreate is explicit;
// Force only selects the shutdown method. While the execution bridge's startup task restarts the instance (from its
// first restart until the task ends, bridgeboot.go) a stop that is not the task's own is errs.Busy, Force or not;
// before that the instance is stopped as usual, and the task then gives up its restart.
func (m *Manager) Stop(ctx context.Context, i int, opt StopOptions) (*StopResult, error) {
	if err := requireLifecycle(); err != nil {
		return nil, err
	}
	in, err := m.instance(i)
	if err != nil {
		return nil, err
	}
	m.RecoverOverlay(i) // a boot screen that is gone must not leave the windows disabled (overlay.go)
	c := &logx.Collector{}
	mm := m.withLog(c.Sink())
	l, err := mm.lock(ctx, i, "stop", stopLockWait, "正由另一次关闭在关")
	if err != nil {
		return nil, err
	}
	defer l.Unlock()

	// Check after taking the stop lock: a creation may have begun while we waited for another stop.
	state, _, _ := mm.creationAttempt().State(i)
	creating := state == creationCreating && !opt.creating
	if creating && !opt.CancelCreate {
		return nil, errs.WithDetails(errs.Newf(errs.Busy, "ModAVD 实例 %d 正在新建（后台开机做初始化），不能关机", i).
			WithAdvice(fmt.Sprintf("等新建做完；进度用 modavd status 查看；确实要打断请用 modavd stop %d --cancel-create", i)), map[string]string{errs.Reason: "locked", errs.Lock: "create"})
	}
	if creating {
		if err := mm.creationAttempt().RequestCancelLocked(i); err != nil {
			return nil, errs.Wrap(errs.Internal, err, "请求取消新建失败")
		}
	}
	task, _ := ctx.Value(bridgeBootContextKey{}).(*bridgeBoot)
	if !creating && (task == nil || task.i != i) {
		// The bridge's startup task relaunches qemu after its own shutdown. Hold its restart lock through the whole stop,
		// so a task that has not restarted yet does not (bridgeBoot.restart). Do not wait: a task that holds it is
		// restarting and needs the stop lock for its next shutdown.
		bridgeLock, ok, err := mm.tryOperationLock(i, bridgeBootLock)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, bridgeRestartBusy(i)
		}
		defer bridgeLock.Unlock()
	}
	if opt.BeforeShutdown != nil {
		if err := ctxErr(ctx); err != nil {
			return nil, err
		}
		opt.BeforeShutdown()
	}

	started := time.Now()
	res := &StopResult{Index: i, Name: in.Name, InterruptedCreate: creating}
	p, ok, err := mm.qemuOf(i)
	if err != nil {
		return nil, err
	}
	// launching: p appeared while we waited for a start, so Android cannot be up yet (see the header comment).
	launching := false
	if !ok && mm.lockHeld(i, "start") {
		// A start of this instance is under way but has not launched qemu yet (prechecks, the private server ...).
		// already_offline would be a success the start then overrides by booting the instance. Wait a little for its
		// qemu, still holding the stop lock: a start that has not got past its stop-lock check yet then cannot launch
		// before this stop is over, and no other stop can get in between (see the header comment).
		mm.Log.Infof("ModAVD 实例 %d 正在开机，等模拟器起来再关（最多 %.0f 秒）", i, startingQemuWait.Seconds())
		var found, starting bool
		p, found, starting, err = shutdown.WaitStartingQemu(ctx, startingQemuWait, startingQemuPoll,
			func() (host.Process, bool, error) { return mm.qemuOf(i) }, func() bool { return mm.lockHeld(i, "start") })
		if err != nil {
			return nil, err
		}
		if !found && starting {
			return nil, errs.WithDetails(errs.Newf(errs.Busy, "ModAVD 实例 %d 正在开机，模拟器还没起来，稍后再关", i).
				WithAdvice("开机前的检查（硬件加速、Vulkan 等）可能要一两分钟"), map[string]string{errs.Reason: "starting"})
		}
		ok = found
		// Only a qemu that really is that start's fresh one goes without a sync. One that was there all along (the
		// first scan can come back empty when the process snapshot fails) may be a booted guest: it takes the normal
		// path, sync included, even if that runs past the budget.
		launching = found && shutdown.JustLaunched(p.StartedAt(), started, mm.booting(i))
		if found && !launching {
			mm.Log.Warnf("ModAVD 实例 %d 等开机时找到的模拟器不是刚拉起的（pid %d），按正常关机处理", i, p.PID)
		}
	}
	if !ok {
		if err := mm.unregisteredLauncher(i); err != nil {
			return nil, err
		}
		res.Method = "already_offline"
		if in.Engine == engine.Next {
			// Trace only if a verified leftover window is actually processed.
			// There was no live QEMU to send ADB or shutdown commands to.
			var trace *shutdownTrace
			mm.settleWindowProgram(i, host.Process{}, windowProgramExitWait, func() {
				trace = newShutdownTrace(started, shutdownOrigin(opt, creating))
				trace.Mark("stop", "qemu-already-offline")
				trace.Mark("window", "start")
			})
			if trace != nil {
				trace.Mark("window", "done")
				trace.Finish(res.Method, nil)
				trace.Save(mm.Root.LogsDir(), i)
			}
		}
		res.Warnings = c.Messages()
		return res, nil
	}
	// Only the boot the caller launched: a user's restart of the same instance is not ours to end.
	if opt.expect != nil && (differentBootProcess(*opt.expect, p) ||
		opt.exactExpect && (opt.expect.PID == 0 || opt.expect.Created == 0 || p.PID == 0 || p.Created == 0)) {
		res.Method = "kept"
		if opt.exactExpect && p.PID != 0 && p.PID == opt.expect.PID &&
			(p.Created == 0 || opt.expect.Created == 0) {
			res.unverifiedQemuPID = p.PID
		}
		res.Warnings = c.Messages()
		return res, nil
	}
	// The qemu this stop handles: restart waits for this very process (PID and creation time) to be gone.
	res.PID, res.Process = int(p.PID), p
	// Publish after admission and before guest shutdown work. The boot can now stop its own work, even if
	// QEMU exits and the stop releases its lock between two boot polls.
	recorded := mm.recordStoppedQemu(i, p)
	var trace *shutdownTrace
	opsCtx := ctx
	if in.Engine == engine.Next {
		trace = newShutdownTrace(started, shutdownOrigin(opt, creating))
		trace.Mark("stop", "start")
		opsCtx = context.WithValue(ctx, shutdownTraceKey{}, trace)
		defer trace.Save(mm.Root.LogsDir(), i)
	}
	ops := stopOpsOf(mm, opsCtx, i, p)
	ops.Trace = trace
	if prepare := ops.Prepare; prepare != nil {
		ops.Prepare = func() (string, string) {
			state, problem := prepare()
			res.AdbState = state
			return state, problem
		}
	}
	var method string
	var synced bool
	if launching {
		method, synced, err = shutdown.RunLaunching(ctx, mm.Log, i, shutdown.LaunchingKillTimeout(time.Since(started)), ops)
	} else {
		method, synced, err = shutdownPolicy().Run(ctx, mm.Log, i, opt.Force, started, ops)
	}
	res.Method, res.Synced = method, synced
	if err == nil && in.Engine == engine.Next {
		// The engine is gone. The window program follows it within seconds; one that does not is ended by its
		// recorded PID (never looked up by name). What is left of the stop budget bounds the wait.
		wait := windowProgramExitWait
		if left := stopBudget - time.Since(started); left < wait {
			wait = max(left, time.Second)
		}
		trace.Mark("window", "start")
		mm.settleWindowProgram(i, p, wait, nil)
		trace.Mark("window", "done")
	}
	trace.Finish(method, err)
	res.Seconds = time.Since(started).Seconds()
	res.Warnings = c.Messages()
	if err != nil {
		if recorded && p.Alive() {
			_ = os.Remove(mm.stoppedQemuPath(i))
		}
		return nil, err
	}
	return res, nil
}

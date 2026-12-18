package emu

import (
	"context"
	"fmt"
	"modavd/internal/emu/bootsetup"
	emudiag "modavd/internal/emu/diag"
	"path/filepath"
	"time"

	"modavd/internal/avd"
	emuoverlay "modavd/internal/emu/overlay"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/logx"
)

// startFindQemu is how Start looks for the instance's qemu (m.findQemu, always the real scan); a test replaces it to
// have Start find one running.
var startFindQemu = (*Manager).findQemu

// Tests stand in for the host checks, launcher and detached watch on a cold start.
var startPrepareLaunch = (*Manager).prepareLaunch
var spawnBootProcess = host.StartOrphan

// Start boots instance i (or adopts it when already running), runs the per-boot setup and, once, the first-boot
// setup, and returns when the instance is online. See StartOptions / StartResult.
//
// Port of AUTO-MAS AvdManager.open (without launching an app): one start per instance at a time, and a start waits
// for a stop of the same instance to finish first (otherwise it would take an instance that is shutting down for a
// running one). A guest that is powering off without a stop of ours (the window's ×, AUTO-MAS's own close) is waited
// for the same way: its qemu has to exit first, then the instance boots again (see guestShuttingDown). Already
// running: no launch; the boot wait and the per-boot steps run again, the guest library fixes are only checked
// (mounting them restarts zygote and would end the apps running on it). On cancel the emulator is left running: ending qemu without
// a guest shutdown is a power cut.
//
// Unlike AUTO-MAS (one long-running process), a start here can end before its setup is done: an MCP call cancelled,
// a boot slower than the timeout. A start that launches qemu therefore leaves the setup marker (setupMarkerPath) on
// disk until the whole after-boot setup has run; a later start that adopts that same qemu process before the marker's
// deadline (setupMarkerWindow after qemu started: the launching start's own boot timeout counts) does the setup as on
// a fresh boot, and the error of the interrupted start names that deadline. The guest may be in use by then all the
// same (AUTO-MAS adopted it and launched a game, an MCP client went on with shell / install_apk, a CLI user pressed
// Ctrl+C on a slow start --window and started playing), so that start mounts the guest library fixes (a zygote
// restart, ending every app) only while no app is in the foreground and no install holds the guest lock; otherwise it leaves the
// marker, warns and reports SetupPending.
//
// A classic start that finishes records the guest boot it set up and leaves a boot watch on its qemu (bootwatch.go): when
// the guest reboots on its own (qemu stays), the watch runs this start again, and so does any start that finds the
// recorded boot_id changed. The per-boot steps then run again and the guest library fixes are owed as above.
//
// With opt.Launch, the app is opened once all of that is done (launchapp.go). The name is checked first, so a bad one
// boots nothing; an app that cannot be opened leaves the instance up and is reported in StartResult.App.
func (m *Manager) Start(ctx context.Context, i int, opt StartOptions) (*StartResult, error) {
	if opt.Launch != nil {
		target := *opt.Launch
		if err := target.Validate(); err != nil {
			return nil, err
		}
		opt.Launch = &target
		opt.prefetchPackage = target.Package
	}
	res, err := startBootedStep(m, ctx, i, opt)
	if err != nil || opt.Launch == nil || res == nil {
		return res, err
	}
	res.App = m.openApp(ctx, i, *opt.Launch)
	return res, nil
}

// startBootedStep is the boot part of Start; a test replaces it.
var startBootedStep = (*Manager).startBooted

// startInstanceStep lets a fixture model boot I/O while exercising real nested restart and cleanup.
var startInstanceStep = (*Manager).start

// startBridgeWanted uses the instance that passed requireBootableEngine. A second
// metadata read could silently turn a Next boot into a classic bridge decision.
func startBridgeWanted(inst *avd.Instance, opt StartOptions) bool {
	return opt.watchQemu == nil && !opt.NoBridge && bridgeGuestSupported(inst.Config) &&
		bridgeEnabled(inst.Engine, inst.BridgeDisabled)
}

// startBooted sets up the boot, including launch prefetch, without opening the app.
func (m *Manager) startBooted(ctx context.Context, i int, opt StartOptions) (result *StartResult, retErr error) {
	if err := requireLifecycle(); err != nil {
		return nil, err
	}
	t0 := time.Now()
	inst, err := m.instance(i)
	if err != nil {
		return nil, err
	}
	// Every boot goes through here (manual start, create's setup and --resume, a
	// clone's start, the bridge's boots, the boot watch): refuse an engine this
	// version cannot boot before any file, overlay or state is touched.
	if err := requireBootableEngine(inst); err != nil {
		return nil, err
	}
	trace := bootTiming(ctx)
	if trace != nil && (inst.Engine != engine.Next || trace.Instance() != i) {
		trace = nil
		ctx = context.WithValue(ctx, bootTraceKey{}, trace)
		opt.bootTraceReason = ""
	}
	if inst.Engine == engine.Next && trace == nil {
		trace = newBootTrace(t0, newRound(), i)
		ctx = context.WithValue(ctx, bootTraceKey{}, trace)
		trace.Mark(0, t0, "request", "start")
		defer func() { trace.Finish(m.Root.LogsDir(), retErr) }()
	}
	m.RecoverOverlay(i)
	if opt.installerXStockRecovery {
		if !m.installerXStockRecoveryReady(i) {
			return nil, installerXRecoveryError(i, "false", errInstallerXUnsafe)
		}
	} else if opt.watchQemu == nil {
		if err := m.installerXPendingError(i); err != nil {
			return nil, err
		}
	}
	if opt.creating && m.creationAttempt().Canceled(i) {
		return nil, errs.New(errs.Canceled, "新建初始化已被关机打断")
	}
	// A new instance boots only for create's own setup until that is done (createinit.go); the boot watch of that
	// boot's qemu may adopt it again.
	if !opt.creating && !opt.installerXStockRecovery && opt.watchQemu == nil {
		if err := m.creationAttempt().RequireReady(i, "不能开机"); err != nil {
			return nil, err
		}
	}
	col := &logx.Collector{}
	mm := m.withLog(col.Sink())
	// The execution bridge (bridge.go): an instance this start launches gets its boot marker first (bridgeMarker).
	bridge := startBridgeWanted(inst, opt)
	var ownTask *bridgeBoot // the task this start owns (not one it runs a boot of)
	if ownsBridgeTask(opt) && (bridge || m.lockHeld(i, bridgeTaskLock)) {
		// One startup task per instance (bridgeboot.go): a start waits for another one's task (its restarts, its boot
		// screen) to end. Only the task's own lock: a stop is not held up by it.
		lock, err := m.lock(ctx, i, bridgeTaskLock, startLockWait, "另一次开机任务尚未结束")
		if err != nil {
			return nil, err
		}
		defer lock.Unlock()
		if bridge {
			task := m.newBridgeBoot(i, bridgeBootState{Round: newRound(), Step: "launch"}, opt.Progress)
			task.Publish()
			defer func() {
				if result != nil {
					result.TotalSeconds = time.Since(t0).Seconds()
				}
				task.finish(result, retErr)
			}()
			opt.bridgeBoot, opt.Progress, ownTask = task, task.Progress, task
			ctx = context.WithValue(ctx, bridgeBootContextKey{}, task)
		} else {
			// what a task whose start was killed left behind
			m.clearBridgeBoot(i)
			lock.Unlock()
		}
	}
	if ownTask != nil && m.bridgeRecoveryPending(i) {
		opt.retrySnapshot, err = ownTask.resumeUpdate(ctx)
		if err != nil {
			if ctx.Err() != nil && m.bridgeRecoveryPending(i) && !m.installerXPending(i) && errs.DetailsOf(err)[errs.BridgeRecovery] == "" {
				return nil, bridgeRecoveryError(i, err, "")
			}
			return nil, err
		}
		if snap := opt.retrySnapshot; snap != nil && snap.RetryBoot {
			return m.confirmBridgeBoot(ctx, i, opt, snap)
		}
	}
	opt.bridgeMarker = bridge
	// A launch that is known to be followed by the bridge's install and cold boots only prepares the instance: it is
	// headless, and the window comes with the last boot (afterStartBridge).
	opt.launchHeadless = bridgePrepLaunch(opt, bridge, regularFile(bridgeMarker(m.Root, i)))
	if ownTask != nil {
		ownTask.Prepare(opt.launchHeadless)
	}
	res, err := startInstanceStep(mm, ctx, inst, opt, t0)
	// The reason was for this start only, never for a later bridge restart.
	opt.bootTraceReason = ""
	if err != nil {
		if opt.retrySnapshot != nil {
			return launchedResult(res), bridgeRecoveryError(i, err, "")
		}
		return launchedResult(res), err
	}
	if snap := opt.retrySnapshot; snap != nil {
		if !res.Launched || bridgeGuestIDHook(m, ctx, i, false) != snap.Previous {
			return nil, m.bridgePendingError(i)
		}
		if err := m.finishBridgeUpdate(i, snap.Previous); err != nil {
			return nil, bridgeRecoveryError(i, err, "")
		}
		snap.Payload = m.bridgePayloadID()
	}
	res.Warnings = col.Messages()
	if res.nextRestart {
		if opt.nextRestarted {
			return res, errs.New(errs.LaunchFailed, "重启后 KernelSU 设置仍未完成，请检查启动日志")
		}
		if m.bootStopped(i, res.qemu) {
			return nil, errBootStopped
		}
		opt.nextRestarted = true
		if forward := opt.Progress; forward != nil && !opt.creating {
			last := progressIme
			opt.Progress = func(ev Progress) {
				ev.Done = progressIme + (progressTotal-progressIme)*ev.Done/progressTotal
				if ev.Done > last {
					last = ev.Done
					forward(ev)
				}
			}
		}
		if opt.creating {
			opt.stopTraceOrigin = "create-kernelsu-restart"
		}
		opt.bootTraceReason = res.bootTraceReason
		if opt.bootTraceReason == "" {
			opt.bootTraceReason = "kernel-su-setup"
		}
		restartTiming := trace.Begin("cold-restart")
		restarted, err := m.coldRestart(ctx, i, opt, &res.qemu)
		restartTiming.Finish(err)
		if restarted != nil {
			restarted.TotalSeconds = time.Since(t0).Seconds()
			restarted.Warnings = append(res.Warnings, restarted.Warnings...)
		}
		return restarted, err
	}
	res, err = m.afterStartBridge(ctx, i, opt, bridge, res)
	if res != nil && m.bootStopped(i, res.qemu) {
		return nil, errBootStopped
	}
	return res, err
}

// bridgePrepLaunch: a launch of this start (opt; bridge: Start wants the execution bridge; marker: its boot marker is
// there already) is headless although the caller asked for a window, because the bridge is surely installed after it,
// with a cold boot or two: the marker is not there yet (the instance never had the bridge: this launch places it), or
// the caller knows (bridgePrep). With the marker there, whether the guest has the bridge is only known once it runs,
// so that launch has the window as asked.
func bridgePrepLaunch(opt StartOptions, bridge, marker bool) bool {
	return bridge && opt.Window && (opt.bridgePrep || !marker)
}

// afterStartBridge is the end of Start (res: its boot, set up): the execution bridge's install or update, and the
// last boot with the window asked for when the instance runs headless after them.
func (m *Manager) afterStartBridge(ctx context.Context, i int, opt StartOptions, bridge bool,
	res *StartResult) (*StartResult, error) {
	var err error
	switch {
	// The execution bridge (bridge.go): its marker is there and the guest still runs the stock translator. After the
	// whole setup, because installing takes a cold boot or two; and only on a boot this start launched, never on a
	// running instance it adopted (someone may be playing on it: the install restarts adbd and boots it cold).
	case bridge && res.Launched && m.bridgePending(ctx, i):
		span := bootTiming(ctx).Begin("execution-bridge-install")
		if opt.bridgeLocked {
			res, err = m.installBridge(ctx, i, opt, res, bridgeInstallRounds)
		} else {
			res, err = m.finishBridge(ctx, i, opt, res)
		}
		span.Finish(err)
	// The bridge is installed: its files are updated when they are not this package's payload (the package was updated
	// since), also only on a boot this start launched. `modavd bridge <i> install` (bridgeLocked) updates by itself.
	case bridge && res.Launched && !opt.bridgeLocked:
		span := bootTiming(ctx).Begin("execution-bridge-check")
		res, err = m.updateBridge(ctx, i, opt, res)
		span.Finish(err)
	}
	if err != nil || res == nil {
		return res, err
	}
	// Asked for the window, and the instance runs headless after the prep boots (or after a prep launch with nothing
	// to install after all): one more cold boot, after a normal shutdown, gives it the window. A running instance
	// does not switch (StartOptions.Window), so this is never an adopt.
	if opt.Window && res.Launched && !res.launchWindow {
		if !opt.bridgeLocked {
			lock, err := m.lockBridgeOperation(i)
			if err != nil {
				return res, err
			}
			defer lock.Unlock()
		}
		m.Log.Infof("ModAVD 实例 %d 准备阶段无头开机已做完，关机后按要求带窗口开机", i)
		if err := opt.bridgeBoot.restart(); err != nil {
			return nil, err
		}
		r, err := m.bridgeRestart(ctx, i, StartOptions{Window: true, Timeout: opt.Timeout, Progress: opt.Progress,
			creating: opt.creating, bridgeBoot: opt.bridgeBoot, prefetchPackage: opt.prefetchPackage})
		if err != nil {
			return nil, errs.Wrap(errs.As(err).Code, err, fmt.Sprintf("实例 %d 准备完以后带窗口开机失败: %v", i, err))
		}
		r.Warnings = append(append([]string{}, res.Warnings...), r.Warnings...)
		// The orchestration owns the bridge lock. Retry on this fresh boot if the headless rounds left the
		// bridge pending. A successful install may need one more windowed cold boot to load the payload.
		if bridge && r.Launched && m.bridgePending(ctx, i) {
			r, err = m.installBridge(ctx, i, opt, r, 1)
			if err != nil {
				return r, err
			}
		}
		res = r
	}
	return res, nil
}

func (m *Manager) start(ctx context.Context, inst *avd.Instance, opt StartOptions, t0 time.Time) (*StartResult, error) {
	i := inst.Index
	trace := bootTiming(ctx)
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = DefaultBootTimeout
	}
	// how long after qemu started a marker this start writes stays good (a long timeout_s gives a later deadline)
	window := bootsetup.Window(timeout)
	prog := &progressor{fn: opt.Progress}
	var stopBefore bootRecord

	if opt.watchQemu != nil {
		startLock, err := m.watchStartLock(i)
		if err != nil {
			return nil, err
		}
		defer startLock.Unlock()
		stopBefore = m.readStoppedQemu(i)
	} else {
		startLock, err := m.lock(ctx, i, "start", startLockWait, "正由另一次启动开机或做开机后设置")
		if err != nil {
			return nil, err
		}
		defer startLock.Unlock()
		stopLock, err := m.lock(ctx, i, "stop", stopLockWait, "正在关机")
		if err != nil {
			return nil, err
		}
		// Stop may have canceled this creation after Start's entry check. Check
		// under its lock; the cancellation watcher need not have run yet.
		if opt.creating && m.creationAttempt().Canceled(i) {
			stopLock.Unlock()
			return nil, errs.New(errs.Canceled, "新建初始化已被关机打断")
		}
		stopBefore = m.readStoppedQemu(i)
		stopLock.Unlock()
	}
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	// Check under the start lock too: an update or an interrupted restore may
	// have published a pending record while we waited for another boot.
	if !opt.bridgeRecovery && opt.retrySnapshot == nil && opt.watchQemu == nil && !opt.installerXStockRecovery {
		if err := m.bridgePendingError(i); err != nil {
			return nil, err
		}
	}
	// the instance's modavd.toml, once for this start: the launch and the after-boot setup go by it
	settings := m.bootSettings(inst)
	var bridgeErr error
	inst, bridgeErr = m.prepareNextBridge(inst, &opt, &settings)
	if bridgeErr != nil {
		return nil, bridgeErr
	}
	newStop := func() bool {
		stop := m.readStoppedQemu(i)
		// Use the recorded process even before this start has observed QEMU.
		return stop != stopBefore && m.bootStopped(i, host.Process{PID: stop.QemuPID, Created: stop.QemuCreated})
	}

	var res *StartResult
	var launchedAt time.Time
	// marker: this boot's after-boot setup is owed (this call launched qemu, or adopts the qemu of a start that ended
	// before finishing it); its one-time parts then run as on a fresh boot. nil = an ordinary adopt.
	var marker *setupMarker
	var mode bootSetup
	var qemu host.Process
	earlyRestarted := false   // earlyGuestFixes restarted zygote during the boot
	var earlyMounted []string // the fixes earlyGuestFixes mounted during the boot
	// The boot screen over the emulator's window (overlay.go): started once, by the first point at which this start knows
	// it works on a boot that has a window; the guard that goes with it ends with the start.
	// The round of this attempt is in the setup marker or the setup record before the overlay is started (overlay.go).
	roundID := newRound()
	var overlay *overlayHandle
	if opt.bridgeBoot != nil {
		roundID, overlay = opt.bridgeBoot.State().Round, opt.bridgeBoot.overlay
	} else {
		defer func() { overlay.Release() }()
		// this start's bar, under its round, for the boot screen and status (bootprogress.go); the task publishes its own.
		// What a start that was killed left is gone before anything of this one is shown.
		m.clearBootProgress(i)
		prog.pub = func(step string, done int) { m.publishBootProgress(i, roundID, step, done) }
		defer m.clearBootProgress(i)
	}
	prog.bootExpect = m.bootProgressStore().Estimate(i)
	if opt.creating {
		// create's own bar goes by the emulator log's milestones, and its CLI prints a line per event: the old pace
		prog.bootTick = bootReportInterval
	}
	watching := false
	// The boot watch of the qemu is the one process that lives as long as it, so the layer that gives the windows back
	// when the overlay and this start are both gone. On Next this is the watch's only job.
	watchQemu := func(q host.Process) {
		if overlay != nil && !watching && q.PID != 0 && q.Created != 0 {
			watching = true
			m.startBootWatch(i, q, inst.Engine)
		}
	}
	// roundPublished: the round is in the setup marker or the record. Without it (the write failed) this round has no boot
	// screen: an overlay could not tell its round from none, and a cover that nothing tracks must not take the keyboard.
	roundPublished := true
	coverWindow := func(windowed bool, q host.Process) {
		if windowed && overlay == nil {
			if !roundPublished {
				m.Log.Warnf("实例 %d 这一轮的标记写不进去，这次不起开机遮罩（开机照常进行）", i)
				return
			}
			overlay = m.startBootOverlay(i, roundID)
			if opt.bridgeBoot != nil {
				opt.bridgeBoot.overlay = overlay
			}
		}
		watchQemu(q)
	}
	// owed: errors from here on leave a boot whose setup the next start finishes
	owed := func(err error) error {
		if marker == nil {
			return err
		}
		return bootsetup.WithAdvice(err, bootsetup.Advice(marker.Until(), time.Now()))
	}
	onQemu := func(q host.Process) {
		watchQemu(q)
		if marker == nil {
			return
		}
		if marker.QemuPID == 0 && q.Created != 0 {
			marker.QemuPID, marker.QemuCreated = q.PID, q.Created
			// only a launched boot gets here (an owed marker has its qemu recorded already): count from qemu itself
			if started := q.StartedAt(); mode == setupLaunched && !started.IsZero() {
				marker.ValidUntil = started.Add(window).Unix()
			}
			marker.AliveMS = readyClockMS()
			m.writeSetupMarker(i, *marker)
		} else if now := readyClockMS(); heartbeatDue(marker.AliveMS, now) {
			// the boot wait says it is alive: what status waits for before the setup's own record exists (bootready.go)
			marker.AliveMS = now
			m.writeSetupMarker(i, *marker)
		}
	}
	// the data prefetch of the launch (dataprefetch.go) ends with this start, whichever way it ends
	endDataPrefetch := func() {}
	defer func() { endDataPrefetch() }()
	var nextIntent *nextServiceExpect
	// A second round only when the qemu the first one adopted exited before Android was up (errAdoptedGone).
	reason := opt.bootTraceReason
	for round := 1; ; round++ {
		trace.EnterRound()
		nextIntent = nil
		res, launchedAt, marker, mode = &StartResult{}, time.Time{}, nil, setupAdopted
		var emulator, adopted *host.Process
		var bootLock *host.FileLock
		var adoptedAt time.Time
		stopSeen := false // a stop of this instance held its lock while this round waited for an adopted qemu
		p, running, err := startFindQemu(m, i)
		if err != nil {
			return nil, err
		}
		if running && opt.watchQemu == nil && m.guestShuttingDown(ctx, i) {
			var err error
			if p, running, err = m.waitShutdown(ctx, i, p, prog); err != nil {
				return nil, err
			}
		}
		// A boot watch and a late verification after a timeout can only adopt
		// the observed qemu. An intervening shutdown must not launch another one.
		only := opt.watchQemu
		if only == nil && opt.bridgeBoot != nil {
			only = opt.bridgeBoot.confirmQemu
		}
		if only != nil && (!running || p.PID != only.PID || p.Created != only.Created) {
			return nil, errs.Newf(errs.LaunchFailed, "实例 %d 的模拟器（pid %d）已不在运行", i, only.PID)
		}
		// no switch between window and headless while it runs (StartOptions.Window); when that cannot be told, it is
		// adopted as it runs
		if running && opt.watchQemu == nil {
			if windowed, known := m.qemuWindowedOf(i, p); known {
				if inst.Engine == engine.Next && opt.Window && !windowed {
					// The new engine's window is a separate program: it can be added to a
					// running headless instance, no restart needed.
					m.attachWindow(ctx, inst, p)
				} else if err := windowConflict(i, opt, windowed); err != nil {
					return nil, err
				}
			}
		}
		if running {
			trace.Event("launch", "skipped reason=adopted")
			m.Log.Infof("ModAVD 实例 %d 已在运行（pid %d）", i, p.PID)
			prog.emit("launch", fmt.Sprintf("实例 %d 已在运行（pid %d），不重新开机", i, p.PID), progressLaunch)
			adopted, adoptedAt = &p, time.Now()
			mk, ok := m.readSetupMarker(i)
			if ok && mk.Matches(p) {
				// The receipt requirement is not subject to the deadline on
				// resuming ordinary boot tuning.
				nextIntent = (*nextServiceExpect)(mk.NextServices)
			}
			now := time.Now()
			switch use, stale := bootsetup.Use(mk, ok, p, now); {
			case use:
				m.Log.Infof("实例 %d 这次开机后的设置还没做完（拉起它的那次启动被取消或超时了），这次接着做完", i)
				if mk.QemuPID == 0 {
					// matched by its parent emulator.exe: from now on by qemu itself
					mk.QemuPID, mk.QemuCreated = p.PID, p.Created
				}
				if mk.ValidUntil == 0 {
					// written by an older modavd: keep the deadline it was just judged by, so the messages can name it
					mk.ValidUntil = mk.Deadline(p).Unix()
				}
				// this start works on the boot now: what status waits for until the setup's record comes (bootready.go)
				mk.AliveMS = readyClockMS()
				mk.Round = roundID
				roundPublished = m.writeSetupMarker(i, mk) == nil
				marker = &mk
				mode = setupOwed
				windowed, known := m.qemuWindowedOf(i, p)
				coverWindow(known && windowed, p)
				if regularFile(mk.LogFile) {
					res.LogFile = mk.LogFile // exactly this boot's emulator log (the IME channel is read from it)
				}
			case stale:
				// this boot has run long enough to be in use; the interrupted start is long past
				why := "读不出这次开机的时间"
				if d := mk.Deadline(p); !d.IsZero() {
					why = "接着做设置的期限 " + bootsetup.ClockText(d, now) + " 已过"
				}
				m.Log.Infof("实例 %d 的开机设置标记已过期（%s），按已在运行的实例处理，客体库补丁等下次开机再挂", i, why)
				// Keep the only copy of a pending proxy requirement until
				// the service record has been written successfully.
				if nextIntent == nil || !nextIntent.Proxy {
					m.removeSetupMarker(i)
				}
			default:
				// absent, unreadable or naming another process (that boot is over): an ordinary adopt
				m.removeSetupMarker(i)
			}
			if res.LogFile == "" {
				// the output of the emulator that runs it, when it was started into <root>\logs (by modavd or AUTO-MAS)
				res.LogFile = openLogFile(m.Root.LogsDir(), inst.Name+"-", ".log")
			}
		} else {
			if newStop() {
				return nil, errBootStopped
			}
			if opt.installerXStockRecovery && !m.installerXStockRecoveryReady(i) ||
				!opt.installerXStockRecovery && m.installerXPending(i) {
				return nil, installerXRecoveryError(i, "false", errInstallerXUnsafe)
			}
			// no qemu: a marker left here names a boot that is over
			m.removeSetupMarker(i)
			m.readiness().Remove(i)
			if opt.bridgeMarker {
				// the execution bridge (bridge.go): an instance about to be launched boots writable already, so the
				// install after the setup needs one cold boot fewer
				if err := writeBridgeMarker(m.Root, i); err != nil {
					m.Log.Warnf("实例 %d 没放上执行桥的开机标记: %v", i, err)
				}
			}
			launchWindow := opt.Window && !opt.launchHeadless
			if !launchWindow {
				// No engine is running here, so a window record on disk is the last boot's. The
				// window program can finish the shutdown itself, without the manager's cleanup,
				// and a headless boot writes no new record: the boot poll would take the old one
				// for this round's close and cancel the start.
				m.removeWindowRecord(i)
			}
			if opt.launchHeadless {
				m.Log.Infof("ModAVD 实例 %d 开机后要装 arm64 执行桥（要冷启动一到两次）：准备阶段无头开机，装好后再带窗口开机", i)
			}
			emudiag.WarnStaleScreenshotShm(m.Log, i, m.Root.Ports().Console(i))
			prepare := trace.Begin("launch-prepare")
			plan, err := startPrepareLaunch(m, ctx, inst, settings, launchWindow, opt.kernelSURamdisk)
			prepare.Finish(err)
			if err != nil {
				return nil, err
			}
			if err := plan.addNextBridgeBootArgs(inst, opt.nextBridgeWanted, &settings); err != nil {
				return nil, err
			}
			if opt.retrySnapshot != nil {
				res.bridgeSnapshot = opt.retrySnapshot
			} else if opt.bridgeMarker && opt.bridgeBoot != nil && regularFile(filepath.Join(inst.Dir, "system.img.qcow2")) {
				res.bridgeSnapshot = opt.bridgeBoot.prepareBackup(ctx)
			}
			if err := ctxErr(ctx); err != nil {
				return nil, err
			}
			if newStop() {
				return nil, errBootStopped
			}
			// From here until Android has booted no modavd process re-registers it with the private server: the
			// emulator registers itself at the end of its boot (status polls would otherwise wait 5 s and warn).
			if bootLock, err = m.lock(ctx, i, "boot", bootLockWait, "正在开机"); err != nil {
				return nil, err
			}
			m.startDiagnosticArchive(i)
			// the data disk's start into the host's file cache while qemu starts (dataprefetch.go): not waited for
			endDataPrefetch()
			endDataPrefetch = m.startDataPrefetch(ctx, inst, settings)
			spawn := trace.Begin("launch")
			p, err := m.startEmulator(ctx, i, plan, newStop, spawnBootProcess)
			spawn.Finish(err)
			if err != nil {
				bootLock.Unlock()
				return nil, err
			}
			launchedAt = time.Now()
			trace.Launched(reason)
			emulator = &p
			res.Launched = true
			res.launcher = p
			res.launchWindow = launchWindow
			mode = setupLaunched
			res.LogFile = plan.logPath
			nextIntent = plan.nextServices
			// written before qemu shows up (a cancel may come first): until then it names qemu by its parent
			// emulator.exe, and the deadline counts from the launch (qemu starts right after it; onQemu moves it to
			// qemu's own start). Before the overlay: the round is published first.
			marker = &setupMarker{EmulatorPID: p.PID, EmulatorCreated: p.Created, LogFile: plan.logPath,
				Orientation: inst.Orientation(), ValidUntil: launchedAt.Add(window).Unix(), AliveMS: readyClockMS(), Round: roundID,
				NextServices: (*bootsetup.ServiceExpectation)(nextIntent)}
			roundPublished = m.writeSetupMarker(i, *marker) == nil
			coverWindow(launchWindow, host.Process{})
			if launchWindow && inst.Engine == engine.Next {
				// The engine is headless; the window is the manager's own program. Not waited
				// for: the boot goes on whether it starts or not (a failure is only a warning).
				m.startWindowProgram(ctx, inst, p)
			}
			prog.emit("launch", fmt.Sprintf("实例 %d 的模拟器已拉起（pid %d），等安卓开机", i, p.PID), progressLaunch)
		}

		// A launched boot of an instance set up before mounts the guest library fixes while it boots; the
		// first boot of a new one leaves them to afterBoot (system_server's very first start is not cut short).
		waitCtx, cancelWait := context.WithCancelCause(ctx)
		var observed host.Process
		observe := func(q host.Process) {
			changed := q.PID != 0 && q.Created != 0 && (observed.PID == 0 || differentBootProcess(observed, q))
			if q.PID != 0 && q.Created != 0 {
				// What this round has seen, so that an error still names the boot it launched.
				res.qemu = q
			}
			if changed && opt.bridgeRecovery {
				opt.bridgeBoot.keepCloseEvent(q)
			}
			onQemu(q)
			if changed {
				observed = q
				m.watchBootProcess(waitCtx, i, q, cancelWait, false)
			}
		}
		var early func() bool
		if spec, _ := engine.For(inst.Engine); mode == setupLaunched && m.initialized(i) && spec.Features.GuestLibPatches {
			early = func() bool {
				done, restarted, mounted := m.earlyGuestFixes(waitCtx, inst, settings, prog)
				earlyRestarted = earlyRestarted || restarted
				earlyMounted = append(earlyMounted, mounted...)
				return done
			}
		}
		wait := trace.Begin("wait-boot")
		qemu, err = m.waitBoot(waitCtx, i, timeout, emulator, adopted, res.LogFile, prog, observe, &stopSeen, early)
		wait.Finish(err)
		if err == nil && nextCreateNeedsADB(opt, mode, inst, settings.NextKernelSU) {
			adbReady := trace.Begin("create-adb-ready")
			err = m.waitNextCreateADB(waitCtx, i, qemu, timeout-time.Since(launchedAt), onQemu)
			adbReady.Finish(err)
		}
		closing := err == errBootClosing || context.Cause(waitCtx) == errBootClosing || m.bootWindowClosingFor(i, observed)
		// The stop can finish before we first see QEMU or before the OS is done tearing down the process.
		stopped := err == errBootStopped || context.Cause(waitCtx) == errBootStopped || newStop()
		cancelWait(nil)
		bootLock.Unlock()
		if stopped {
			return launchedResult(res), errBootStopped
		}
		if closing {
			m.removeSetupMarker(i)
			return launchedResult(res), errBootClosing
		}
		if err == nil {
			break
		}
		if relaunchAfterAdoptedGone(round, only != nil, err, time.Since(adoptedAt), stopSeen) {
			reason = "adopted-process-exited"
			// Most likely a guest that was powering off and no longer answered adb, so guestShuttingDown could not
			// tell: boot the instance as asked. Its setup marker, if any, names a boot that is over now.
			m.Log.Infof("ModAVD 实例 %d 接管的模拟器（pid %d）没等安卓开机完成就退出了（多半是正在关机），重新开机",
				i, adopted.PID)
			continue
		}
		return launchedResult(res), m.startFailure(ctx, i, owed(err), string(StatusStarting))
	}
	res.qemu = qemu
	if res.Launched {
		res.BootSeconds = time.Since(launchedAt).Seconds()
		if !opt.creating {
			// the estimate of the next boot waits (a new instance's first boots do the first-boot work: not counted)
			m.recordBootSeconds(i, res.BootSeconds)
		}
		prog.emitBootComplete(fmt.Sprintf("实例 %d 安卓已开机（%.1f 秒）", i, res.BootSeconds))
	} else {
		prog.emitBootComplete(fmt.Sprintf("实例 %d 安卓已开机", i))
	}

	// This context covers one boot. A bridge restart afterwards has its own
	// setup and keeps the caller's original context.
	startCtx := ctx
	ctx, cancelSetup := context.WithCancelCause(ctx)
	defer cancelSetup(nil)
	waitedQemu := qemu
	m.watchBootProcess(ctx, i, waitedQemu, cancelSetup, true)
	exited := func() error {
		m.removeSetupMarker(i)
		return errs.Newf(errs.LaunchFailed, "ModAVD 实例 %d 在开机后设置期间退出了（模拟器 pid %d）：%s", i,
			qemu.PID, orText(logTail(res.LogFile, 8), "日志见 "+m.Root.LogsDir()))
	}
	setupStopped := func() error {
		if context.Cause(ctx) == errBootStopped || newStop() {
			return errBootStopped
		}
		if context.Cause(ctx) == errBootClosing || m.bootWindowClosingFor(i, qemu) {
			m.removeSetupMarker(i)
			return errBootClosing
		}
		if qemu.PID != 0 && !qemu.Alive() {
			return exited()
		}
		return nil
	}
	if stopped := setupStopped(); stopped != nil {
		return launchedResult(res), stopped
	}

	// The guest boot this start sets up (bootRecord, written once the setup is done). An adopted qemu whose record
	// names another boot_id has had its guest reboot on its own since a start (or the boot watch) set it up: that
	// boot is owed its setup like one whose start was interrupted, with a marker of its own.
	bootIdentity := trace.Begin("guest-boot-identity")
	_, bootID, _ := m.guestBoot(ctx, i, true)
	if inst.NextPlay() && !isUUID(bootID) && ctx.Err() == nil {
		// A transport switch can briefly lose the first read. Retry
		// once, never substitute a saved ID for the live kernel.
		_, bootID, _ = m.guestBoot(ctx, i, true)
	}
	bootIdentity.End("returned")
	previous, _ := m.readBootRecord(i)
	// An edit to modavd.toml cannot change the ramdisk of a running QEMU.
	if inst.NextPlay() && mode != setupLaunched && previous.Names(qemu) {
		if previous.NextRootOff {
			settings.NextKernelSU = "off"
		} else {
			settings.NextKernelSU = "on"
		}
	}
	var trackedServices *nextServiceBootRecord
	if inst.NextPlay() {
		if err := ctxErr(ctx); err != nil {
			if stopped := setupStopped(); stopped != nil {
				return launchedResult(res), stopped
			}
			return launchedResult(res), m.startFailure(ctx, i, owed(err), unknownState)
		}
		tracked, err := m.trackNextServiceBoot(i, qemu, bootID, nextIntent)
		if err != nil {
			return launchedResult(res), m.startFailure(ctx, i, owed(err), unknownState)
		}
		trackedServices = tracked
		if trackedServices != nil {
			// This QEMU launched with KernelSU, irrespective of an edit
			// made since the original Start (including after a failed one).
			settings.NextKernelSU = "on"
			ctx = context.WithValue(ctx, nextServiceBootKey{}, trackedServices)
		}
	}
	rebooted := previous.GuestRebooted(qemu, bootID)
	if mode == setupAdopted && rebooted {
		m.Log.Infof("实例 %d 的客体在模拟器没退出时自己重启过（boot_id %s → %s），这次开机后的设置按没做处理", i,
			shortBootID(previous.BootID), shortBootID(bootID))
		mode = setupOwed
		windowed, known := m.qemuWindowedOf(i, qemu)
		marker = &setupMarker{QemuPID: qemu.PID, QemuCreated: qemu.Created, LogFile: res.LogFile,
			ValidUntil: time.Now().Add(SetupMarkerGrace).Unix(), AliveMS: readyClockMS(), Round: roundID}
		roundPublished = m.writeSetupMarker(i, *marker) == nil
		// the record of the boot before names this same qemu and is done: it is of another round, and is taken away
		// before the overlay is started anyway
		m.readiness().Remove(i)
		coverWindow(known && windowed, qemu)
	}

	// A boot this start sets up is "starting" for status until that is done (bootready.go); an adopt that owes
	// nothing only checks, and the instance stays online.
	// A take-over that finds it has real work to do (the first-boot setup, installing the host input method) starts
	// the record at that point (progressor.needReady).
	begin := func() *readyTracker { return m.readiness().Begin(i, qemu, bootID, roundID) }
	if mode != setupAdopted || !m.initialized(i) {
		if mode == setupAdopted {
			// A failed first setup can be resumed even when another launcher started QEMU.
			marker = &setupMarker{QemuPID: qemu.PID, QemuCreated: qemu.Created, LogFile: res.LogFile,
				Orientation: inst.Orientation(), ValidUntil: time.Now().Add(SetupMarkerGrace).Unix(), AliveMS: readyClockMS(), Round: roundID}
			roundPublished = m.writeSetupMarker(i, *marker) == nil
		}
		prog.ready = begin()
		if prog.ready != nil && mode == setupAdopted {
			// a take-over that has the first-boot setup to do: the boot screen, after the record (a launched or owed boot has it
			// since before)
			windowed, known := m.qemuWindowedOf(i, qemu)
			coverWindow(known && windowed, qemu)
		}
	} else {
		// A take-over that finds real work to do (first-boot setup, installing the input method) on a boot with a window
		// gets the boot screen too, started after its record (a mere check shows nothing).
		prog.lazyReady = func() *readyTracker {
			t := begin()
			if t != nil {
				windowed, known := m.qemuWindowedOf(i, qemu)
				coverWindow(known && windowed, qemu)
			}
			return t
		}
	}
	defer func() { prog.ready.Close() }()

	orientation := inst.Orientation()
	var owedUntil time.Time // the deadline the deferred-mount warning names
	if marker != nil {
		owedUntil = marker.Until()
		if marker.Orientation != "" {
			orientation = marker.Orientation
		}
	}
	// This QEMU already finished a boot setup. Android keeps both the user's
	// rotation and the app policy across a guest-only reboot. A title-bar
	// click may have changed them since launch.
	if mode == setupOwed && previous.Names(qemu) && marker.Orientation == "" {
		orientation = ""
	}
	if inst.Engine == engine.Next && mode == setupOwed && rebooted {
		mode = setupNextRebooted
	}
	// A reclaim boot does its own trim after the setup, so the automatic one is left out (autotrim.go).
	if opt.noAutoTrim {
		ctx = withoutAutoTrim(ctx)
	}
	setupTiming := trace.Begin("after-boot")
	ab, err := m.afterBoot(ctx, inst, settings, mode, orientation, owedUntil, res.LogFile, opt.prefetchPackage, prog)
	switch {
	case err != nil:
		setupTiming.End("error")
	case ab.nextRestart:
		setupTiming.End("restart-requested")
	case ab.LinkerAliasUnknown:
		setupTiming.End("unconfirmed")
	default:
		setupTiming.End("returned")
	}
	if stopped := setupStopped(); stopped != nil {
		return launchedResult(res), stopped
	}
	if err != nil {
		return launchedResult(res), m.startFailure(ctx, i, owed(err), unknownState)
	}
	if ab.nextRestart {
		res.nextRestart = true
		res.bootTraceReason = ab.bootTraceReason
		prog.emit("ksu-restart", fmt.Sprintf("实例 %d：正在关机再开机以应用 KernelSU 更改", i), progressIme)
		return res, nil
	}
	if ab.LinkerAliasUnknown {
		// The linker64 alias mount was sent but not confirmed: the guest may have it. Reporting the instance as
		// ready would hide that, so this start ends as unknown; a retry checks again (a mount that is there reads
		// as mounted).
		return launchedResult(res), m.startFailure(ctx, i, errs.Newf(errs.Internal,
			"实例 %d 的 linker64 符号名补丁挂没挂上不确定（可能已经挂上）", i).
			WithAdvice("再运行一次 start 核对；还是不行就重启实例"), unknownState)
	}
	if opt.nextBridgeAction != "" {
		trace.Run("next-bridge-action", func() { m.finishNextBridgeStart(ctx, inst, mode, bootID, opt, &settings, res) })
		if res.nextRestart {
			res.bootTraceReason = "execution-bridge-change"
			prog.emit("ksu-restart", fmt.Sprintf("实例 %d：正在关机再开机以应用 KernelSU 更改", i), progressIme)
			return res, nil
		}
	}
	trace.Run("next-bridge-lists", func() { m.setupNextBridgeLists(ctx, inst, &settings, mode, opt, bootID) })
	res.FirstBoot = ab.FirstBoot
	res.ZygoteRestarted = ab.ZygoteRestarted || earlyRestarted
	// what this boot mounted, the early pass and the setup pass together, a name at most once (the pass that did not
	// mount a fix reports it as already mounted, not as mounted again)
	seenFix := map[string]bool{}
	for _, name := range append(earlyMounted, ab.GuestFixes...) {
		if !seenFix[name] {
			seenFix[name] = true
			res.GuestFixes = append(res.GuestFixes, name)
		}
	}
	res.LogcatFile = ab.LogcatFile
	res.HostIME = ab.HostIME

	// The setup ran on adb alone, whose failures are only warnings: qemu may have gone meanwhile (a stop, which does
	// not wait for a start; a host GPU driver reset). Reporting online with the old PID would send the caller on to a
	// device that is not there; modavd has no watchdog that would correct it later (AUTO-MAS has).
	now, found, err := m.findQemu(i)
	if err != nil {
		return launchedResult(res), owed(err)
	}
	qemu, gone := qemuAfterSetup(qemu, now, found)
	if gone {
		if newStop() {
			return launchedResult(res), errBootStopped
		}
		if opt.bridgeRecovery && (context.Cause(ctx) == errBootClosing || m.bootWindowClosingFor(i, qemu)) {
			return launchedResult(res), errBootClosing
		}
		return launchedResult(res), exited()
	}
	if waitedQemu.PID == 0 || waitedQemu.Created == 0 {
		if opt.bridgeRecovery {
			opt.bridgeBoot.keepCloseEvent(qemu)
		}
		m.watchBootProcess(ctx, i, qemu, cancelSetup, true)
	}
	if !ab.SetupPending && !ab.LanguagePending {
		m.removeSetupMarker(i)
	}
	// Callers write to /sdcard right after start (10-31 measurements): it is not there yet at sys.boot_completed,
	// takes another 1–3 s to accept a new file after it is mounted, and the zygote restart of the guest library fixes
	// takes it
	// away again for about 7 s. The setup's lanes wait for it alongside, after those restarts (afterBoot); a serial
	// setup leaves it to here.
	sdcardReady := ab.SDCardReady
	if inst.Engine == engine.Next {
		// Not part of the new engine's first setup (ENGINE-DESIGN §3.3b): its
		// after-boot path does not touch /sdcard, so do not wait for it here.
		sdcardReady = true
	} else if !ab.SDCardChecked {
		prog.readySDCard()
		sdcardReady = m.waitSDCard(ctx, i)
	}
	if stopped := setupStopped(); stopped != nil {
		return launchedResult(res), stopped
	}
	if !sdcardReady {
		if err := ctxErr(ctx); err != nil {
			// cancelled in the middle of it: the setup is not done (no record of that, no boot record) and nobody does it now
			return launchedResult(res), m.startFailure(ctx, i, owed(err), unknownState)
		}
		m.Log.Warnf("实例 %d 开机后 /sdcard 在 %.0f 秒内一直写不进文件；先返回，稍后再写", i, sdcardMountWait.Seconds())
	}
	if trackedServices != nil && trackedServices.Expect.Proxy {
		trackedServices.Verified = true
		if err := m.writeNextServiceBoot(i, *trackedServices); err != nil {
			return launchedResult(res), m.startFailure(ctx, i, owed(err), unknownState)
		}
	}
	// The setup is done: status reports online from here, and the boot record below lets the boot watch register the
	// instance with the default adb server. A bridge task says starting first (bridgeboot.go): no online in between.
	opt.bridgeBoot.setUp()
	prog.ready.Finish()
	res.SetupPending = ab.SetupPending
	res.LanguagePending = ab.LanguagePending
	// The boot read before the setup, so a guest that rebooted during it is set up again by the watch. Unknown (adb
	// failed): the old record stays, which at worst makes the watch set this boot up once more.
	if bootID != "" {
		m.writeBootRecord(i, bootRecord{QemuPID: qemu.PID, QemuCreated: qemu.Created, BootID: bootID, NextRootOff: inst.NextPlay() && settings.NextKernelSU == "off"})
	}
	// The boot watch re-runs a start after a guest-only reboot; the new engine's
	// first version does not use it (ENGINE-DESIGN §3.3b, to be verified on a device).
	if opt.watchQemu == nil && inst.Engine != engine.Next {
		m.startBootWatch(i, qemu, inst.Engine)
	}
	// the setup is recorded as done: the boot screen gives the windows back within a look; not left to chance when this
	// start is about to return
	if opt.bridgeBoot == nil {
		overlay.Confirm(emuoverlay.ConfirmWait)
	}

	// the first-boot setup changed mas-avd.json (initialized, launcher, renderer): build the result from disk again.
	// An ordinary start is complete at ready, so use its caller's context.
	// A bridge update still has to verify the guest. Keep the close watcher
	// active while instanceInfo reads the native bridge property.
	if opt.bridgeRecovery {
		startCtx = ctx
	}
	res.Instance = m.instanceInfoAfterStart(startCtx, inst, &qemu)
	res.TotalSeconds = time.Since(t0).Seconds()
	res.qemu = qemu
	if opt.bridgeRecovery {
		if stopped := setupStopped(); stopped != nil {
			return launchedResult(res), stopped
		}
	} else if newStop() {
		return launchedResult(res), errBootStopped
	}
	prog.emit("done", fmt.Sprintf("实例 %d 已就绪（共 %.1f 秒）", i, res.TotalSeconds), progressTotal)
	return res, nil
}

// launchedResult is res when this call launched the emulator, nil otherwise. Only a call that launched a boot may
// hand its identity to a caller that shuts it down later; an adopt names a boot someone else started.
func launchedResult(res *StartResult) *StartResult {
	if res != nil && res.Launched {
		return res
	}
	return nil
}

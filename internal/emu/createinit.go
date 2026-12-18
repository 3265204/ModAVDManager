package emu

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/emu/bootwait"
	"modavd/internal/emu/provision"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/instsettings"
	"modavd/internal/root"
)

// A new instance is set up before create returns (10-30): one headless boot that runs the per-boot setup, the host
// IME, the first-boot setup (firstboot.go) and the bridge install with its cold boots (bridge.go; skipped with
// --no-bridge), then a normal shutdown (sync first) and a wait until qemu is gone. Its first start afterwards is as
// fast as any other. Until the setup is done the instance is "creating": status / list / info say so; start, set,
// bridge, delete and create on its index are refused as busy. A setup that fails leaves it "create_failed" with the
// reason and that boot's log; `create --resume <i>` runs the setup again (shutting down normally an emulator the
// failed one left running), delete removes it. Instances created
// before 0.2.0 have no creation state and keep doing that setup on their first start.
//
// State: instances.<i>.creationState ("creating" / "failed"), creationError, creationLog in mas-avd.json (removed
// once the setup is done; "creating" is written together with the instance's other keys, before it is listed), and
// the lock .mas_<i>.create.lock, held for the whole setup. "creating" without anybody holding that lock is a create
// that was killed half way: it reads as failed. While it runs, the setup's percentage (createProgress, by the steps
// done) is in .mas_<i>.create.progress, which status / list read as creation_progress.
// An explicit stop cancellation uses .mas_<i>.create.cancel to notify the creator across processes (createcancel.go).

const (
	creationCreating = provision.Creating
	creationFailed   = provision.Failed

	// DefaultCreateTimeout bounds create's whole setup (create --timeout): three boots, the bridge script, a shutdown.
	DefaultCreateTimeout = 20 * time.Minute
	// Disk setup and app compilation on a new guest can take longer than a normal boot.
	createBootTimeout = 10 * time.Minute
	// createStopTimeout bounds the shutdown at the end of the setup, also after the setup's own deadline passed.
	createStopTimeout = 3 * time.Minute

	interruptedCreation = provision.Interrupted
)

// Hooks for the tests (a setup without an emulator).
var (
	createStart   = (*Manager).Start
	createStop    = (*Manager).stopAndWait
	createCheck   = (*Manager).checkCreated
	createRunning = func(m *Manager, i int) (bool, error) { _, ok, err := m.findQemu(i); return ok, err }
	// createLaunchGoneWait bounds how long a shutdown waits for a launched emulator's qemu to register or the
	// launcher to exit (stopAndWait).
	createLaunchGoneWait = 30 * time.Second
)

// setupNew is the setup of a new instance (or a retry of one that failed); the create lock is held by the caller and
// released here. cfg is the instance's config.ini as the caller read it.
func (m *Manager) setupNew(ctx context.Context, i int, cfg *avd.Ini, req CreateRequest, lock *host.FileLock) (_ *InstanceInfo, retErr error) {
	defer lock.Unlock()
	defer func() {
		if retErr != nil {
			retErr = m.withCreateErrorState(i, retErr, true)
		}
	}()
	// a log older than this attempt is from an earlier boot of the index: not this failure's
	began := time.Now().Add(-2 * time.Second)
	if err := m.creationAttempt().Set(i, creationCreating, "", ""); err != nil {
		return nil, err
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = DefaultCreateTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	canceled := m.creationAttempt().WatchCancel(cctx, cancel, i)
	defer func() {
		cancel()
		<-canceled
		if err := os.Remove(m.creationAttempt().CancelPath(i)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			m.Log.Warnf("实例 %d 没清理新建取消标记: %v", i, err)
		}
	}()
	// Publish the attempt before any qemu probe / leftover shutdown, so stop --all
	// can find a resume even with no qemu. Before this point the new attempt is
	// not published; target discovery is a snapshot, not a barrier to future creates.
	if req.Resume {
		if err := m.stopCreateLeftover(ctx, i); err != nil {
			// the leftover being stopped booted earlier: its log is the one that matters
			m.recordCreationFailure(i, err, m.newestEmulatorLog(i, time.Time{}))
			return nil, err
		}
	}
	bridge := m.bridgeWanted(i, cfg)
	// the progress is also kept on disk, for status / list in other processes (AUTO-MAS, the manager)
	defer m.removeCreateProgress(i)
	boot := provision.StageBoot
	if req.Resume {
		boot = provision.StageColdBoot // the instance has booted before
	}
	plan := provision.Plan(boot, !m.initialized(i), bridge, root.CurrentPlatform().Linux())
	what := "开机设置、宿主输入法、首次初始化"
	if root.CurrentPlatform().Linux() {
		what = "首次初始化"
	}
	if bridge {
		what += "、arm64 执行桥"
	}
	k, _ := instanceEngine(m.Root, i)
	if k == engine.Next {
		plan = provision.NextPlan(boot, false)
		what = "首次初始化（关蓝牙）"
		if (&avd.Instance{Config: cfg, Engine: k}).NextPlay() {
			what = "Google Play 系统首次初始化"
			settings, _ := instsettings.Load(avd.Dir(m.Root, i), os.Getenv)
			if settings.NextKernelSU != "off" {
				plan = provision.NextPlan(boot, true)
			}
		}
	}
	prog := provision.NewProgress(i, plan, func() string {
		if mk, ok := m.readSetupMarker(i); ok {
			return mk.LogFile
		}
		return ""
	})
	timing := provision.NewTiming(m.Root, k, plan, time.Now(), DefaultCreateTimeout)
	// The CLI has no manager log. Keep the whole trace across reboots and
	// append after shutdown, when the emulator can no longer overwrite it.
	var trace strings.Builder
	logStep := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		m.Log.Infof("%s", line)
		if req.LogToInstance {
			trace.WriteString(instanceLogLine(line))
		}
	}
	var lastStep string
	var stepStart time.Time
	logElapsed := func(now time.Time) {
		if lastStep != "" && lastStep != "done" {
			logStep("create instance %d [%s] elapsed=%s", i, lastStep, now.Sub(stepStart).Round(time.Millisecond))
		}
	}
	prog.OnEvent(func(ev Progress) {
		now := time.Now()
		changed := lastStep != ev.Step
		if changed {
			logElapsed(now)
			lastStep, stepStart = ev.Step, now
		}
		// The boot heartbeat still goes to progress listeners and the
		// on-disk countdown, but repeat polls do not fill the setup log.
		if ev.Step != "boot" || changed || ev.BootComplete {
			logStep("create instance %d [%s] %s", i, ev.Step, ev.Message)
		}
		timing.Update(&ev, prog.Position(), now)
		m.writeCreateProgress(i, ev)
		if req.Progress != nil {
			req.Progress(ev)
		}
	})
	prog.Stage("create", fmt.Sprintf("实例 %d：后台无头开机，做完%s后正常关机（一般几分钟）", i, what))
	m.Log.Infof("实例 %d 新建后的初始化：后台无头开机，做完%s后正常关机", i, what)

	sr, err := createStart(m, cctx, i, StartOptions{creating: true, NoBridge: !bridge, Timeout: createBootTimeout, Progress: prog.Boot})
	logFile := ""
	if sr != nil {
		logFile = sr.LogFile
	}
	defer func() {
		logElapsed(time.Now())
		if trace.Len() > 0 {
			if logFile == "" {
				logFile = m.newestEmulatorLog(i, began)
			}
			appendInstanceLogText(logFile, trace.String())
		}
	}()

	if err == nil {
		err = createCheck(m, cctx, i, bridge, sr)
		if err == nil && bridge && sr.Launched && root.CurrentPlatform().Windows() {
			m.trimAfterBridge(cctx, i)
		}
	}
	// An installer rollback may still need the running guest. All other outcomes shut it down on a separate deadline.
	installerUnsafe := installerXNeedsRecovery(err)
	var stopErr error
	if !installerUnsafe {
		if err == nil {
			prog.Stage("create_stop", fmt.Sprintf("实例 %d 初始化做完，先 sync 再正常关机", i))
		} else {
			prog.PausedAt("create_stop", fmt.Sprintf("实例 %d 初始化没做完，先 sync 再正常关机", i))
		}
		sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), createStopTimeout)
		stopErr = createStop(m, context.WithValue(sctx, stopOriginKey{}, "create-final"), i)
		scancel()
		if err == nil && stopErr != nil {
			err = errs.Wrap(errs.As(stopErr).Code, stopErr, fmt.Sprintf("实例 %d 初始化做完了，但没能正常关机: %s", i, errs.As(stopErr).Message))
		}
	}
	if err == nil {
		err = m.creationAttempt().Finish(cctx, i)
	}
	if err != nil {
		switch {
		case installerUnsafe:
		case ctx.Err() == nil && cctx.Err() == context.DeadlineExceeded:
			err = errs.Wrap(errs.Timeout, err, fmt.Sprintf("实例 %d 新建后的初始化 %.0f 分钟没做完", i, timeout.Minutes()))
		case ctx.Err() != nil && errs.CodeOf(err) != errs.Canceled:
			err = errs.Wrap(errs.Canceled, err, "已取消")
		}
		// Start (including a bridge restart) can say it left qemu running. The
		// cleanup above has since stopped it; persist the final state instead.
		if errs.CodeOf(err) == errs.Canceled {
			if stopErr == nil {
				err = errs.Wrap(errs.Canceled, err, "新建初始化已取消，已关机")
			} else {
				// Keep the cancellation code, but do not hide that the cleanup could not
				// confirm the shutdown: the emulator may still be running in the background.
				err = errs.Wrap(errs.Canceled, err,
					fmt.Sprintf("新建初始化已取消，但关机未确认：%s", errs.As(stopErr).Message))
			}
		}
		if logFile == "" {
			logFile = m.newestEmulatorLog(i, began)
		}
		e := errs.As(err)
		m.recordCreationFailure(i, err, logFile)
		advice := e.Advice
		if !installerUnsafe {
			if errs.CodeOf(err) == errs.Canceled && stopErr != nil {
				// The background emulator may still be running: confirm the shutdown before
				// pointing the user at resuming or deleting the instance.
				advice = fmt.Sprintf("先用 modavd stop %d 确认关机", i)
			} else {
				advice = fmt.Sprintf("用 modavd create --resume %d 重新初始化，或者 modavd delete %d --yes 删掉", i, i)
			}
		}
		if logFile != "" {
			advice += "；日志见 " + logFile
		}
		return nil, &errs.Error{Code: e.Code, Message: fmt.Sprintf("ModAVD 实例 %d 新建失败：%s", i, e.Message),
			Advice: advice, Cause: err}
	}
	prog.Stage("done", fmt.Sprintf("实例 %d 新建完成，已关机；第一次开机不用再做初始化", i))
	if !req.Resume {
		if err := provision.SaveTiming(m.Root, k, timing); err != nil {
			m.Log.Debugf("create timing (%s): %v", k, err)
		}
	}
	m.Log.Infof("实例 %d 新建完成", i)
	return m.Info(ctx, i)
}

// trimAfterBridge is optional. Keep the shutdown budget and finishCreation's
// lock wait out of the time the discard probe and idle-maint request can use.
func (m *Manager) trimAfterBridge(ctx context.Context, i int) {
	deadline, ok := ctx.Deadline()
	until := deadline.Add(-createStopTimeout - stopLockWait)
	now := time.Now()
	if !ok || !until.After(now) {
		return
	}
	if limit := now.Add(autoTrimTimeout); limit.Before(until) {
		until = limit
	}
	trimCtx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	m.tryAutoTrim(trimCtx, i, true)
}

// stopCreateLeftover ends the failed attempt's qemu before a resume boots again.
// The create watcher must not cancel this shutdown or trigger a second cleanup
// try. Use the caller's context, as before, rather than the watched setup context.
func (m *Manager) stopCreateLeftover(ctx context.Context, i int) error {
	lock, err := m.lockBridgeOperation(i)
	if err != nil {
		return err
	}
	defer lock.Unlock()
	if err := m.overlayPendingError(i); err != nil {
		return err
	}
	running, err := createRunning(m, i)
	if err != nil {
		e := errs.As(err)
		return errs.Wrap(e.Code, err, e.Message).WithAdvice(e.Advice)
	}
	if !running {
		return nil
	}
	m.Log.Infof("实例 %d 上次新建时开的模拟器还开着，先正常关机再重新初始化", i)
	sctx, cancel := context.WithTimeout(ctx, createStopTimeout)
	defer cancel()
	if err := createStop(m, context.WithValue(sctx, stopOriginKey{}, "create-leftover"), i); err != nil {
		e := errs.As(err)
		return errs.Wrap(e.Code, err, fmt.Sprintf("ModAVD 实例 %d 上次新建时开的模拟器没能正常关掉: %s", i, e.Message)).
			WithAdvice(fmt.Sprintf("用 modavd stop %d 关掉它，再重试", i))
	}
	return nil
}

func (m *Manager) recordCreationFailure(i int, err error, logFile string) {
	if serr := m.creationAttempt().Set(i, creationFailed, errs.As(err).Message, logFile); serr != nil {
		m.Log.Warnf("实例 %d 没记下「新建失败」: %v", i, serr)
	}
}

// checkCreated: what the setup's boot was for is all there, read from the running guest before it shuts down.
func (m *Manager) checkCreated(ctx context.Context, i int, bridge bool, sr *StartResult) error {
	if k, _ := instanceEngine(m.Root, i); k == engine.Next {
		// Only the first-boot record is required. The host IME is optional
		// and the user may have chosen a different default.
		if meta := m.Root.InstanceMeta(i); meta == nil || !metaTruthy(meta.Get("initialized")) {
			return errs.New(errs.NotReady, "没做完：首次初始化")
		}
		return nil
	}
	var missing []string
	if root.CurrentPlatform().Windows() {
		if _, err := m.readRegional(i); err != nil {
			missing = append(missing, "语言/时区配置: "+err.Error())
		}
	}
	if meta := m.Root.InstanceMeta(i); meta == nil || !metaTruthy(meta.Get("initialized")) {
		missing = append(missing, "首次初始化")
	}
	if !sr.HostIME {
		channel, _ := m.hostImeChannel(true, sr.LogFile)
		if root.CurrentPlatform().Windows() || channel {
			missing = append(missing, "宿主输入法")
		}
	}
	if bridge && m.guestBridgeWithin(ctx, i, statusAdbTimeout) != bridgeProp {
		missing = append(missing, fmt.Sprintf("arm64 执行桥（日志见 logs 里的 modavd-bridge-%d-*.log）", i))
	}
	if len(missing) > 0 {
		msg := "没做完：" + strings.Join(missing, "、")
		if len(sr.Warnings) > 0 {
			msg += "；" + strings.Join(sr.Warnings, "；")
		}
		return errs.New(errs.NotReady, msg)
	}
	return nil
}

// stopAndWait shuts instance i down normally (sync first; Stop's own fallbacks) and waits for its qemu to exit.
func (m *Manager) stopAndWait(ctx context.Context, i int) error {
	running, err := createRunning(m, i)
	if err != nil {
		return err
	}
	if !running {
		if running, err = m.waitLaunchRegistration(ctx, i); err != nil {
			return err
		}
		if !running {
			return nil
		}
	}
	if _, err := m.Stop(ctx, i, StopOptions{creating: true, traceOrigin: stopOriginFrom(ctx)}); err != nil {
		return err
	}
	return m.waitQemuGone(ctx, i)
}

// waitLaunchRegistration: no qemu is registered. When this round's setup marker names a launched emulator.exe, its
// qemu may still register (the new engine is claimed only after it writes its registration), so wait for that or for
// the launcher to exit, within createLaunchGoneWait. registered=true when qemu showed up meanwhile. Neither
// confirmed: the shutdown state is unknown, and saying "already shut down" would be a lie. Never claims a qemu by
// process name.
func (m *Manager) waitLaunchRegistration(ctx context.Context, i int) (registered bool, err error) {
	mk, ok := m.readSetupMarker(i)
	if !ok || mk.EmulatorPID == 0 {
		return false, nil
	}
	launcher := host.Process{PID: mk.EmulatorPID, Created: mk.EmulatorCreated}
	deadline := time.Now().Add(createLaunchGoneWait)
	for {
		running, err := createRunning(m, i)
		if err != nil {
			return false, err
		}
		if running {
			return true, nil
		}
		if !launcher.Alive() {
			return false, nil
		}
		if time.Now().After(deadline) {
			return false, errs.Newf(errs.Timeout,
				"实例 %d 的启动器（pid %d）还在运行，但 qemu 一直没登记，关机状态不确定", i, mk.EmulatorPID).
				WithAdvice(fmt.Sprintf("稍后用 modavd stop %d 确认", i))
		}
		select {
		case <-ctx.Done():
			return false, errs.Wrap(errs.Canceled, ctx.Err(), "已取消")
		case <-time.After(time.Second):
		}
	}
}

func (m *Manager) createProgressStore() provision.ProgressStore {
	return provision.ProgressStore{Root: m.Root, Log: m.Log, WriteAtomic: writeFileReplace}
}

func (m *Manager) createProgressPath(i int) string        { return m.createProgressStore().Path(i) }
func (m *Manager) writeCreateProgress(i int, ev Progress) { m.createProgressStore().Write(i, ev) }
func (m *Manager) removeCreateProgress(i int)             { m.createProgressStore().Remove(i) }
func (m *Manager) createPercent(i int) (int, CreateETA)   { return m.createProgressStore().Read(i) }

// newestEmulatorLog is the newest logs\mas_<i>-*.log written at or after since ("" when none).
func (m *Manager) newestEmulatorLog(i int, since time.Time) string {
	files, err := managedLogFiles(m.Root.LogsDir())
	if err != nil {
		return ""
	}
	prefix := fmt.Sprintf("mas_%d-", i)
	best := logFile{}
	for _, f := range files {
		if strings.HasPrefix(f.Name, prefix) && strings.HasSuffix(f.Name, ".log") && !f.Mtime.Before(since) &&
			f.Mtime.After(best.Mtime) {
			best = f
		}
	}
	if best.Path == "" {
		return ""
	}
	return filepath.Clean(best.Path)
}

// nextCreateNeedsADB limits the first-boot probe to fresh rooted Play
// create launches, not normal starts, adoption or the post-install reboot.
func nextCreateNeedsADB(opt StartOptions, mode bootSetup, inst *avd.Instance, kernelSU string) bool {
	return opt.creating && !opt.nextRestarted && mode == setupLaunched && inst.NextPlay() && kernelSU != "off"
}

// Keep the instance boot lock and pinned QEMU in Manager during the readiness hint.
func (m *Manager) waitNextCreateADB(parent context.Context, i int, q host.Process, remaining time.Duration, heartbeat func(host.Process)) error {
	serial := m.Root.Ports().Serial(i)
	return bootwait.WaitUSB(parent, bootwait.USBRequest{
		Index: i, Serial: serial, Budget: bootwait.USBBudget(remaining, statusAdbTimeout, adbAfterBootWait), Poll: bootPollInterval, RegisterEvery: bootRegisterEvery,
	}, bootwait.USBBackend{
		CheckProcess: func() error {
			if context.Cause(parent) == errBootStopped || m.bootStopped(i, q) {
				return errBootStopped
			}
			if q.PID == 0 || q.Created == 0 || !q.Alive() {
				return errs.Newf(errs.LaunchFailed, "实例 %d 的模拟器（pid %d）已不在运行", i, q.PID)
			}
			return nil
		},
		Heartbeat: func() {
			if heartbeat != nil {
				heartbeat(q)
			}
		},
		Probe: func(ctx context.Context) adb.Result {
			return m.ADB.Run(ctx, adb.RunOptions{Serial: serial, Timeout: statusAdbTimeout, TotalTimeout: true}, "shell", bootwait.USBProbe)
		},
		Register: func(ctx context.Context) bool { return registerBooted(ctx, m, i) },
		OnTimeout: func() {
			m.Log.Warnf("实例 %d 已开机，但等待初始化前的私有 adb 连接稳定超时；继续正常初始化", i)
		},
	})
}

package emu

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/emu/bootprogress"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/root"
)

// waitSDCard waits up to sdcardMountWait until a new file can be created in /sdcard (and removed again). Being
// mounted, or test -w, is not enough: right after the mount both say yes while creating a file still fails with
// EPERM. A timeout is only a warning: the emulator is usable, the caller's write fails visibly if it is still too early.
func (m *Manager) waitSDCard(ctx context.Context, i int) bool {
	return pollUntil(ctx, sdcardMountWait, 500*time.Millisecond, func() bool {
		return m.shell(ctx, i, sdcardProbe, statusAdbTimeout).Code == 0
	})
}

// sdcardProbe creates and removes a file in /sdcard as the shell user (whom apps and AUTO-MAS's adb push write as).
const sdcardProbe = "f=/sdcard/.modavd-sdcard-check; touch $f && rm -f $f"

// pollUntil calls ok (at least once) every interval until it returns true (true), limit has passed or ctx ends
// (false).
func pollUntil(ctx context.Context, limit, every time.Duration, ok func() bool) bool {
	deadline := time.Now().Add(limit)
	for {
		if ctx.Err() != nil {
			return false
		}
		if ok() {
			return true
		}
		if !time.Now().Before(deadline) || !sleepOrDone(ctx, every) {
			return false
		}
	}
}

// waitBoot polls sys.boot_completed every second until it is 1 (AUTO-MAS _wait_boot). An instance this call launched
// is not re-registered meanwhile (it has not registered with the private server yet, which is normal); an adopted
// one may have missed a server restart and is. Fails when the deadline passes, when emulator.exe has exited while
// no qemu is there, or when the adopted qemu is gone. onQemu, when set, is told the qemu process each time the scan
// finds it (the setup marker records it the first time). stopSeen, when set and a qemu was adopted, is set to true
// once a stop of this instance is seen holding its lock (relaunchAfterAdoptedGone). early, when set, runs each time
// adb answers before the boot has completed, until it returns true (earlyGuestFixes).
func (m *Manager) waitBoot(ctx context.Context, i int, timeout time.Duration, emulator, adopted *host.Process,
	logPath string, prog *progressor, onQemu func(host.Process), stopSeen *bool, early func() bool) (host.Process, error) {
	launched := emulator != nil
	// The new engine does not write the classic bootcompleted.ini: its boot is read
	// from sys.boot_completed alone (the getprop below), never from that file.
	nextEngine := false
	if k, ok := instanceEngine(m.Root, i); ok && k == engine.Next {
		nextEngine = true
	}
	started := time.Now()
	deadline := started.Add(timeout)
	tick := bootTickInterval
	if prog != nil && prog.bootTick > 0 {
		tick = prog.bootTick
	}
	nextTick, nextReport := started.Add(tick), started.Add(bootReportInterval)
	// booted: when the emulator was first seen to report Android booted; lastRegister: the last RegisterBooted try
	var booted, lastRegister time.Time
	var unauth unauthorizedWatch
	trace := bootTiming(ctx)
	sawADB := false
	wokeOnReport := false // the wait was cut short by bootcompleted.ini (see the sleep below)
	for {
		if err := ctxErr(ctx); err != nil {
			return host.Process{}, err
		}
		p, found, err := waitBootFindQemu(m, i)
		if err != nil {
			return host.Process{}, err
		}
		replaced := found && adopted != nil && differentBootProcess(*adopted, p)
		if replaced {
			found = false // neither register nor probe the replacement on the old boot's behalf
		}
		if found && onQemu != nil {
			// before the getprop, which may take seconds: a cancel then must find qemu already recorded
			onQemu(p)
		}
		answered := false
		if found {
			if m.bootStopped(i, p) {
				return host.Process{}, errBootStopped
			}
			if m.bootWindowClosingFor(i, p) {
				return host.Process{}, errBootClosing
			}
			var done bool
			done, answered = waitBootProbe(m, ctx, i, statusAdbTimeout, !launched)
			if trace != nil && !sawADB && (done || answered) {
				sawADB = true
				trace.Event("adb-first-answer", "observed")
			}
			if context.Cause(ctx) == errBootStopped || m.bootStopped(i, p) {
				return host.Process{}, errBootStopped
			}
			if done {
				return p, nil
			}
			if nextEngine && answered {
				// adb answered the boot probe: any "unauthorized" streak is over (a restart already made, and
				// its registration, stay)
				unauth.since = time.Time{}
			}
			if answered && early != nil && early() {
				early = nil
				continue // ask getprop again right away
			}
			if nextEngine && !answered {
				again, err := m.recoverUnauthorized(ctx, i, &unauth)
				if err != nil {
					return host.Process{}, err
				}
				if again {
					continue // ask getprop again right away
				}
			}
		}
		if err := ctxErr(ctx); err != nil {
			return host.Process{}, err
		}
		// Android is up but adb does not answer: register the instance with a private server that came up (or was
		// restarted) after the emulator's own registration, and stop waiting once that has not helped for a while.
		if found {
			// (adb answering, only not booted yet, is the moment between the guest's report and the emulator's file)
			if booted.IsZero() && !answered && !nextEngine && emulatorReportedBoot(m.Root, i, p) {
				booted = time.Now()
				m.Log.Infof("实例 %d 的模拟器已报告安卓开机完成，等私有 adb 连上", i)
			}
			if !booted.IsZero() {
				if time.Since(lastRegister) >= bootRegisterEvery {
					lastRegister = time.Now()
					if registerBooted(ctx, m, i) {
						continue // ask getprop again right away
					}
				}
				if time.Since(booted) >= adbAfterBootWait {
					return host.Process{}, m.adbUnusableAfterBoot(i, booted)
				}
			}
		}
		if adopted != nil && stopSeen != nil && !*stopSeen && m.lockHeld(i, "stop") {
			*stopSeen = true
		}
		if adopted != nil && (replaced || !found && !adopted.Alive()) {
			return host.Process{}, errs.Wrap(errs.LaunchFailed, errAdoptedGone,
				fmt.Sprintf("ModAVD 实例 %d 的模拟器（pid %d）在等安卓开机时退出了", i, adopted.PID))
		}
		if !time.Now().Before(deadline) {
			if !booted.IsZero() {
				return host.Process{}, m.adbUnusableAfterBoot(i, booted)
			}
			return host.Process{}, bootTimeoutError(i, timeout, m.Root.LogsDir(), logPath)
		}
		if !found && emulator != nil && !emulator.Alive() {
			code := "未知"
			if c, ok := emulator.ExitCode(); ok {
				code = strconv.FormatUint(uint64(c), 10)
			}
			return host.Process{}, emulatorExitedError(i, code, logPath)
		}
		if now := time.Now(); !now.Before(nextTick) && prog != nil {
			// the bar by the instance's recent boot times (bootprogress.WaitDone), not by the timeout: moved when it grows, and the
			// wait is named at least every bootReportInterval
			elapsed := now.Sub(started)
			if done := bootprogress.WaitDone(elapsed, prog.bootExpect); done > prog.last || !now.Before(nextReport) {
				prog.emit("boot", fmt.Sprintf("实例 %d 等安卓开机，已 %.0f 秒", i, elapsed.Seconds()), done)
				nextReport = now.Add(bootReportInterval)
			}
			nextTick = now.Add(tick)
		}
		// the emulator writes bootcompleted.ini when the guest reports the boot done: asked again at once then, not up to
		// a poll later (half a second of every boot on average)
		// (once per boot: should getprop still say no, the polls go on at their pace)
		watch := !nextEngine && found && booted.IsZero() && !wokeOnReport
		if !sleepUntilReported(ctx, bootPollInterval, func() bool {
			if watch && emulatorReportedBoot(m.Root, i, p) {
				wokeOnReport = true
			}
			return wokeOnReport && watch
		}) {
			return host.Process{}, ctxErr(ctx)
		}
	}
}

// bootReportPoll: how often the boot wait looks at bootcompleted.ini between two polls (a stat, no adb).
var bootReportPoll = 100 * time.Millisecond

// sleepUntilReported sleeps d, or less once reported says yes (looked at every bootReportPoll); false when ctx ended.
func sleepUntilReported(ctx context.Context, d time.Duration, reported func() bool) bool {
	end := time.Now().Add(d)
	for {
		left := time.Until(end)
		if left <= 0 {
			return true
		}
		if !sleepOrDone(ctx, min(left, bootReportPoll)) {
			return false
		}
		if reported() {
			return true
		}
	}
}

var (
	// adbAfterBootWait: how long the boot wait goes on once the emulator has reported Android booted while adb still
	// does not answer. adb normally answers before the boot completes; the rest of the timeout would only be waited
	// out (a user's create waited 300 s for an Android that had booted after 72 s).
	adbAfterBootWait = 60 * time.Second
	// bootRegisterEvery: how often the boot wait tries RegisterBooted meanwhile.
	bootRegisterEvery = 10 * time.Second
)

// emulatorReportedBoot: the emulator of qemu has reported Android booted. It deletes avd\mas_<i>.avd\bootcompleted.ini
// when it launches and writes it when the guest reports boot completion, so a file no older than qemu is this boot's.
var emulatorReportedBoot = func(r *root.Root, i int, qemu host.Process) bool {
	started := qemu.StartedAt()
	fi, err := os.Stat(filepath.Join(avd.Dir(r, i), "bootcompleted.ini"))
	return err == nil && !started.IsZero() && !fi.ModTime().Before(started)
}

// waitBootFindQemu is the boot wait's process scan (a variable for the tests).
var waitBootFindQemu = func(m *Manager, i int) (host.Process, bool, error) { return m.findQemu(i) }

// waitBootProbe is the boot wait's getprop (a variable for the tests).
var waitBootProbe = (*Manager).bootProbe

// registerBooted is adb's RegisterBooted for instance i (a variable for the tests).
var registerBooted = func(ctx context.Context, m *Manager, i int) bool {
	return m.ADB.RegisterBooted(ctx, m.Root.Ports().Serial(i))
}

var (
	// adbUnauthorizedFor: how long a new-engine boot wait has to see the private adb server answer "unauthorized"
	// without a break before it restarts that server. A user build's adbd asks the host for its key; a moment of
	// "unauthorized" while adbd and the server settle is normal.
	adbUnauthorizedFor = 10 * time.Second
	// adbUnauthorizedAfterRestart: how long it may stay unauthorized after the restart before the wait gives up with an
	// explanation, instead of waiting out the whole boot timeout.
	adbUnauthorizedAfterRestart = 30 * time.Second
	// adbUnauthorizedEvery: how often the boot wait asks whether the answer is "unauthorized".
	adbUnauthorizedEvery = 5 * time.Second
)

// waitBootUnauthorized: `adb get-state` of instance i fails with "unauthorized" (a variable for the tests). bootProbe
// drops the output of its getprop, and every other failure looks the same there.
var waitBootUnauthorized = func(ctx context.Context, m *Manager, i int) bool {
	res := m.ADB.Run(ctx, adb.RunOptions{Serial: m.Root.Ports().Serial(i), Timeout: statusAdbTimeout}, "get-state")
	return res.Code != 0 && strings.Contains(strings.ToLower(res.Out), "unauthorized")
}

// restartPrivateAdb restarts the root's private adb server (a variable for the tests).
var restartPrivateAdb = func(ctx context.Context, m *Manager) (bool, error) { return m.ADB.RestartServer(ctx) }

// otherInstanceOnline: another instance of this root answers "device" on the private adb server (a variable for the
// tests). One that does is a reason not to restart the server (that would interrupt it), not a sign that the key fits:
// the classic engine accepts the key without checking it (ModAVD/ModAVD#662).
var otherInstanceOnline = func(ctx context.Context, m *Manager, i int) bool {
	res := m.ADB.Run(ctx, adb.RunOptions{Timeout: statusAdbTimeout}, "devices")
	if res.Code != 0 {
		return false
	}
	mine := m.Root.Ports().Serial(i)
	for line := range strings.SplitSeq(res.Out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] != mine && f[1] == "device" && strings.HasPrefix(f[0], "emulator-") {
			return true
		}
	}
	return false
}

// unauthorizedWatch is what a new-engine boot wait knows about adb answering "unauthorized" (ModAVD/ModAVD#662): a
// user-build image's adbd trusts the key the emulator put into a new instance at its first boot, and a private adb server that another
// program started (another account, or elevated) loads another key and stays unauthorized for good.
type unauthorizedWatch struct {
	checked      time.Time // the last ask
	since        time.Time // unauthorized has been the answer without a break since then; zero when it is not
	restarted    bool      // the private server was restarted already (once per boot wait)
	lastRegister time.Time // the last RegisterBooted try after the restart
}

// recoverUnauthorized is called while a new-engine instance's adb does not answer the boot probe. Sees whether the
// private server says "unauthorized" (asked at most every adbUnauthorizedEvery); after adbUnauthorizedFor of that it
// restarts the server once, which loads this process's own keys, and registers the instance with it (the emulator
// registered only with the old one); when it is still unauthorized adbUnauthorizedAfterRestart later, that is the error.
// again: ask the boot probe right away.
func (m *Manager) recoverUnauthorized(ctx context.Context, i int, w *unauthorizedWatch) (again bool, err error) {
	if !w.checked.IsZero() && time.Since(w.checked) < adbUnauthorizedEvery {
		return false, nil
	}
	unauthorized := waitBootUnauthorized(ctx, m, i)
	w.checked = time.Now()
	if !unauthorized {
		w.since = time.Time{}
		// the restarted server knows nobody: register the instance with it until it answers
		if w.restarted && time.Since(w.lastRegister) >= bootRegisterEvery {
			w.lastRegister = time.Now()
			return registerBooted(ctx, m, i), nil
		}
		return false, nil
	}
	if w.since.IsZero() {
		w.since = w.checked
	}
	seen := w.checked.Sub(w.since)
	if w.restarted {
		if seen >= adbUnauthorizedAfterRestart {
			return false, m.adbUnauthorizedError(i, seen)
		}
		return false, nil
	}
	if seen < adbUnauthorizedFor {
		return false, nil
	}
	if otherInstanceOnline(ctx, m, i) {
		return false, m.adbUnauthorizedOtherInstanceError(i)
	}
	w.restarted = true
	w.since = time.Time{}
	m.Log.Warnf("实例 %d 的 adb 拒绝了私有 adb server（unauthorized）：这个 adb server 用的密钥和模拟器交给实例的不一样，"+
		"多半是别的程序以别的账户或管理员身份启动的。重启一次私有 adb server（端口 %d）。%s",
		i, m.Root.AdbServerPort(), adbKeyEnvNote())
	up, rerr := restartPrivateAdb(ctx, m)
	if rerr == nil && !up {
		rerr = errs.New(errs.Internal, "重启后私有 adb server 没有监听上")
	}
	if rerr != nil {
		return false, errs.Wrap(errs.CodeOf(rerr), rerr,
			fmt.Sprintf("ModAVD 实例 %d 的私有 adb server（端口 %d）重启失败: %s", i, m.Root.AdbServerPort(), errs.As(rerr).Message))
	}
	w.lastRegister = time.Now()
	return registerBooted(ctx, m, i), nil
}

// adbKeyEnvNote names the environment variables that decide which adbkey the emulator hands to the guest and which
// one adb loads (empty when none is set).
func adbKeyEnvNote() string {
	var set []string
	for _, k := range []string{"ANDROID_EMULATOR_HOME", "ANDROID_PREFS_ROOT", "ANDROID_SDK_HOME", "ADB_VENDOR_KEYS"} {
		if v := os.Getenv(k); v != "" {
			set = append(set, k+"="+v)
		}
	}
	if len(set) == 0 {
		return ""
	}
	return "这台电脑上设了：" + strings.Join(set, "；")
}

// adbUnauthorizedError is the boot wait's error when the private adb server still refuses the instance after it
// was restarted: Android is up, only the keys do not fit.
func (m *Manager) adbUnauthorizedError(i int, seen time.Duration) error {
	msg := fmt.Sprintf("ModAVD 实例 %d 的安卓已经开好了，但重启私有 adb（端口 %d）一次之后，实例仍然连续 %.0f 秒拒绝它（unauthorized）。"+
		"多半是环境变量 ANDROID_EMULATOR_HOME / ANDROID_PREFS_ROOT / ANDROID_SDK_HOME 让模拟器用了另一份 adbkey，"+
		"和 adb 用的 %%USERPROFILE%%\\.android\\adbkey 不是同一份，或者别的程序又以别的账户重启了 adb server",
		i, m.Root.AdbServerPort(), seen.Seconds())
	if note := adbKeyEnvNote(); note != "" {
		msg += "；" + note
	}
	return errs.New(errs.Timeout, msg+"。日志见 "+m.Root.LogsDir())
}

// adbUnauthorizedOtherInstanceError is the boot wait's error when adb refuses instance i while another instance of
// the same private server is online: a restart would interrupt that one, so the restart is skipped and the user is
// asked to retry once the others are idle and shut down.
func (m *Manager) adbUnauthorizedOtherInstanceError(i int) error {
	msg := fmt.Sprintf("ModAVD 实例 %d 的 adb 拒绝了私有 adb server（unauthorized）。同一个 adb server 下还有别的实例在线，"+
		"为避免中断它们，这次没有尝试重启 adb server；请等它们空闲并正常关机后再重试开机", i)
	return errs.New(errs.Timeout, msg+"。日志见 "+m.Root.LogsDir())
}

// adbUnusableAfterBoot is the boot wait's error when Android has booted but adb never answered: says so, with the
// last line of the adb server's own log.
func (m *Manager) adbUnusableAfterBoot(i int, booted time.Time) error {
	msg := fmt.Sprintf("ModAVD 实例 %d 的安卓已经开好了（模拟器报告开机完成），但之后 %.0f 秒里私有 adb（端口 %d）一直用不了",
		i, time.Since(booted).Seconds(), m.Root.AdbServerPort())
	if last := adb.ServerLogLast(m.Root); last != "" {
		msg += "；adb 自己的日志最后一行：" + last
	}
	return errs.New(errs.Timeout, msg+"。日志见 "+m.Root.LogsDir())
}

var errBootClosing = errs.Wrap(errs.Canceled, context.Canceled, "已取消")
var errBootStopped = errs.WithDetail(errs.New(errs.Canceled, "开机被关机打断"), errs.Reason, "stopped")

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

func differentBootProcess(old, now host.Process) bool {
	return old.PID != 0 && (old.PID != now.PID || old.Created != 0 && now.Created != 0 && old.Created != now.Created)
}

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
var errAdoptedGone = errors.New("adopted qemu exited before boot completed")

// relaunchAfterAdoptedGone: the start boots the instance itself after the qemu it adopted exited before Android was
// up (err is errAdoptedGone). That is a guest which was powering off and no longer answered adb when the start looked
// (the window's ×, measured 11-02: adb goes about 1.3 s after the click, qemu 5–8 s), so only in the first round,
// never for the boot watch, only when the exit came within shutdownExitWait of the adopt, and only when no stop of
// this instance was seen meanwhile. A qemu adopted for longer, or ended by a stop (modavd stop, AUTO-MAS stopping a
// start it gave up on), was turned off on purpose: booting it again would overrule that.
func relaunchAfterAdoptedGone(round int, watch bool, err error, adoptedFor time.Duration, stopSeen bool) bool {
	return round == 1 && !watch && errors.Is(err, errAdoptedGone) && adoptedFor <= shutdownExitWait && !stopSeen
}

// shutdownExitWait is how long a start waits for the qemu of a guest that is powering off to exit. The emulator's own
// safe shutdown (the window's ×) gives Android 15 s and ends itself 25 s after the click at the latest; AUTO-MAS's
// close and modavd stop end it within 28 s. A variable for tests.
var shutdownExitWait = 30 * time.Second

// guestShuttingDown: the guest of instance i has been told to power off (sys.powerctl, see poweringOff) without a stop
// of ours: the window's × (the emulator asks Android to shut down and quits once it is off), AUTO-MAS's own close,
// another tool. qemu keeps running until Android is down (5 to 20 s) and sys.boot_completed stays 1 while adb still
// answers, so a start would otherwise adopt an instance that is about to vanish and report it online. false when adb
// does not answer.
func (m *Manager) guestShuttingDown(ctx context.Context, i int) bool {
	res := m.shell(ctx, i, "getprop sys.powerctl", statusAdbTimeout)
	return res.Code == 0 && poweringOff(res.Out)
}

// poweringOff: v, a value of sys.powerctl, powers the guest off ("shutdown" or "shutdown,<reason>"). A reboot keeps
// qemu running, and the boot wait sees it through.
func poweringOff(v string) bool {
	v = strings.TrimSpace(v)
	return v == "shutdown" || strings.HasPrefix(v, "shutdown,")
}

// waitShutdown waits up to shutdownExitWait for qemu p of instance i, whose guest is powering off, to exit and then
// scans for the instance's qemu again: found when someone launched it meanwhile (the start adopts that one). Busy when
// p is still there at the end.
func (m *Manager) waitShutdown(ctx context.Context, i int, p host.Process, prog *progressor) (host.Process, bool, error) {
	m.Log.Infof("ModAVD 实例 %d 正在关机（模拟器 pid %d 还没退出），等它关完再开机", i, p.PID)
	prog.emit("launch", fmt.Sprintf("实例 %d 正在关机，等它关完再开机", i), progressLaunch/2)
	if !waitQemuExit(ctx, p, shutdownExitWait) {
		if err := ctxErr(ctx); err != nil {
			return host.Process{}, false, err
		}
		return host.Process{}, false, errs.WithDetails(errs.Newf(errs.Busy, "ModAVD 实例 %d 正在关机，等了 %.0f 秒模拟器（pid %d）还没退出", i,
			shutdownExitWait.Seconds(), p.PID).WithAdvice(fmt.Sprintf("稍后再开机；一直关不掉的话先 modavd stop %d", i)), map[string]string{errs.Reason: "stopping"})
	}
	return m.findQemu(i)
}

// sleepOrDone sleeps d; false when ctx ended first.
func sleepOrDone(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

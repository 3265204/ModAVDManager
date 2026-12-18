//go:build windows

package emu

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"modavd/internal/adb"
	"modavd/internal/errs"
	"modavd/internal/win"
)

// Installing on an instance whose qemu does not run is Unsupported, decided by the Manager's own process scan before
// any adb command (not even getprop). checkAPKPath / installResultLine are tested in status_test.go.
func TestInstallAPKNotRunning(t *testing.T) {
	m, i := opsTestInstance(t)
	apk := filepath.Join(opsTestTempDir(t), "game.apk")
	if err := os.WriteFile(apk, []byte("PK"), 0o644); err != nil {
		t.Fatal(err)
	}
	asked := qemuScanRecorder(t)
	_, err := m.InstallAPK(context.Background(), i, apk)
	if errs.CodeOf(err) != errs.Unsupported || !strings.Contains(err.Error(), "没有开机，请先开机再安装 APK") {
		t.Fatalf("install: %v", err)
	}
	if len(*asked) != 1 || !slices.Equal((*asked)[0], []int{i}) {
		t.Fatalf("scans = %v", *asked)
	}
	// The path is checked first: a bad one never gets to the scan.
	if _, err := m.InstallAPK(context.Background(), i, filepath.Join(filepath.Dir(apk), "missing.apk")); errs.CodeOf(err) != errs.InvalidArgument {
		t.Fatalf("missing apk: %v", err)
	}
	if len(*asked) != 1 {
		t.Fatalf("a bad path scanned: %v", *asked)
	}
}

// installTestAPK is an instance and an .apk file to install on it (never really installed: no qemu runs).
func installTestAPK(t *testing.T) (*Manager, int, string) {
	t.Helper()
	m, i := opsTestInstance(t)
	apk := filepath.Join(opsTestTempDir(t), "game.apk")
	if err := os.WriteFile(apk, []byte("PK"), 0o644); err != nil {
		t.Fatal(err)
	}
	savedWait, savedPoll := installGuestLockWait, installGuestLockPoll
	t.Cleanup(func() { installGuestLockWait, installGuestLockPoll = savedWait, savedPoll })
	installGuestLockPoll = 10 * time.Millisecond
	return m, i, apk
}

// While a start holds the guest lock (mounting the Vulkan fix restarts zygote) an install waits up to
// installGuestLockWait for it, then is Busy without having looked at the instance at all.
func TestInstallAPKGuestLockBusy(t *testing.T) {
	m, i, apk := installTestAPK(t)
	installGuestLockWait = 150 * time.Millisecond
	l, ok, err := win.TryLock(m.guestLockPath(i))
	if err != nil || !ok {
		t.Fatalf("TryLock: %v %v", ok, err)
	}
	defer l.Unlock()
	asked := qemuScanRecorder(t)
	started := time.Now()
	_, err = m.InstallAPK(context.Background(), i, apk)
	if errs.CodeOf(err) != errs.Busy || !strings.HasPrefix(err.Error(), fmt.Sprintf("实例 %d 正在挂驱动补丁，稍后再装", i)) {
		t.Fatalf("install: %v (%s)", err, errs.CodeOf(err))
	}
	wantErrorDetails(t, err, map[string]string{errs.Reason: "locked", errs.Lock: "guest"})
	if d := time.Since(started); d < installGuestLockWait {
		t.Fatalf("gave up after %v", d)
	}
	if len(*asked) != 0 {
		t.Fatalf("looked at the instance without the guest lock: %v", *asked)
	}

	// A cancel ends the wait.
	installGuestLockWait = 5 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if _, err := m.InstallAPK(ctx, i, apk); errs.CodeOf(err) != errs.Canceled {
		t.Fatalf("canceled: %v", err)
	}
}

// Once the start lets go of the guest lock the install goes on, holding the lock itself through the online check (and
// the adb install after it), and lets go when it returns.
func TestInstallAPKHoldsGuestLock(t *testing.T) {
	m, i, apk := installTestAPK(t)
	installGuestLockWait = 5 * time.Second
	l, ok, err := win.TryLock(m.guestLockPath(i))
	if err != nil || !ok {
		t.Fatalf("TryLock: %v %v", ok, err)
	}
	go func() { time.Sleep(100 * time.Millisecond); l.Unlock() }()
	var scans atomic.Int32
	var heldDuringScan atomic.Bool
	saved := qemuScan
	t.Cleanup(func() { qemuScan = saved })
	qemuScan = func([]int) map[int]win.Process {
		scans.Add(1)
		heldDuringScan.Store(m.lockHeld(i, "guest"))
		return map[int]win.Process{} // not running: Unsupported, no adb
	}
	started := time.Now()
	_, err = m.InstallAPK(context.Background(), i, apk)
	if errs.CodeOf(err) != errs.Unsupported {
		t.Fatalf("install: %v", err)
	}
	if d := time.Since(started); d < 100*time.Millisecond {
		t.Fatalf("did not wait for the start's guest lock (%v)", d)
	}
	if scans.Load() != 1 || !heldDuringScan.Load() {
		t.Fatalf("scans %d, guest lock held during the check: %v", scans.Load(), heldDuringScan.Load())
	}
	if m.guestLockPath(i) != m.lockPath(i, "guest") {
		t.Fatalf("guest lock path %s", m.guestLockPath(i))
	}
	if m.lockHeld(i, "guest") {
		t.Fatal("guest lock still held after the install returned")
	}
}

// launchTestManager is an instance whose qemu "runs" (the process scan finds one), with a fake guest for the app and
// a start step that must never be reached: LaunchApp opens apps, it does not boot anything.
func launchTestManager(t *testing.T, running bool, f *fakeApp) (m *Manager, i int, scans, guests, boots *atomic.Int32) {
	t.Helper()
	m, i = opsTestInstance(t)
	scans, guests, boots = new(atomic.Int32), new(atomic.Int32), new(atomic.Int32)
	savedScan, savedGuest, savedBoot := qemuScan, appGuestOf, startBootedStep
	t.Cleanup(func() { qemuScan, appGuestOf, startBootedStep = savedScan, savedGuest, savedBoot })
	qemuScan = func([]int) map[int]win.Process {
		scans.Add(1)
		if running {
			return map[int]win.Process{i: {PID: 4242, Created: 1_000_500}}
		}
		return map[int]win.Process{}
	}
	appGuestOf = func(*Manager, int) appGuest {
		guests.Add(1)
		return f.guest()
	}
	startBootedStep = func(*Manager, context.Context, int, StartOptions) (*StartResult, error) {
		boots.Add(1)
		t.Error("launch went into a start")
		return nil, errs.New(errs.Internal, "no boot here")
	}
	return m, i, scans, guests, boots
}

func TestLaunchAppNotRunningNeverBoots(t *testing.T) {
	f := &fakeApp{t: t, pmPath: adb.Result{Out: installed}}
	m, i, scans, guests, boots := launchTestManager(t, false, f)
	res, err := m.LaunchApp(context.Background(), i, AppTarget{Package: "com.example.app"})
	if res != nil || errs.CodeOf(err) != errs.Unsupported || errs.ExitCode(err) != 4 ||
		!strings.Contains(err.Error(), "没有在运行") {
		t.Fatalf("%+v, %v", res, err)
	}
	if scans.Load() != 1 || guests.Load() != 0 || boots.Load() != 0 || len(f.commands) != 0 {
		t.Errorf("scans %d, guests %d, boots %d, commands %q", scans.Load(), guests.Load(), boots.Load(), f.commands)
	}
}

// A bad name is invalid_argument before the instance is looked at (no process scan, no guest).
func TestLaunchAppChecksTheTargetFirst(t *testing.T) {
	f := &fakeApp{t: t}
	m, i, scans, guests, _ := launchTestManager(t, true, f)
	for _, bad := range []AppTarget{
		{Package: ""}, {Package: "app"}, {Package: "com.x;reboot"}, {Package: "com.x", Activity: ".A$B"}, {Package: "com.x", Activity: "a b"},
	} {
		if _, err := m.LaunchApp(context.Background(), i, bad); errs.CodeOf(err) != errs.InvalidArgument {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := m.LaunchApp(context.Background(), 5, AppTarget{Package: "com.example.app"}); errs.CodeOf(err) != errs.InvalidArgument {
		t.Errorf("index 5: %v", err)
	}
	if scans.Load() != 0 || guests.Load() != 0 {
		t.Errorf("looked at the instance: scans %d, guests %d", scans.Load(), guests.Load())
	}
}

func TestLaunchAppOnRunningInstance(t *testing.T) {
	const pkg = "com.example.app"
	front := topOf(pkg + "/.Main")
	home := topOf("com.android.launcher3/.Launcher")
	for _, c := range []struct {
		name   string
		target AppTarget
		pre    string
		want   string
		starts int
	}{
		{"cold", AppTarget{Package: pkg}, "pid: \r\n" + home, AppLaunched, 1},
		{"resumed", AppTarget{Package: pkg}, "pid: 77\r\n" + home, AppResumed, 1},
		{"already running", AppTarget{Package: pkg}, "pid: 77\r\n" + front, AppAlreadyRunning, 0},
		{"activity, in front", AppTarget{Package: pkg, Activity: ".Main"}, "pid: 77\r\n" + front, AppResumed, 1},
	} {
		f := &fakeApp{t: t, pmPath: adb.Result{Out: installed}, resolve: adb.Result{Out: pkg + "/.Main\r\n"},
			pre: &adb.Result{Out: c.pre}, tops: []string{front}}
		m, i, _, guests, boots := launchTestManager(t, true, f)
		res, err := m.LaunchApp(context.Background(), i, c.target)
		if err != nil || res == nil || res.Instance != i || res.App == nil || !res.App.OK || res.App.State != c.want {
			t.Fatalf("%s: %+v, %v", c.name, res, err)
		}
		if amStarts(f) != c.starts || guests.Load() != 1 || boots.Load() != 0 {
			t.Errorf("%s: am start %d, guests %d, boots %d: %q", c.name, amStarts(f), guests.Load(), boots.Load(), f.commands)
		}
		b, _ := json.Marshal(res)
		var got struct {
			Instance int
			App      struct {
				Package, State string
				OK             bool
			}
		}
		if err := json.Unmarshal(b, &got); err != nil || got.Instance != i || got.App.Package != pkg || !got.App.OK || got.App.State != c.want {
			t.Errorf("%s: JSON %s (%v)", c.name, b, err)
		}
	}
}

// An app that cannot be opened is the result's failure (the exit code comes from it), not an error of the call.
func TestLaunchAppFailureIsTheResults(t *testing.T) {
	f := &fakeApp{t: t, pmPath: adb.Result{Code: 1}}
	m, i, _, _, _ := launchTestManager(t, true, f)
	res, err := m.LaunchApp(context.Background(), i, AppTarget{Package: "com.example.missing"})
	if err != nil || res == nil || res.App == nil || res.App.OK || res.App.State != "" ||
		res.App.Code != errs.AppNotInstalled || errs.ExitCode(res.App.Err()) != 3 {
		t.Fatalf("%+v, %v", res, err)
	}
}

// While a start (boot, after-boot setup, the bridge's install and restarts) or a stop holds the instance, launch is busy
// and touches nothing: a start still booting has no qemu to find yet, so that is busy too and not "not running".
func TestLaunchAppBusyWhileStartOrStop(t *testing.T) {
	for _, c := range []struct {
		lock    string
		running bool
		text    string
	}{
		{"stop", true, "正在关机"},
		{"start", true, "正在开机"},
		{"start", false, "正在开机"},
		{"stop", false, "正在关机"},
		// The execution bridge's install after the first boot: qemu runs, no start lock and no stop lock is held (the
		// start let go of its own), but the task is not through and restarts the instance once or twice more.
		{"bridge-task", true, "开机流程还没走完"},
		{"bridge-task", false, "开机流程还没走完"}, // the gap between two restarts has no qemu
		{"bridge", true, "正在装卸执行桥"},
	} {
		f := &fakeApp{t: t, pmPath: adb.Result{Out: installed}}
		m, i, _, guests, boots := launchTestManager(t, c.running, f)
		l, ok, err := win.TryLock(m.lockPath(i, c.lock))
		if err != nil || !ok {
			t.Fatalf("TryLock %s: %v %v", c.lock, ok, err)
		}
		res, err := m.LaunchApp(context.Background(), i, AppTarget{Package: "com.example.app"})
		l.Unlock()
		if res != nil || errs.CodeOf(err) != errs.Busy || errs.ExitCode(err) != 5 || !strings.Contains(err.Error(), c.text) {
			t.Fatalf("%s running=%v: %+v, %v", c.lock, c.running, res, err)
		}
		wantErrorDetails(t, err, map[string]string{errs.Reason: "locked", errs.Lock: c.lock})
		if guests.Load() != 0 || boots.Load() != 0 || len(f.commands) != 0 {
			t.Errorf("%s: guests %d, boots %d, commands %q", c.lock, guests.Load(), boots.Load(), f.commands)
		}
		// with the lock let go it goes ahead
		if c.running {
			if res, err := m.LaunchApp(context.Background(), i, AppTarget{Package: "com.example.app"}); err != nil || res == nil {
				t.Errorf("%s after unlock: %+v, %v", c.lock, res, err)
			}
		}
	}
}

// A new instance whose setup is still running (creation state "creating" with its lock held) boots on its own account:
// launch is busy then, a setup that failed is not ready (not_ready), and neither reaches the guest.
func TestLaunchAppWaitsForCreation(t *testing.T) {
	for _, c := range []struct {
		state string
		lock  bool
		code  string
	}{
		{creationCreating, true, errs.Busy},
		{creationFailed, false, errs.NotReady},
	} {
		f := &fakeApp{t: t, pmPath: adb.Result{Out: installed}}
		m, i, _, guests, boots := launchTestManager(t, true, f)
		if err := m.creationAttempt().Set(i, c.state, "x", ""); err != nil {
			t.Fatal(err)
		}
		if c.lock {
			l, ok, err := win.TryLock(m.lockPath(i, "create"))
			if err != nil || !ok {
				t.Fatalf("TryLock: %v %v", ok, err)
			}
			defer l.Unlock()
		}
		res, err := m.LaunchApp(context.Background(), i, AppTarget{Package: "com.example.app"})
		if res != nil || errs.CodeOf(err) != c.code {
			t.Fatalf("%s: %+v, %v", c.state, res, err)
		}
		if guests.Load() != 0 || boots.Load() != 0 || len(f.commands) != 0 {
			t.Errorf("%s: guests %d, boots %d, commands %q", c.state, guests.Load(), boots.Load(), f.commands)
		}
	}
}

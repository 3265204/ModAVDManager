//go:build windows

package emu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"modavd/internal/adb"
	"modavd/internal/errs"
	"modavd/internal/logx"
	"modavd/internal/root"
	"modavd/internal/testutil"
	"modavd/internal/win"
)

// filetimeOf is t as a process creation time (win.Process.Created: FILETIME, 100 ns since 1601).
func filetimeOf(t time.Time) uint64 {
	ft := syscall.NsecToFiletime(t.UnixNano())
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

// TestBootSetupZero: a mode left unset is the safe one (an ordinary adopt: the Vulkan fix is only checked).
func TestBootSetupZero(t *testing.T) {
	var unset bootSetup
	if unset != setupAdopted || setupLaunched == setupAdopted || setupOwed == setupAdopted {
		t.Errorf("bootSetup values: %d %d %d", setupAdopted, setupLaunched, setupOwed)
	}
}

func markerTestManager(t *testing.T) *Manager {
	t.Helper()
	dir := testutil.TempDir(t)
	r, err := root.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(r.AvdHome(), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Manager{Root: r, Log: logx.Nop(), ADB: adb.New(r, logx.Nop())}
}

func TestSetupMarkerFile(t *testing.T) {
	m := markerTestManager(t)
	path := m.setupMarkerPath(3)
	if filepath.Dir(path) != m.Root.AvdHome() || filepath.Base(path) != ".mas_3.setup" {
		t.Fatalf("marker path = %s", path)
	}
	if _, ok := m.readSetupMarker(3); ok {
		t.Fatal("a missing marker was read")
	}

	mk := setupMarker{EmulatorPID: 3000, EmulatorCreated: 1_000_000, LogFile: `D:\r\logs\mas_3-20261028-150405.log`,
		ValidUntil: time.Date(2026, 10, 28, 18, 15, 0, 0, time.UTC).Unix()}
	m.writeSetupMarker(3, mk)
	got, ok := m.readSetupMarker(3)
	if !ok || got != mk {
		t.Fatalf("read back %+v %v, want %+v", got, ok, mk)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"valid_until":`) {
		t.Errorf("marker file = %s", b)
	}
	mk.QemuPID, mk.QemuCreated = 4000, 1_000_500
	mk.ValidUntil += 2
	m.writeSetupMarker(3, mk)
	if got, ok = m.readSetupMarker(3); !ok || got != mk {
		t.Fatalf("after the qemu update %+v %v, want %+v", got, ok, mk)
	}
	// a marker of an older modavd has no valid_until
	if err := os.WriteFile(path, []byte(`{"qemu_pid":4000,"qemu_created":1000500}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := m.readSetupMarker(3); !ok || got.ValidUntil != 0 || got.QemuPID != 4000 {
		t.Errorf("older marker read as %+v %v", got, ok)
	}
	entries, _ := os.ReadDir(m.Root.AvdHome())
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
	if _, ok := m.readSetupMarker(4); ok {
		t.Error("another instance's marker was read")
	}

	// a torn or foreign file counts as no marker
	for _, text := range []string{`{"qemu_pid": 40`, `{}`, `[1, 2]`, ``} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, ok := m.readSetupMarker(3); ok {
			t.Errorf("%q read as %+v", text, got)
		}
	}

	m.removeSetupMarker(3)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("marker still there: %v", err)
	}
	m.removeSetupMarker(3) // already gone: nothing to warn about

	// removeLockFiles (after Delete) takes the marker along
	m.writeSetupMarker(3, mk)
	m.removeLockFiles(3)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("removeLockFiles left the marker: %v", err)
	}
}

// TestQemuAfterSetup: a process the scan no longer finds is gone only when its own PID + creation time check says so
// (a failed snapshot is no exit).
func TestQemuAfterSetup(t *testing.T) {
	self, ok := win.FindProcess(uint32(os.Getpid()))
	if !ok || self.Created == 0 {
		t.Fatal("cannot read our own process")
	}
	other := win.Process{PID: 99, Created: 1}
	if p, gone := qemuAfterSetup(other, self, true); !gone || p != other {
		t.Errorf("different process: %+v %v", p, gone)
	}
	if p, gone := qemuAfterSetup(win.Process{}, self, true); gone || p != self {
		t.Errorf("first identified by the later scan: %+v %v", p, gone)
	}
	if p, gone := qemuAfterSetup(self, win.Process{}, false); gone || p != self {
		t.Errorf("snapshot missed a live one: %+v %v", p, gone)
	}
	reused := self
	reused.Created++ // our PID with another creation time: that process has exited
	if p, gone := qemuAfterSetup(reused, self, true); !gone || p != reused {
		t.Errorf("reused PID: %+v %v", p, gone)
	}
	if p, gone := qemuAfterSetup(reused, win.Process{}, false); !gone || p != reused {
		t.Errorf("exited: %+v %v", p, gone)
	}
	if _, gone := qemuAfterSetup(win.Process{}, win.Process{}, false); !gone {
		t.Error("no process at all is not gone")
	}
}

func TestStartStopsWhenQemuExitsDuringSetup(t *testing.T) {
	testStartInterrupted(t, false)
}

func TestStartCancelsOnWindowClose(t *testing.T) {
	testStartInterrupted(t, true)
}

func testStartInterrupted(t *testing.T, closing bool) {
	steps := []string{"vulkan_fix", "sdcard"}
	if closing {
		steps = append(steps, "boot-probe")
	}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			s := newStartRun(t)
			s.owedMarker()
			t.Setenv(fakeAdbSdcardFailEnv, "1")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			// The fake adb can still report a booted Android while the real
			// process exits or its window has requested shutdown.
			interrupt := s.q.Kill
			wantCode := errs.LaunchFailed
			if closing {
				interrupt = testBootCloseEvent(t, s.q)
				wantCode = errs.Canceled
			}
			stopped := make(chan time.Time, 1)
			stop := sync.OnceFunc(func() {
				stopped <- time.Now()
				if err := interrupt(); err != nil {
					t.Errorf("interrupt test boot: %v", err)
				}
			})
			if step == "boot-probe" {
				saved := waitBootProbe
				t.Cleanup(func() { waitBootProbe = saved })
				waitBootProbe = func(_ *Manager, ctx context.Context, _ int, _ time.Duration, _ bool) (bool, bool) {
					stop()
					<-ctx.Done()
					return true, true
				}
			}
			if step == "sdcard" {
				go func() {
					for sleepOrDone(ctx, 20*time.Millisecond) {
						rec, ok := s.m.readiness().Read(s.i)
						if ok && rec.Step == step {
							stop()
							return
						}
					}
				}()
			}
			result, err := s.m.Start(ctx, s.i, StartOptions{NoBridge: true, Progress: func(p Progress) {
				if step != "sdcard" && p.Step == step {
					stop()
				}
			}})
			if result != nil || errs.CodeOf(err) != wantCode {
				t.Fatalf("interrupted start: result %+v, error %v, want %s", result, err, wantCode)
			}
			if closing && !s.q.Alive() {
				t.Fatal("cancelled only after QEMU exited")
			}
			select {
			case when := <-stopped:
				if elapsed := time.Since(when); elapsed > 5*time.Second {
					t.Errorf("start kept waiting for %s after exit", elapsed)
				}
			default:
				t.Fatal("start failed before the test ended QEMU")
			}
			if rec, ok := s.m.readiness().Read(s.i); ok && rec.Done {
				t.Error("marked the exited boot as ready")
			}
			if _, ok := s.m.readBootRecord(s.i); ok {
				t.Error("recorded setup completion for the exited QEMU")
			}
		})
	}
}

func TestWindowCloseAfterReadyLeavesStartComplete(t *testing.T) {
	s := newStartRun(t)
	s.owedMarker()
	signalClosing := testBootCloseEvent(t, s.q)
	save := readyWrite
	withVar(t, &readyWrite, func(path string, data []byte, tag string) error {
		if err := save(path, data, tag); err != nil {
			return err
		}
		var rec readyRecord
		if err := json.Unmarshal(data, &rec); err != nil {
			return err
		}
		if rec.Done {
			return signalClosing()
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := s.m.Start(ctx, s.i, StartOptions{NoBridge: true})
	if err != nil || result == nil || !bootWindowClosing(s.q) {
		t.Fatalf("window closed after ready: result %+v, error %v", result, err)
	}
}

func testBootCloseEvent(t *testing.T, q win.Process) func() error {
	t.Helper()
	api := syscall.NewLazyDLL("kernel32.dll")
	name, _ := syscall.UTF16PtrFromString(fmt.Sprintf("Local\\ModAVD.BootClosing.%d.%d", q.PID, q.Created))
	event, _, err := api.NewProc("CreateEventW").Call(0, 1, 0, uintptr(unsafe.Pointer(name)))
	if event == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.CloseHandle(syscall.Handle(event)) })
	if bootWindowClosing(q) {
		t.Fatal("unsignaled close event cancelled the boot")
	}
	return func() error {
		if ok, _, err := api.NewProc("SetEvent").Call(event); ok == 0 {
			return err
		}
		other := q
		other.Created++
		if bootWindowClosing(other) {
			return errors.New("close event matched another creation time")
		}
		return nil
	}
}

// TestProgressor: MCP requires progress to grow strictly, whatever the steps report; only "done" reaches the total.
func TestProgressor(t *testing.T) {
	var got []Progress
	p := &progressor{fn: func(pr Progress) { got = append(got, pr) }}
	p.emit("launch", "a", progressLaunch)
	p.emit("boot", "b", bootProgressFrom)
	p.emit("boot", "c", bootProgressFrom) // same value again
	p.emit("tune", "d", 10)               // lower than before
	p.emit("vulkan_fix", "e", progressTotal+5)
	p.emit("done", "f", progressTotal)
	want := []int{progressLaunch, bootProgressFrom, bootProgressFrom + 1, bootProgressFrom + 2, progressTotal - 1,
		progressTotal}
	if len(got) != len(want) {
		t.Fatalf("got %d notifications, want %d", len(got), len(want))
	}
	for k, pr := range got {
		if pr.Done != want[k] || pr.Total != progressTotal {
			t.Errorf("#%d %s: %d/%d, want %d/%d", k, pr.Step, pr.Done, pr.Total, want[k], progressTotal)
		}
	}
	if got[0].Step != "launch" || got[0].Message != "a" || got[5].Step != "done" {
		t.Errorf("steps / messages: %+v", got)
	}

	// no callback, no progressor: nothing happens
	(&progressor{}).emit("boot", "x", 1)
	var none *progressor
	none.emit("boot", "x", 1)
}

func TestProgressOrder(t *testing.T) {
	order := []int{progressLaunch, bootProgressFrom, bootProgressTo, progressBooted, progressVulkanFix, progressTune,
		progressIme, progressFirstBoot, progressTotal}
	for k := 1; k < len(order); k++ {
		if order[k] <= order[k-1] {
			t.Errorf("progress constants out of order at %d: %v", k, order)
		}
	}
}

func TestSleepOrDone(t *testing.T) {
	if !sleepOrDone(context.Background(), time.Millisecond) {
		t.Error("an uncanceled sleep reported done")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if sleepOrDone(ctx, time.Minute) || time.Since(start) > 5*time.Second {
		t.Error("a canceled sleep waited")
	}
	if err := ctxErr(ctx); errs.As(err) == nil || errs.As(err).Code != errs.Canceled {
		t.Errorf("ctxErr = %v", err)
	}
}

// TestPollUntil: the /sdcard wait's loop. Stops at the first true; gives up after its limit (a timeout is only a
// warning for start); a canceled start does not probe at all.
func TestPollUntil(t *testing.T) {
	ctx := context.Background()
	n := 0
	if !pollUntil(ctx, time.Second, time.Millisecond, func() bool { n++; return n == 3 }) || n != 3 {
		t.Fatalf("true on the third probe: n = %d", n)
	}
	n = 0
	t0 := time.Now()
	if pollUntil(ctx, 30*time.Millisecond, 5*time.Millisecond, func() bool { n++; return false }) {
		t.Fatal("never true, yet reported true")
	}
	if d := time.Since(t0); d < 30*time.Millisecond || d > 2*time.Second || n < 2 {
		t.Fatalf("gave up after %v and %d probes", d, n)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	n = 0
	if pollUntil(cctx, time.Second, time.Millisecond, func() bool { n++; return true }) || n != 0 {
		t.Fatalf("canceled: probed %d times", n)
	}
}

// TestPoweringOff: only a power-off makes a start wait for qemu to exit; a reboot keeps qemu.
func TestPoweringOff(t *testing.T) {
	for v, want := range map[string]bool{
		"shutdown": true, "shutdown\r\n": true, "shutdown,userrequested": true, " shutdown,thermal\n": true,
		"": false, "reboot": false, "reboot,shutdown": false, "reboot,userspace": false, "shutdownx": false,
	} {
		if got := poweringOff(v); got != want {
			t.Errorf("poweringOff(%q) = %v, want %v", v, got, want)
		}
	}
}

// startSleeper runs this test binary as a process that sleeps a minute (TestBootWatchHelperSleeper) and returns it;
// kill ends it (also at cleanup).
func startSleeper(t *testing.T) (q win.Process, kill func()) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestBootWatchHelperSleeper$")
	cmd.Env = append(os.Environ(), "MODAVD_TEST_BOOTWATCH_SLEEPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	kill = func() { cmd.Process.Kill(); <-exited }
	t.Cleanup(kill)
	q, ok := win.FindProcess(uint32(cmd.Process.Pid))
	if !ok {
		t.Fatal("child not found")
	}
	return q, kill
}

// TestWaitShutdown: a start waits for the qemu of a guest that is powering off to exit and then boots; Busy when it
// is still there after shutdownExitWait, Canceled on a cancel.
func TestWaitShutdown(t *testing.T) {
	saved := shutdownExitWait
	t.Cleanup(func() { shutdownExitWait = saved })
	m, _ := opsTestManager(t)
	q, kill := startSleeper(t)

	shutdownExitWait = 300 * time.Millisecond
	if _, _, err := m.waitShutdown(context.Background(), 3, q, &progressor{}); errs.CodeOf(err) != errs.Busy {
		t.Fatalf("qemu still running: %v, want busy", err)
	} else {
		wantErrorDetails(t, err, map[string]string{errs.Reason: "stopping"})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := m.waitShutdown(ctx, 3, q, &progressor{}); errs.CodeOf(err) != errs.Canceled {
		t.Fatalf("canceled: %v", err)
	}

	shutdownExitWait = 30 * time.Second
	time.AfterFunc(300*time.Millisecond, kill)
	t0 := time.Now()
	if _, found, err := m.waitShutdown(context.Background(), 3, q, &progressor{}); err != nil || found {
		t.Fatalf("qemu exited: found=%v err=%v", found, err)
	}
	if d := time.Since(t0); d > 10*time.Second {
		t.Fatalf("returned %v after the exit", d)
	}
}

// TestStartNoSwitchWhileRunning: a start that finds the instance running headless (the -headless build of qemu) and
// is asked for the window fails with busy before it adopts anything; without a mode, or asking for headless, it goes
// on to adopt it.
func TestStartNoSwitchWhileRunning(t *testing.T) {
	m, i := opsTestInstance(t)
	saved := startFindQemu
	t.Cleanup(func() { startFindQemu = saved })
	startFindQemu = func(*Manager, int) (win.Process, bool, error) {
		return win.Process{PID: 4242, Name: "qemu-system-x86_64-headless.exe"}, true, nil
	}
	ctx := context.Background()
	_, err := m.Start(ctx, i, StartOptions{Window: true, Timeout: time.Second})
	if errs.CodeOf(err) != errs.Busy || !strings.Contains(err.Error(), "正以无头方式运行，运行中不能换成带窗口") {
		t.Fatalf("--window on a headless qemu: %v", err)
	}
	for _, opt := range []StartOptions{{}, {Headless: true}} {
		opt.Timeout = time.Second
		if _, err := m.Start(ctx, i, opt); errs.CodeOf(err) == errs.Busy {
			t.Errorf("%+v did not adopt: %v", opt, err)
		}
	}
}

// TestWaitBootAdoptedGone: an adopted qemu that exits during the boot wait is errAdoptedGone (the start may then boot
// the instance once more); an emulator.exe this start launched that exits is a plain launch failure. A stop of the
// instance holding its lock during the wait is reported (stopSeen), and only for an adopted qemu.
func TestWaitBootAdoptedGone(t *testing.T) {
	withVar(t, &bootPollInterval, 100*time.Millisecond)
	m, _ := opsTestManager(t)
	q, kill := startSleeper(t)
	kill()
	stopSeen := false
	_, err := m.waitBoot(context.Background(), 3, 10*time.Second, nil, &q, "", &progressor{}, nil, &stopSeen, nil)
	if !errors.Is(err, errAdoptedGone) || errs.CodeOf(err) != errs.LaunchFailed || stopSeen {
		t.Fatalf("adopted qemu gone: %v, stopSeen %v", err, stopSeen)
	}
	_, err = m.waitBoot(context.Background(), 3, 10*time.Second, &q, nil, "", &progressor{}, nil, &stopSeen, nil)
	if errors.Is(err, errAdoptedGone) || errs.CodeOf(err) != errs.LaunchFailed {
		t.Fatalf("launched emulator gone: %v", err)
	}

	l, ok, err := win.TryLock(m.lockPath(3, "stop"))
	if err != nil || !ok {
		t.Fatalf("stop lock: %v %v", ok, err)
	}
	defer l.Unlock()
	// a launched emulator.exe that still runs: the wait polls (and times out) without looking at the stop lock
	live, _ := startSleeper(t)
	_, err = m.waitBoot(context.Background(), 3, 1500*time.Millisecond, &live, nil, "", &progressor{}, nil, &stopSeen, nil)
	if errs.CodeOf(err) != errs.Timeout || stopSeen {
		t.Fatalf("launched emulator during a stop: %v, stopSeen %v", err, stopSeen)
	}
	_, err = m.waitBoot(context.Background(), 3, 10*time.Second, nil, &q, "", &progressor{}, nil, &stopSeen, nil)
	if !errors.Is(err, errAdoptedGone) || !stopSeen {
		t.Fatalf("adopted qemu gone during a stop: %v, stopSeen %v", err, stopSeen)
	}
	bootAdbFakes(t, live, true)
	_, err = m.waitBoot(context.Background(), 3, time.Second, nil, &q, "", &progressor{}, func(win.Process) {
		t.Error("the old boot took over the replacement QEMU")
	}, nil, nil)
	if !errors.Is(err, errAdoptedGone) {
		t.Fatalf("replaced QEMU: %v", err)
	}
}

func TestWaitBootSeesStopDuringAdbProbe(t *testing.T) {
	withVar(t, &bootPollInterval, 100*time.Millisecond)
	m, _ := opsTestManager(t)
	q, kill := startSleeper(t)
	var stop *win.FileLock
	withVar(t, &waitBootFindQemu, func(*Manager, int) (win.Process, bool, error) {
		if stop != nil {
			stop.Unlock()
			stop = nil
			return win.Process{}, false, nil
		}
		return q, true, nil
	})
	withVar(t, &waitBootProbe, func(*Manager, context.Context, int, time.Duration, bool) (bool, bool) {
		var ok bool
		var err error
		stop, ok, err = win.TryLock(m.lockPath(3, "stop"))
		if err != nil || !ok {
			t.Fatalf("stop lock: %v, %v", ok, err)
		}
		kill()
		return false, false
	})
	defer func() {
		if stop != nil {
			stop.Unlock()
		}
	}()
	stopSeen := false
	_, err := m.waitBoot(context.Background(), 3, 10*time.Second, nil, &q, "", &progressor{}, nil, &stopSeen, nil)
	if !stopSeen || !errors.Is(err, errAdoptedGone) {
		t.Fatalf("stop during probe: stopSeen=%v, err=%v", stopSeen, err)
	}
}

// TestRelaunchAfterAdoptedGone: the start boots the instance itself only for an adopted qemu that went away soon after
// the adopt (the window's ×) without a stop of the instance, in its first round, and never for the boot watch.
func TestRelaunchAfterAdoptedGone(t *testing.T) {
	gone := errs.Wrap(errs.LaunchFailed, errAdoptedGone, "gone")
	other := errs.New(errs.LaunchFailed, "emulator.exe exited")
	soon, late := 2*time.Second, shutdownExitWait+time.Second
	for _, c := range []struct {
		name       string
		round      int
		watch      bool
		err        error
		adoptedFor time.Duration
		stopSeen   bool
		want       bool
	}{
		{"× shortly after the adopt", 1, false, gone, soon, false, true},
		{"right at the limit", 1, false, gone, shutdownExitWait, false, true},
		{"adopted for longer", 1, false, gone, late, false, false},
		{"a stop was seen", 1, false, gone, soon, true, false},
		{"second round", 2, false, gone, soon, false, false},
		{"boot watch", 1, true, gone, soon, false, false},
		{"another error", 1, false, other, soon, false, false},
		{"timeout", 1, false, errs.New(errs.Timeout, "timeout"), soon, false, false},
	} {
		if got := relaunchAfterAdoptedGone(c.round, c.watch, c.err, c.adoptedFor, c.stopSeen); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

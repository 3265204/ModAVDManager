//go:build windows

package emu

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/logx"
	"modavd/internal/win"
)

func TestStopCreationPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, state       string
		locked, running   bool
		opt               StopOptions
		busy, interrupted bool
	}{
		{name: "creating", state: creationCreating, locked: true, running: true, busy: true},
		{name: "force does not cancel", state: creationCreating, locked: true, running: true, opt: StopOptions{Force: true}, busy: true},
		{name: "before qemu", state: creationCreating, locked: true, busy: true},
		{name: "explicit cancel", state: creationCreating, locked: true, running: true, opt: StopOptions{CancelCreate: true}, interrupted: true},
		{name: "explicit force cancel", state: creationCreating, locked: true, running: true, opt: StopOptions{CancelCreate: true, Force: true}, interrupted: true},
		{name: "own shutdown", state: creationCreating, locked: true, running: true, opt: StopOptions{creating: true}},
		{name: "ready", running: true},
		{name: "failed", state: creationFailed, running: true},
		{name: "abandoned create", state: creationCreating, running: true},
		{name: "offline"},
		{name: "cancel offline", state: creationCreating, locked: true, opt: StopOptions{CancelCreate: true}, interrupted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New(managerTestRoot(t, 3), nil)
			if err := m.creationAttempt().Set(3, tc.state, "", ""); err != nil {
				t.Fatal(err)
			}
			if tc.locked {
				l, ok, err := win.TryLock(m.lockPath(3, "create"))
				if err != nil || !ok {
					t.Fatalf("create lock: %v %v", ok, err)
				}
				t.Cleanup(l.Unlock)
			}
			// A fresh manager, as in another CLI / MCP / GUI process, must see the protection too.
			m = New(m.Root, nil)
			f := &stopFake{syncOK: true}
			savedScan, savedOps := qemuScan, stopOpsOf
			t.Cleanup(func() { qemuScan, stopOpsOf = savedScan, savedOps })
			scans := 0
			qemuScan = func([]int) map[int]win.Process {
				scans++
				if tc.running {
					return map[int]win.Process{3: {PID: 4242}}
				}
				return map[int]win.Process{}
			}
			stopOpsOf = func(*Manager, context.Context, int, win.Process) stopOps { return f.ops() }
			r, err := m.Stop(context.Background(), 3, tc.opt)
			if tc.busy {
				if r != nil || errs.CodeOf(err) != errs.Busy || scans != 0 || len(f.calls) != 0 {
					t.Fatalf("rejected stop: %+v %v, scans %d, calls %v", r, err, scans, f.calls)
				}
				for _, text := range []string{"等新建做完", "modavd status", "--cancel-create"} {
					if !strings.Contains(errs.As(err).Advice, text) {
						t.Errorf("advice %q lacks %q", errs.As(err).Advice, text)
					}
				}
			} else {
				if err != nil || r.InterruptedCreate != tc.interrupted {
					t.Fatalf("stop: %+v %v", r, err)
				}
				want := []string(nil)
				method := "already_offline"
				if tc.running {
					want, method = []string{"prepare", "home", "sync", "graceful"}, "graceful"
					if tc.opt.Force {
						want, method = []string{"prepare", "sync", "force_kill"}, "force"
					}
				}
				if !slices.Equal(f.calls, want) || r.Method != method {
					t.Fatalf("method %s, calls %v, want %s %v", r.Method, f.calls, method, want)
				}
			}
			if got := m.creationAttempt().Recorded(3); got != tc.state {
				t.Fatalf("stop changed creation metadata: %q", got)
			}
		})
	}
}

// The real shutdown used by create must pass its own guard, without marking the boot as interrupted.
func TestCreateOwnStop(t *testing.T) {
	m, _ := opsTestManager(t)
	h := &createHooks{}
	h.install(t)
	running := true
	createRunning = func(*Manager, int) (bool, error) { return running, nil }
	savedOps := stopOpsOf
	t.Cleanup(func() { stopOpsOf = savedOps })
	qemuScan = func([]int) map[int]win.Process {
		if running {
			return map[int]win.Process{6: {PID: 4242}}
		}
		return map[int]win.Process{}
	}
	f := &stopFake{syncOK: true, onGraceful: func() { running = false }}
	stopOpsOf = func(*Manager, context.Context, int, win.Process) stopOps { return f.ops() }
	createStop = (*Manager).stopAndWait
	i := 6
	info, err := m.Create(context.Background(), CreateRequest{Index: &i, NoBridge: true})
	if err != nil || info.Status != StatusOffline || info.Creation != "" {
		t.Fatalf("create: %+v %v", info, err)
	}
	if !slices.Equal(f.calls, []string{"prepare", "home", "sync", "graceful"}) {
		t.Fatalf("shutdown calls %v", f.calls)
	}
}

func TestCancelCreateCanResume(t *testing.T) {
	m, _ := opsTestManager(t)
	h := &createHooks{}
	h.install(t)
	var stopped *StopResult
	savedOps := stopOpsOf
	t.Cleanup(func() { stopOpsOf = savedOps })
	f := &stopFake{syncOK: true}
	stopOpsOf = func(*Manager, context.Context, int, win.Process) stopOps { return f.ops() }
	h.start = func(m *Manager, ctx context.Context, i int, _ StartOptions) (*StartResult, error) {
		qemuScan = func([]int) map[int]win.Process { return map[int]win.Process{i: {PID: 4242}} }
		var err error
		stopped, err = New(m.Root, nil).Stop(ctx, i, StopOptions{CancelCreate: true})
		if err != nil {
			return nil, err
		}
		qemuScan = func([]int) map[int]win.Process { return map[int]win.Process{} }
		// The boot wait notices that its qemu exited during initialization.
		return nil, errs.New(errs.LaunchFailed, "模拟器在初始化时退出了")
	}
	i := 6
	if _, err := m.Create(context.Background(), CreateRequest{Index: &i, NoBridge: true}); errs.CodeOf(err) != errs.LaunchFailed {
		t.Fatalf("interrupted create: %v", err)
	}
	if stopped == nil || !stopped.InterruptedCreate || stopped.Method != "graceful" || !stopped.Synced {
		t.Fatalf("interruption result: %+v", stopped)
	}
	if info, err := m.Info(context.Background(), i); err != nil || info.Status != StatusCreateFailed {
		t.Fatalf("after interruption: %+v %v", info, err)
	}
	h.start = nil
	info, err := m.Create(context.Background(), CreateRequest{Index: &i, Resume: true})
	if err != nil || info.Status != StatusOffline || info.Creation != "" {
		t.Fatalf("resume: %+v %v", info, err)
	}
}

func TestCreateCancellationBetweenBootsAndAtCompletion(t *testing.T) {
	for _, phase := range []string{"before next boot", "final shutdown"} {
		t.Run(phase, func(t *testing.T) {
			m, _ := opsTestManager(t)
			h := &createHooks{}
			h.install(t)
			var stopped *StopResult
			interrupt := func(m *Manager, i int) {
				var err error
				other := New(m.Root, nil)
				targets, err := other.StopTargets(context.Background())
				if err != nil || !slices.Equal(targets, []int{i}) {
					t.Fatalf("targets between boots: %v %v", targets, err)
				}
				stopped, err = other.Stop(context.Background(), targets[0], StopOptions{CancelCreate: true})
				if err != nil {
					t.Fatal(err)
				}
			}
			if phase == "before next boot" {
				h.start = func(m *Manager, ctx context.Context, i int, _ StartOptions) (*StartResult, error) {
					interrupt(m, i)
					// No QEMU is running between bridge boots. A new internal boot must also honor cancellation.
					if _, err := m.Start(ctx, i, StartOptions{creating: true}); errs.CodeOf(err) != errs.Canceled {
						t.Fatalf("another boot after cancellation: %v", err)
					}
					select {
					case <-ctx.Done():
						return nil, ctxErr(ctx)
					case <-time.After(2 * time.Second):
						t.Fatal("creator did not receive cancellation")
					}
					return nil, nil
				}
			} else {
				// The setup / verification succeeded; only its final shutdown is left. It must not erase a late cancel.
				h.onStop = interrupt
			}
			i := 6
			if _, err := m.Create(context.Background(), CreateRequest{Index: &i, NoBridge: true}); errs.CodeOf(err) != errs.Canceled {
				t.Fatalf("create: %v", err)
			}
			if stopped == nil || !stopped.InterruptedCreate || stopped.Method != "already_offline" {
				t.Fatalf("cancel without qemu: %+v", stopped)
			}
			if info, err := m.Info(context.Background(), i); err != nil || info.Status != StatusCreateFailed {
				t.Fatalf("canceled status: %+v %v", info, err)
			}
			if m.creationAttempt().Canceled(i) {
				t.Fatal("cancellation file left after the creator exited")
			}
			// Also recover a file left by a creator that was killed before cleanup.
			if err := os.WriteFile(m.creationAttempt().CancelPath(i), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			h.start, h.onStop = nil, nil
			if info, err := m.Create(context.Background(), CreateRequest{Index: &i, Resume: true}); err != nil || info.Status != StatusOffline {
				t.Fatalf("resume after cancel: %+v %v", info, err)
			}
		})
	}
}

func TestResumePublishedBeforeQemuProbe(t *testing.T) {
	m, _ := opsTestManager(t)
	i := 6
	if _, err := m.Create(context.Background(), CreateRequest{Index: &i, filesOnly: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.creationAttempt().Set(i, creationFailed, "old failure", ""); err != nil {
		t.Fatal(err)
	}
	h := &createHooks{}
	h.install(t)
	// Start's own process scan is a real one (qemuScan does not reach it); a real mas_6 on this machine must not be
	// found. The boot is canceled before it would look, so the scan is never asked for.
	savedFind := startFindQemu
	t.Cleanup(func() { startFindQemu = savedFind })
	probed := false
	startFindQemu = func(*Manager, int) (win.Process, bool, error) {
		probed = true
		return win.Process{}, false, nil
	}
	// The error details read the process list too (errorRunning); no real process may change them.
	savedRunning := errorRunning
	t.Cleanup(func() { errorRunning = savedRunning })
	errorRunning = func(*Manager, int) string { return "false" }
	// Nothing in this test may list the machine's real processes.
	savedList := listQemuProcesses
	t.Cleanup(func() { listQemuProcesses = savedList })
	listQemuProcesses = func() ([]host.Process, error) {
		t.Error("the test listed real processes")
		return nil, nil
	}
	h.start = func(m *Manager, ctx context.Context, i int, opt StartOptions) (*StartResult, error) {
		// No watcher scheduling is needed: the next boot must synchronously see the marker.
		return m.Start(ctx, i, opt)
	}
	createRunning = func(m *Manager, i int) (bool, error) {
		other := New(m.Root, nil)
		targets, err := other.StopTargets(context.Background())
		if err != nil || !slices.Equal(targets, []int{i}) {
			t.Errorf("resume targets before qemu probe: %v %v", targets, err)
			return false, nil
		}
		stopped, err := other.Stop(context.Background(), i, StopOptions{CancelCreate: true})
		if err != nil || !stopped.InterruptedCreate || stopped.Method != "already_offline" {
			t.Errorf("cancel resume: %+v %v", stopped, err)
		}
		return false, nil
	}
	_, err := m.Create(context.Background(), CreateRequest{Index: &i, Resume: true})
	if errs.CodeOf(err) != errs.Canceled || errs.DetailsOf(err)[errs.InstanceStatus] != "create_failed" ||
		errs.DetailsOf(err)[errs.QemuRunning] != "false" || m.creationAttempt().Canceled(i) {
		t.Fatalf("canceled resume: %v, details %v, marker %v", err, errs.DetailsOf(err), m.creationAttempt().Canceled(i))
	}
	if probed {
		t.Fatal("the boot looked for a qemu before it saw the cancellation")
	}
}

func TestCreatingStartRechecksCancelAfterStopLock(t *testing.T) {
	m := New(managerTestRoot(t, 3), nil)
	stop, ok, err := win.TryLock(m.lockPath(3, "stop"))
	if err != nil || !ok {
		t.Fatalf("stop lock: %v %v", ok, err)
	}
	t.Cleanup(stop.Unlock)
	waiting := make(chan struct{}, 1)
	m.Log = logx.New(func(_ logx.Level, message string) {
		if strings.Contains(message, "正在关机") && strings.Contains(message, "等它做完再继续") {
			select {
			case waiting <- struct{}{}:
			default:
			}
		}
	})
	saved := startFindQemu
	t.Cleanup(func() { startFindQemu = saved })
	probed := false
	startFindQemu = func(*Manager, int) (win.Process, bool, error) {
		probed = true
		return win.Process{}, false, errs.New(errs.Internal, "must not reach qemu probe")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := m.Start(ctx, 3, StartOptions{creating: true, NoBridge: true})
		done <- err
	}()
	select {
	case <-waiting:
	case err := <-done:
		t.Fatalf("start did not wait for stop: %v", err)
	case <-ctx.Done():
		t.Fatal("start never reached stop lock")
	}
	// A stop publishes cancellation after Start's entry check. Keep the context
	// live and omit the watcher so the post-lock check must enforce the request.
	if err := os.WriteFile(m.creationAttempt().CancelPath(3), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stop.Unlock()
	if err := <-done; errs.CodeOf(err) != errs.Canceled || probed {
		t.Fatalf("start after cancellation: %v, probed qemu %v", err, probed)
	}
}

func TestCreationBridgeRestartPassesStopGuard(t *testing.T) {
	m := New(managerTestRoot(t, 3), nil)
	if err := m.creationAttempt().Set(3, creationCreating, "", ""); err != nil {
		t.Fatal(err)
	}
	l, ok, err := win.TryLock(m.lockPath(3, "create"))
	if err != nil || !ok {
		t.Fatalf("lock: %v %v", ok, err)
	}
	t.Cleanup(l.Unlock)
	savedOps, savedScan := stopOpsOf, qemuScan
	t.Cleanup(func() { stopOpsOf, qemuScan = savedOps, savedScan })
	qemuScan = func([]int) map[int]win.Process { return map[int]win.Process{3: {PID: 4242}} }
	f := &stopFake{syncOK: true}
	stopOpsOf = func(*Manager, context.Context, int, win.Process) stopOps { return f.ops() }
	// This minimal root has no SDK for the subsequent Start. The shutdown must pass first.
	_, err = m.bridgeRestart(context.Background(), 3, StartOptions{creating: true})
	if err == nil || errs.CodeOf(err) == errs.Busy || !slices.Equal(f.calls, []string{"prepare", "home", "sync", "graceful"}) {
		t.Fatalf("bridge restart: %v, calls %v", err, f.calls)
	}
	if m.creationAttempt().Canceled(3) {
		t.Fatal("internal bridge restart requested external cancellation")
	}
}

func TestFinishCreationWaitsForCancellation(t *testing.T) {
	m := New(managerTestRoot(t, 3), nil)
	if err := m.creationAttempt().Set(3, creationCreating, "", ""); err != nil {
		t.Fatal(err)
	}
	stop, ok, err := win.TryLock(m.lockPath(3, "stop"))
	if err != nil || !ok {
		t.Fatalf("stop lock: %v %v", ok, err)
	}
	t.Cleanup(stop.Unlock)
	waiting := make(chan struct{}, 1)
	m.Log = logx.New(func(_ logx.Level, message string) {
		if strings.Contains(message, "等它做完再继续") {
			waiting <- struct{}{}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.creationAttempt().Finish(ctx, 3) }()
	select {
	case <-waiting:
	case err := <-done:
		t.Fatalf("completion passed a running stop: %v", err)
	case <-ctx.Done():
		t.Fatal("completion never tried the stop lock")
	}
	if err := os.WriteFile(m.creationAttempt().CancelPath(3), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stop.Unlock()
	if err := <-done; errs.CodeOf(err) != errs.Canceled || m.creationAttempt().Recorded(3) != creationCreating {
		t.Fatalf("late cancellation erased by completion: %v, state %q", err, m.creationAttempt().Recorded(3))
	}
}

func TestDeleteClearsStaleCancelAndLocks(t *testing.T) {
	const index = 3
	m := New(managerTestRoot(t, index), nil)
	staleFiles := []string{
		m.creationAttempt().CancelPath(index),
		m.lockPath(index, "overlaymark"),
		m.lockPath(index, "crash-copy"),
	}
	for _, path := range staleFiles {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Delete(context.Background(), index); err != nil {
		t.Fatal(err)
	}
	for _, path := range staleFiles {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("stat %s after deletion: got %v, want not exist", path, err)
		}
	}
}

func TestStopTargetsIncludesOnlyActiveCreationsAndQemu(t *testing.T) {
	m := New(managerTestRoot(t, 0, 1, 2, 3, 4, 6, 7), nil)
	for i, state := range map[int]string{1: creationCreating, 2: creationCreating, 3: creationFailed, 4: creationCreating, 6: creationFailed} {
		if err := m.creationAttempt().Set(i, state, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	// 1 is between boots; 2 is also running; 4 is a killed creator's stale state.
	// A create lock without creating metadata (7) does not publish an attempt.
	for _, i := range []int{1, 2, 7} {
		l, ok, err := win.TryLock(m.lockPath(i, "create"))
		if err != nil || !ok {
			t.Fatalf("create lock %d: %v %v", i, ok, err)
		}
		t.Cleanup(l.Unlock)
	}
	savedScan, savedBooted := qemuScan, statusBooted
	t.Cleanup(func() { qemuScan, statusBooted = savedScan, savedBooted })
	scans := 0
	qemuScan = func(indexes []int) map[int]win.Process {
		scans++
		if !slices.Equal(indexes, []int{0, 1, 2, 3, 4, 6, 7}) {
			t.Errorf("scan indexes %v", indexes)
		}
		return map[int]win.Process{2: {PID: 4242}, 3: {PID: 4243}, 9: {PID: 4249}}
	}
	statusBooted = func(*Manager, context.Context, int) (bool, bool) {
		t.Fatal("stop target discovery called adb")
		return false, false
	}
	targets, err := m.StopTargets(context.Background())
	if err != nil || !slices.Equal(targets, []int{1, 2, 3}) || scans != 1 {
		t.Fatalf("targets %v, scans %d, error %v", targets, scans, err)
	}
}

// A launcher that is still alive without a registered qemu makes the instance a stop target: stop --all must report
// the same uncertain shutdown as a single stop instead of skipping it. This test process stands in for the launcher.
func TestStopTargetsIncludesUnregisteredLiveLauncher(t *testing.T) {
	m := New(managerTestRoot(t, 3), nil)
	me, ok := host.FindProcess(uint32(os.Getpid()))
	if !ok {
		t.Skip("cannot find this process")
	}
	saved := qemuScan
	qemuScan = func([]int) map[int]host.Process { return nil }
	t.Cleanup(func() { qemuScan = saved })

	if err := m.writeSetupMarker(3, setupMarker{EmulatorPID: me.PID, EmulatorCreated: me.Created}); err != nil {
		t.Fatal(err)
	}
	if targets, err := m.StopTargets(context.Background()); err != nil || !slices.Equal(targets, []int{3}) {
		t.Fatalf("live launcher: targets %v, error %v", targets, err)
	}
	if _, err := m.Stop(context.Background(), 3, StopOptions{}); errs.CodeOf(err) != errs.Timeout {
		t.Fatalf("single stop with a live launcher: %v", err)
	}

	// Without the creation time the marker is not an identity to act on.
	if err := m.writeSetupMarker(3, setupMarker{EmulatorPID: me.PID}); err != nil {
		t.Fatal(err)
	}
	if targets, err := m.StopTargets(context.Background()); err != nil || len(targets) != 0 {
		t.Fatalf("launcher without creation time: targets %v, error %v", targets, err)
	}

	// Gone: not a target either.
	if err := m.writeSetupMarker(3, setupMarker{EmulatorPID: 0xFFFFFFF0, EmulatorCreated: 1}); err != nil {
		t.Fatal(err)
	}
	if targets, err := m.StopTargets(context.Background()); err != nil || len(targets) != 0 {
		t.Fatalf("launcher gone: targets %v, error %v", targets, err)
	}
}

func TestStopTargetCreationEndsBeforeStop(t *testing.T) {
	for _, state := range []string{"ready", "failed", "exited"} {
		t.Run(state, func(t *testing.T) {
			m, _ := opsTestManager(t)
			i := 3
			if _, err := m.Create(context.Background(), CreateRequest{Index: &i, filesOnly: true}); err != nil {
				t.Fatal(err)
			}
			if err := m.creationAttempt().Set(i, creationCreating, "", ""); err != nil {
				t.Fatal(err)
			}
			l, ok, err := win.TryLock(m.lockPath(i, "create"))
			if err != nil || !ok {
				t.Fatalf("create lock: %v %v", ok, err)
			}
			t.Cleanup(l.Unlock)
			targets, err := m.StopTargets(context.Background())
			if err != nil || !slices.Equal(targets, []int{i}) {
				t.Fatalf("active target: %v %v", targets, err)
			}
			switch state {
			case "ready":
				err = m.creationAttempt().Finish(context.Background(), i)
			case "failed":
				err = m.creationAttempt().Set(i, creationFailed, "setup failed", "")
			}
			l.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			stopped, err := m.Stop(context.Background(), targets[0], StopOptions{CancelCreate: true})
			if err != nil || stopped.InterruptedCreate || stopped.Method != "already_offline" || m.creationAttempt().Canceled(i) {
				t.Fatalf("stale creation target: %+v %v, marker %v", stopped, err, m.creationAttempt().Canceled(i))
			}
		})
	}
}

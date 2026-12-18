//go:build windows

package emu

import (
	"sync/atomic"
	"testing"
	"time"

	"modavd/internal/host"
	"modavd/internal/win"
	"modavd/internal/win/wintest"
)

func rectAt(x, y, w, h int32) win.Rect { return win.Rect{Left: x, Top: y, Right: x + w, Bottom: y + h} }

// placeRestart is a bridge task whose first qemu is the fixture's stand-in: the old window is put at old (or
// minimized), the task restarts, the stand-in hides and goes, and a second stand-in comes with its window at first. It
// returns the second stand-in; the task ends with the test.
func placeRestart(t *testing.T, old [4]int, minimize bool, first [4]int) (*overlayFixture, *wintest.Emulator) {
	t.Helper()
	f := newOverlayFixture(t)
	lock, free, err := host.TryLock(f.m.lockPath(f.i, bridgeTaskLock))
	if err != nil || !free {
		t.Fatalf("startup task lock: %v %v", free, err)
	}
	t.Cleanup(lock.Unlock)
	var current atomic.Pointer[host.Process]
	q0 := f.q
	current.Store(&q0)
	withVar(t, &qemuScan, func([]int) map[int]win.Process {
		if q := current.Load(); q != nil {
			return map[int]win.Process{f.i: *q}
		}
		return nil
	})
	f.run.Find = func() (host.Process, bool, error) {
		if q := current.Load(); q != nil {
			return *q, true, nil
		}
		return host.Process{}, false, nil
	}
	job := &bridgeBoot{m: f.m, i: f.i, state: bridgeBootState{Round: testRound, Step: "bridge", Done: 600}}
	job.publish()
	f.emu.Move(old[0], old[1], old[2], old[3])
	f.start()
	f.waitFor("first window covered", placeLimit, f.covered)
	if minimize {
		g := win.GeometryOf(f.emu.Main)
		cover := topAt((g.Client.Left+g.Client.Right)/2, (g.Client.Top+g.Client.Bottom)/2)
		f.emu.Minimize()
		f.waitFor("minimized", 10*time.Second, func() bool { return win.GeometryOf(f.emu.Main).Minimized })
		// The overlay has looked at the minimized window once it has hidden the cover (the same look forgets the old
		// place). A fixed 300 ms was not always enough on a busy CI machine: the replacement was put at the old place
		// (ModAVD/ModAVD#403).
		f.waitFor("the cover hidden with the minimized window", 15*time.Second, func() bool { return !win.GeometryOf(cover).Visible })
	}
	if err := job.restart(); err != nil {
		t.Fatal(err)
	}
	f.emu.Hide()
	current.Store(nil)
	time.Sleep(300 * time.Millisecond)
	second := wintest.Start(t)
	second.Move(first[0], first[1], first[2], first[3])
	q, ok := host.FindProcess(second.PID)
	if !ok {
		t.Fatal("replacement process not found")
	}
	me := f.run.Watch
	f.m.writeWatchInfo(f.i, watchInfo{QemuPID: q.PID, QemuCreated: q.Created, WatchPID: me.PID, WatchCreated: me.Created})
	current.Store(&q)
	f.q = q
	// the end: the replacement is set up and the task ends, and the overlay has gone before the next test starts one
	// (one per process)
	t.Cleanup(func() {
		f.boot.Store(&[2]bool{true, true})
		f.record(func(r *readyRecord) { r.Done = true })
		job.finish(nil, nil)
		f.wait("the overlay's end", placeLimit)
	})
	return f, second
}

func frameOf(e *wintest.Emulator) win.Rect { return win.GeometryOf(e.Main).Frame }

// placeLimit is how long these tests wait for the overlay to put a window somewhere (or to end): it only has to be
// longer than anything that is not stuck. 3 and 5 s were not enough on a busy CI machine (ModAVD/ModAVD#403); a window
// that is never put there still fails, after this long, with where it is.
const placeLimit = 20 * time.Second

// waitFrame waits until the window of e has the frame want, and fails with where it is (and its state) if it has not
// within placeLimit.
func waitFrame(t *testing.T, e *wintest.Emulator, want win.Rect, what string) {
	t.Helper()
	deadline := time.Now().Add(placeLimit)
	for frameOf(e) != want {
		if time.Now().After(deadline) {
			t.Fatalf("%s: window %#x at %+v, want %v (after %v; foreground %#x)", what, e.Main, win.GeometryOf(e.Main), want,
				placeLimit, foregroundNow())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The replacement window moves itself back to its own place once after it was put (the emulator's own move to
// window.x/y): it is put again and ends at the old place. Once it has stayed there, a move from outside (the user's,
// with the windows given back) is not undone, even while the task still runs.
func TestOverlayRunPlacesTheReplacementAgain(t *testing.T) {
	x, y := wintest.X, wintest.Y
	_, second := placeRestart(t, [4]int{x + 40, y + 30, 640, 400}, false, [4]int{x + 300, y + 300, 640, 400})
	target := rectAt(int32(x+40), int32(y+30), 640, 400)
	waitFrame(t, second, target, "not put at the old place")
	second.Move(x+300, y+300, 640, 400) // the emulator's own move, right after
	waitFrame(t, second, target, "not put back")
	time.Sleep(placeSteady + 700*time.Millisecond) // steady there: the placing is done
	away := rectAt(int32(x+500), int32(y+120), 640, 400)
	second.Move(x+500, y+120, 640, 400)
	time.Sleep(1500 * time.Millisecond)
	if got := frameOf(second); got != away {
		t.Fatalf("moved after the placing was done: %v, want %v", got, away)
	}
}

// The old window was portrait, the replacement starts landscape: its size is left alone (its middle goes on the old
// window's middle) until it turns; then it gets the old place and size.
func TestOverlayRunPlacesTheReplacementAfterItTurns(t *testing.T) {
	x, y := wintest.X, wintest.Y
	_, second := placeRestart(t, [4]int{x + 100, y, 400, 700}, false, [4]int{x, y + 100, 700, 400})
	middle := rectAt(int32(x+100+200-350), int32(y+350-200), 700, 400)
	waitFrame(t, second, middle, "landscape replacement not at its own size and the old middle")
	time.Sleep(time.Second)
	if got := frameOf(second); got != middle {
		t.Fatalf("landscape replacement changed to %v before turning", got)
	}
	second.Move(x+250, y+120, 225, 400) // turned, smaller and elsewhere
	target := rectAt(int32(x+100), int32(y), 400, 700)
	waitFrame(t, second, target, "turned replacement not at the old place and size")
}

// The old window was minimized: the replacement keeps the place the emulator gives it.
func TestOverlayRunLeavesTheReplacementOfAMinimizedWindow(t *testing.T) {
	x, y := wintest.X, wintest.Y
	f, second := placeRestart(t, [4]int{x + 40, y + 30, 640, 400}, true, [4]int{x + 300, y + 300, 640, 400})
	own := rectAt(int32(x+300), int32(y+300), 640, 400)
	f.waitFor("replacement disabled", placeLimit, func() bool { return !win.IsWindowEnabled(second.Main) })
	time.Sleep(time.Second)
	if got := frameOf(second); got != own {
		t.Fatalf("the replacement of a minimized window was moved to %v", got)
	}
}

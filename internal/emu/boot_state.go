package emu

import (
	"context"
	"time"

	"modavd/internal/emu/bootprogress"
	"modavd/internal/emu/bootready"
	"modavd/internal/emu/bootsetup"
	"modavd/internal/emu/contract"
	emuoverlay "modavd/internal/emu/overlay"
	"modavd/internal/engine"
	"modavd/internal/host"
)

type setupMarker = bootsetup.Marker

const (
	SetupMarkerGrace  = bootsetup.SetupMarkerGrace
	SetupMarkerMaxAge = bootsetup.SetupMarkerMaxAge
)

var setupMarkerWrite = writeFileReplace

func (m *Manager) bootSetupStore() bootsetup.Store {
	return bootsetup.Store{Root: m.Root, Log: m.Log, WriteAtomic: setupMarkerWrite}
}
func (m *Manager) setupMarkerPath(i int) string                { return m.bootSetupStore().Path(i) }
func (m *Manager) readSetupMarker(i int) (setupMarker, bool)   { return m.bootSetupStore().Read(i) }
func (m *Manager) writeSetupMarker(i int, s setupMarker) error { return m.bootSetupStore().Write(i, s) }
func (m *Manager) writeSetupMarkerLocked(i int, s setupMarker) error {
	return m.bootSetupStore().WriteLocked(i, s)
}
func (m *Manager) removeSetupMarker(i int) { m.bootSetupStore().Remove(i) }

func (m *Manager) bootProgressStore() bootprogress.Store {
	return bootprogress.Store{AvdHome: m.Root.AvdHome()}
}

func (m *Manager) recordBootSeconds(i int, seconds float64) {
	if err := m.bootProgressStore().RecordSeconds(i, seconds); err != nil {
		m.Log.Debugf("实例 %d 记不下这次开机用时: %v", i, err)
	}
}

func (m *Manager) publishBootProgress(i int, round, step string, done int) {
	if err := m.bootProgressStore().Publish(i, round, step, done); err != nil {
		m.Log.Debugf("实例 %d 记不下开机进度: %v", i, err)
	}
}

func (m *Manager) clearBootProgress(i int) {
	if err := m.bootProgressStore().Clear(i); err != nil {
		m.Log.Debugf("实例 %d 删不掉开机进度: %v", i, err)
	}
}

// startBar is the bar of the start that holds instance i now, per mille (0: none): the execution bridge's task when one
// runs, else the start's own (only while some start holds the start lock: what a killed start left is not believed).
func (m *Manager) startBar(i int, startHeld bool) int {
	if task, ok := m.readBridgeBoot(i); ok {
		return task.Done
	}
	if p, ok := m.bootProgressStore().Read(i); ok && startHeld {
		return p.Done
	}
	return 0
}

const (
	readyStepBoot       = contract.ReadyStepBoot
	readyStepTune       = contract.ReadyStepTune
	readyStepSDCard     = contract.ReadyStepSDCard
	readyAfterBootMax   = bootready.AfterBootMax
	readySDCardFrom     = bootready.SDCardFrom
	readyHeartbeatEvery = 5 * time.Second
)

var bootSetupCap = bootready.DefaultCap
var readyClockMS = host.MonotonicMS
var readyWrite = writeFileReplace

type readyTracker = bootready.Tracker
type readyRecord = bootready.Record
type bootSetupState = contract.BootSetupState

// The launch marker is owned by Start. Readiness only sees its matched round and heartbeat.
func (m *Manager) readiness() bootready.Store {
	return bootready.Store{
		AvdHome: m.Root.AvdHome(), Log: m.Log, Cap: bootSetupCap, ClockMS: readyClockMS,
		Write: func(p string, b []byte, t string) error { return readyWrite(p, b, t) },
		Marker: func(i int, q host.Process, now time.Time) (bootready.Marker, bool) {
			mk, ok := m.readSetupMarker(i)
			use, _ := bootsetup.Use(mk, ok, q, now)
			return bootready.Marker{Round: mk.Round, AliveMS: mk.AliveMS}, use
		},
		ReleaseHeartbeat: m.releaseSetupMarker,
	}
}

// guestBootIDOf is the guest's boot_id for the readers (one adb shell; "" when it cannot be read).
func (m *Manager) guestBootIDOf(ctx context.Context, i int) func() string {
	return func() string {
		_, id, _ := m.guestBoot(ctx, i, false)
		return id
	}
}

// releaseSetupMarker stops the heartbeat of the instance's setup marker (the readers then do not wait for a record
// that will not come); best effort.
func (m *Manager) releaseSetupMarker(i int) {
	if mk, ok := m.readSetupMarker(i); ok && mk.AliveMS != 0 {
		mk.AliveMS = 0
		m.writeSetupMarker(i, mk)
	}
}

// heartbeatDue: the boot wait refreshes the setup marker's AliveMS (last: when it did, now: the counter), at most this\n// often.
func heartbeatDue(last, now int64) bool {
	return now-last >= readyHeartbeatEvery.Milliseconds() || now < last
}

// bootRound binds the visible progress and window keeper to one Start attempt.
// It is not the owner of the start/stop locks. A bridge task owns its own
// overlay across child boots and is the only party that releases that handle.
type bootRound struct {
	m         *Manager
	i         int
	kind      engine.Kind
	task      *bridgeBoot
	id        string
	overlay   *overlayHandle
	published bool
	watched   bool
}

func (m *Manager) beginBootRound(i int, k engine.Kind, task *bridgeBoot, progress *progressor) *bootRound {
	r := &bootRound{m: m, i: i, kind: k, task: task, id: newRound(), published: true}
	if task != nil {
		r.id, r.overlay = task.State().Round, task.overlay
	} else {
		m.clearBootProgress(i)
		progress.pub = func(step string, done int) { m.publishBootProgress(i, r.id, step, done) }
	}
	return r
}

func (r *bootRound) close() {
	if r.task == nil {
		r.m.clearBootProgress(r.i)
		r.overlay.Release()
	}
}

func (r *bootRound) confirm() {
	if r.task == nil {
		r.overlay.Confirm(emuoverlay.ConfirmWait)
	}
}

func (r *bootRound) watch(q host.Process) {
	if r.overlay != nil && !r.watched && q.PID != 0 && q.Created != 0 {
		r.watched = true
		r.m.startBootWatch(r.i, q, r.kind)
	}
}

func (r *bootRound) cover(windowed bool, q host.Process) {
	if windowed && r.overlay == nil {
		if !r.published {
			r.m.Log.Warnf("实例 %d 这一轮的标记写不进去，这次不起开机遮罩（开机照常进行）", r.i)
			return
		}
		r.overlay = r.m.startBootOverlay(r.i, r.id)
		if r.task != nil {
			r.task.overlay = r.overlay
		}
	}
	r.watch(q)
}

func (m *Manager) observeSetupMarker(i int, marker *setupMarker, q host.Process, launched bool, window time.Duration) {
	if marker == nil {
		return
	}
	if marker.QemuPID == 0 && q.Created != 0 {
		marker.QemuPID, marker.QemuCreated = q.PID, q.Created
		if started := q.StartedAt(); launched && !started.IsZero() {
			marker.ValidUntil = started.Add(window).Unix()
		}
		marker.AliveMS = readyClockMS()
		m.writeSetupMarker(i, *marker)
	} else if now := readyClockMS(); heartbeatDue(marker.AliveMS, now) {
		marker.AliveMS = now
		m.writeSetupMarker(i, *marker)
	}
}

package emu

import (
	"context"
	"modavd/internal/emu/bootready"
	"modavd/internal/emu/bootsetup"
	"modavd/internal/emu/contract"
	"modavd/internal/host"
	"time"
)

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

// needReady starts the record of a take-over that finds it has real work to do (the instance is not initialized, or the
// host input method is installed or replaced), if it has none yet.
func (p *progressor) needReady() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ready == nil && p.lazyReady != nil {
		p.ready, p.lazyReady = p.lazyReady(), nil
		p.ready.Step(p.lastStep)
	}
}

// readySDCard tells the record the setup waits for /sdcard (readyTracker.sdcard).
func (p *progressor) readySDCard() {
	if p != nil {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.ready.Sdcard()
	}
}

// readyStep tells the record the step the setup is at.
func (p *progressor) readyStep(step string) {
	if p != nil {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.ready.Step(step)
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

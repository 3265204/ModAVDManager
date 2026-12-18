package emu

import "modavd/internal/emu/bootsetup"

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

//go:build windows

package emu

func (m *Manager) readWindowRecord(i int) (windowRecord, bool) { return m.windowProcess().Read(i) }
func (m *Manager) writeWindowRecord(i int, r windowRecord) error {
	return m.windowProcess().Write(i, r)
}
func (m *Manager) windowLogPath(i int) string               { return m.windowProcess().LogPath(i) }
func (m *Manager) windowProgramEnv(i int) ([]string, error) { return m.windowProcess().Environment(i) }

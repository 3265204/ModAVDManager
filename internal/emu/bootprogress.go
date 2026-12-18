package emu

import "modavd/internal/emu/bootprogress"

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

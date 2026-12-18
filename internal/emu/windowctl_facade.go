package emu

import (
	"context"

	"modavd/internal/emu/windowctl"
	"modavd/internal/host"
)

// Thin facade forwarding boss key and window arrangement APIs to internal/emu/windowctl.
type (
	BossKeyTarget = windowctl.BossKeyTarget
	BossKeyToggle = windowctl.BossKeyToggle
)

func (m *Manager) windowController() *windowctl.Service {
	return &windowctl.Service{
		Root:  m.Root,
		Log:   m.Log,
		Qemus: m.qemus,
		WindowTargetOf: func(i int, p host.Process) (uint32, bool, bool) {
			return windowTargetOf(m, i, p)
		},
		WindowsShownOf: m.windowsShownOf,
		SetWindowVisible: func(ctx context.Context, i int, visible bool) error {
			_, err := m.SetWindowVisible(ctx, i, visible)
			return err
		},
	}
}

func (m *Manager) bossKeyOf(i int) string { return m.windowController().BossKeyOf(i) }

func (m *Manager) setBossKey(i int, key string) error { return m.windowController().SetBossKey(i, key) }

func (m *Manager) BossKeyTargets(ctx context.Context) ([]BossKeyTarget, error) {
	return m.windowController().BossKeyTargets(ctx)
}

func (m *Manager) ToggleBossKey(ctx context.Context, key string) (*BossKeyToggle, error) {
	return m.windowController().ToggleBossKey(ctx, key)
}

func (m *Manager) ShowHiddenWindows(ctx context.Context) ([]int, error) {
	return m.windowController().ShowHiddenWindows(ctx)
}

func (m *Manager) ArrangeWindows(ctx context.Context) (int, error) {
	return m.windowController().ArrangeWindows(ctx)
}

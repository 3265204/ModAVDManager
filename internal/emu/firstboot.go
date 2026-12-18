package emu

import (
	"context"
	"modavd/internal/adb"
	"modavd/internal/emu/bootsetup"
	"modavd/internal/emu/guesthome"

	"modavd/internal/engine"
)

// firstBootInit binds the Classic initialization to the already selected guest.
func (m *Manager) firstBootInit(ctx context.Context, i int) {
	bootsetup.InitializeClassic(ctx, m.Root, i, m.Log, bootsetup.ClassicInitialization{
		Basic: func() adb.Result {
			return m.shell(ctx, i, "svc bluetooth disable ; settings put secure immersive_mode_confirmations confirmed", 0)
		},
		DisablePreinstalled: func() string { return m.guestTune().DisableClassicPreinstalled(ctx, i) },
		Launcher:            func() string { return m.guestHome().Install(ctx, i, engine.Classic, true) },
		Renderer:            func(mode string) (string, bool, bool) { return m.guestTune().RendererState(ctx, i, mode) },
	})
}

// The Manager pins guest operations to the same instance as the current boot.
func (m *Manager) guestHome() guesthome.Service {
	return guesthome.Service{Root: m.Root, Log: m.Log, Su: m.su, GuestAt: func(ctx context.Context, i int) guesthome.IO {
		g := m.guestIO(ctx, i)
		return guesthome.IO{Shell: g.shell, ADB: g.adb}
	}}
}

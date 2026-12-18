package emu

import (
	"context"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/emu/bootsetup"
	"modavd/internal/emu/guesthome"
	"modavd/internal/emu/guesttune"
	"modavd/internal/engine"
	"modavd/internal/jsonord"
)

const appKeepaliveKey = guesttune.AppKeepaliveKey

func keepBackgroundApps(meta *jsonord.Obj) bool { return guesttune.KeepBackgroundApps(meta) }

func (m *Manager) guestTune() guesttune.Service {
	return guesttune.Service{Root: m.Root, Log: m.Log, ADB: m.ADB, Shell: m.shell, Su: m.su, PushGuestScript: m.pushGuestScript}
}

func (m *Manager) setupCaptivePortalHTTPSURL(ctx context.Context, i int, url string) {
	s := m.guestTune()
	s.SetupCaptivePortalHTTPSURL(ctx, i, url)
}

func (m *Manager) setupAppKeepalive(ctx context.Context, i int) {
	s := m.guestTune()
	s.SetupAppKeepalive(ctx, i)
}

func (m *Manager) setupVulkanMode(ctx context.Context, i int) {
	s := m.guestTune()
	s.SetupVulkanMode(ctx, i)
}

func (m *Manager) setupNotificationSound(ctx context.Context, i int) {
	s := m.guestTune()
	s.SetupNotificationSound(ctx, i)
}

func (m *Manager) setupQuietNotifications(ctx context.Context, i int) {
	s := m.guestTune()
	s.SetupQuietNotifications(ctx, i)
}

// Resolve title-bar input within the configuration lock held by guesttune.
func (m *Manager) setupOrientation(ctx context.Context, inst *avd.Instance, orientation string) error {
	return m.guestTune().SetupOrientation(ctx, inst, orientation, func(i int) (string, int, bool) {
		marker, ok := m.readSetupMarker(i)
		if !ok || marker.ClickedRotation == nil {
			return "", 0, false
		}
		q, running, _ := startFindQemu(m, i)
		return marker.Orientation, *marker.ClickedRotation, running && marker.Matches(q)
	})
}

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

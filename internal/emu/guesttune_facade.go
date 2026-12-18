package emu

import (
	"context"

	"modavd/internal/avd"
	"modavd/internal/emu/guesttune"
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

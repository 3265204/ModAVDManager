package emu

import (
	"context"

	"modavd/internal/emu/guesttune"
	"modavd/internal/jsonord"
)

const appKeepaliveKey = guesttune.AppKeepaliveKey

func keepBackgroundApps(meta *jsonord.Obj) bool { return guesttune.KeepBackgroundApps(meta) }

func (m *Manager) guestTune() guesttune.Service {
	return guesttune.Service{Root: m.Root, Log: m.Log, ADB: m.ADB, Shell: m.shell, PushGuestScript: m.pushGuestScript}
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

package emu

import (
	"context"

	"modavd/internal/avd"
	"modavd/internal/emu/prefetch"
	"modavd/internal/host"
	"modavd/internal/instsettings"
)

func (m *Manager) prefetcher() *prefetch.Service {
	return &prefetch.Service{
		Log:              m.Log,
		SkipDiskStep:     m.skipDiskStep,
		BridgePayloadDir: m.bridgePayloadDir,
		PushGuestScript:  m.pushGuestScript,
		Push:             m.push,
		Shell:            m.shell,
		SystemMemory:     func() (host.SystemMemory, error) { return systemMemory() },
	}
}

func (m *Manager) setupLaunchPrefetch(ctx context.Context, inst *avd.Instance, settings instsettings.Settings, pkg string) {
	m.prefetcher().SetupLaunchPrefetch(ctx, inst, settings, pkg)
}

func (m *Manager) startDataPrefetch(ctx context.Context, inst *avd.Instance, settings instsettings.Settings) context.CancelFunc {
	return m.prefetcher().StartDataPrefetch(ctx, inst, settings)
}

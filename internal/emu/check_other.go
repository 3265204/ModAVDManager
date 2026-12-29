//go:build !darwin

package emu

import (
	"context"

	"modavd/internal/root"
)

func (m *Manager) platformCheckItems() []CheckItem { return nil }

func (m *Manager) graphicsItem(ctx context.Context, useCache bool) CheckItem {
	// Only Windows implements the child probe. A missing Linux probe
	// says nothing about the host driver or the emulator's renderer.
	if root.CurrentPlatform().Linux() {
		return CheckItem{ID: "vulkan", Title: "显卡 Vulkan", Reason: "当前平台暂不支持 Vulkan 探测"}
	}
	return vulkanItemFromProbe(m.probeVulkan(ctx, useCache))
}

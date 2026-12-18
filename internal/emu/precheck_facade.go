package emu

import (
	"context"
	"io"

	"modavd/internal/avd"
	"modavd/internal/emu/precheck"
	"modavd/internal/engine"
	"modavd/internal/root"
)

// Thin facade forwarding host precheck and Vulkan probe APIs to internal/emu/precheck.
type (
	CheckItem        = precheck.CheckItem
	CheckOptions     = precheck.CheckOptions
	CheckResult      = precheck.CheckResult
	SystemImageInfo  = precheck.SystemImageInfo
	SystemImageState = precheck.SystemImageState
	EngineCheck      = precheck.EngineCheck
	ComponentStatus  = precheck.ComponentStatus
)

const VulkanProbeArg = precheck.VulkanProbeArg

func RunVulkanProbe(w io.Writer) int { return precheck.RunVulkanProbe(w) }

func ComponentStatuses(comps []root.ComponentStatus) []ComponentStatus {
	return precheck.ComponentStatuses(comps)
}

func SystemImageInfoFor(c root.ImageChoice) *SystemImageInfo { return precheck.SystemImageInfoFor(c) }

func ImageChoiceOf(r *root.Root) root.ImageChoice { return precheck.ImageChoiceOf(r) }

func (m *Manager) prechecker() *precheck.Checker {
	var envFn func() []string
	if m.ADB != nil {
		envFn = m.ADB.Env
	}
	return &precheck.Checker{
		Root:          m.Root,
		Log:           m.Log,
		Env:           envFn,
		RootInfo:      m.RootInfo,
		EngineOptions: m.engineOptions,
		DiskFree:      func(path string) (uint64, error) { return hostDiskFree(path) },
	}
}

// Check runs all host checks (path, components, emulator, acceleration, vulkan, disk).
func (m *Manager) Check(ctx context.Context, opt CheckOptions) (*CheckResult, error) {
	return m.prechecker().Check(ctx, opt)
}

func (m *Manager) precheckBeforeLaunch(ctx context.Context, k engine.Kind, launchDisk func() CheckItem) error {
	return m.prechecker().BeforeLaunch(ctx, k, launchDisk)
}

// launchDiskItem is called only on a cold launch with the instance's start
// lock held. Reclaim a verified interrupted Next copy before testing the
// unchanged host-space floor; standalone health checks remain read-only.
// A verified abandoned host copy can consume launch space even when KernelSU
// is disabled for this boot. The actual resize still has its own KernelSU gate.
func (m *Manager) launchDiskItem(in *avd.Instance, spec engine.Spec) CheckItem {
	if spec.Kind == engine.Next && spec.Disk.Grow && in.NextPlay() {
		if err := m.clearInterruptedNextGrow(in, spec); err != nil {
			m.Log.Warnf("实例 %d 开机前无法清理扩容临时副本，未动原盘: %v", in.Index, err)
		}
	}
	return m.diskItemNow()
}

func (m *Manager) diskItemNow() CheckItem {
	return m.prechecker().DiskItemNow()
}

package emu

import (
	"context"
	"slices"
	"strings"

	"modavd/internal/avd"
	"modavd/internal/engine"
	"modavd/internal/errs"
)

type DeviceOptions struct {
	HardwarePresets  map[string]avd.DeviceNames `json:"hardware_presets,omitempty"`
	DeviceProfiles   []avd.DeviceProfile        `json:"device_profiles"`
	ProfileAvailable bool                       `json:"profile_available"`
}

func (m *Manager) DeviceOptions(_ context.Context, i int) (*DeviceOptions, error) {
	in, err := m.instance(i)
	if err != nil {
		return nil, err
	}
	if in.Engine != engine.Next {
		return nil, errs.New(errs.Unsupported, "机型预设仅适用于新引擎")
	}
	opts := &DeviceOptions{DeviceProfiles: avd.DeviceProfiles(), ProfileAvailable: m.deviceProfilesAvailable(in)}
	if avd.DeviceNamesSupported(in.Engine.Runtime().Process) {
		opts.HardwarePresets = avd.DeviceNamePresets()
	}
	return opts, nil
}

// A successful module install does not imply its early boot hook ran.
func (m *Manager) checkBootModel(ctx context.Context, in *avd.Instance) {
	p, ok := avd.LookupDeviceProfile(in.DeviceProfile())
	if !ok {
		return
	}
	if !m.bootModelMatches(ctx, in, p) {
		m.Log.Warnf("实例 %d：Android 未应用所选机型 %s，请检查 KernelSU 或恢复默认后冷启动", in.Index, p.ID)
	}
}

// checkBootNames is checkBootModel for the CPU and GPU names.
func (m *Manager) checkBootNames(ctx context.Context, in *avd.Instance) {
	if name := m.missingBootName(ctx, in); name != "" {
		m.Log.Warnf("实例 %d 未应用 CPU 或 GPU 名称（%s），请检查 KernelSU 和 ANGLE，或清空名称后冷启动", in.Index, name)
	}
}

// missingBootName is the property of the first set name that the guest does not report, "" when it has all of them.
func (m *Manager) missingBootName(ctx context.Context, in *avd.Instance) string {
	for _, field := range in.DeviceNames().Fields() {
		if field.Value == nil {
			continue
		}
		r := m.shell(ctx, in.Index, "getprop "+field.Property, 0)
		if r.Code != 0 || strings.TrimSpace(r.Out) != *field.Value {
			return field.Property
		}
	}
	return ""
}

func (m *Manager) bootModelMatches(ctx context.Context, in *avd.Instance, p avd.DeviceProfile) bool {
	r := m.shell(ctx, in.Index, "getprop ro.product.manufacturer; getprop ro.product.brand; getprop ro.product.model", 0)
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(r.Out, "\r", "")), "\n")
	return r.Code == 0 && slices.Equal(lines, []string{p.Manufacturer, p.Brand, p.Model})
}

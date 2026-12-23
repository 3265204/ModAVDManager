package ksu

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"modavd/internal/avd"
	"modavd/internal/instsettings"
)

// Match only complete built-in selectors. The hook performs no writes to
// persistent properties and does not touch hardware or attestation values.
func nextDeviceProfileScript() string {
	var b strings.Builder
	b.WriteString("\n# Optional public Android Build identity, before zygote.\ncase \" $(cat /proc/cmdline) \" in\n")
	for _, p := range avd.DeviceProfiles() {
		fmt.Fprintf(&b, "  *\" %s%s \"*)\n", avd.DeviceProfileBootArg, p.ID)
		for _, field := range [][2]string{{"manufacturer", p.Manufacturer}, {"brand", p.Brand}, {"model", p.Model}} {
			value := strings.ReplaceAll(field[1], "'", "'\\''")
			fmt.Fprintf(&b, "    /data/adb/ksu/bin/resetprop -n ro.product.%s '%s'\n", field[0], value)
		}
		b.WriteString("    ;;\n")
	}
	b.WriteString("esac\n")
	return b.String()
}

// StockProfilesAvailable checks both explicit consent and verified local files.
func (s Service) StockProfilesAvailable(in *avd.Instance, settings instsettings.Settings) bool {
	if !stockKernelSUOptIn(in, settings) {
		return false
	}
	p, dir, err := s.NextKernelSU()
	if err != nil {
		return false
	}
	for _, file := range p.Files {
		if !file.IsManager {
			if _, err := p.ReadVerified(dir, file.Name); err != nil {
				return false
			}
		}
	}
	return true
}

// CheckBootModel warns if the preset did not take effect. A successful module
// install does not imply its early boot hook ran.
func (s Service) CheckBootModel(ctx context.Context, in *avd.Instance) {
	p, ok := avd.LookupDeviceProfile(in.DeviceProfile())
	if !ok {
		return
	}
	if !s.bootModelMatches(ctx, in, p) {
		s.Log.Warnf("实例 %d：Android 未应用所选机型 %s，请检查 KernelSU 或恢复默认后冷启动", in.Index, p.ID)
	}
}

func (s Service) bootModelMatches(ctx context.Context, in *avd.Instance, p avd.DeviceProfile) bool {
	r := s.Shell(ctx, in.Index, "getprop ro.product.manufacturer; getprop ro.product.brand; getprop ro.product.model", 0)
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(r.Out, "\r", "")), "\n")
	return r.Code == 0 && slices.Equal(lines, []string{p.Manufacturer, p.Brand, p.Model})
}

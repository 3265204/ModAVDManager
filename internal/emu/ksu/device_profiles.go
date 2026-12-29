package ksu

import (
	"fmt"
	"strings"

	"modavd/internal/avd"
)

// Match only complete built-in selectors. The hook performs no writes to
// persistent properties and does not touch hardware or attestation values.
func nextDeviceProfileScript() string {
	return profileScript(false)
}

// The existing profile archive stays byte-identical and can coexist with
// the Linux SoC archive. Only one selector is emitted by the launcher.
func profileScript(soc bool) string {
	var b strings.Builder
	b.WriteString("\n# Optional public Android Build identity, before zygote.\ncase \" $(cat /proc/cmdline) \" in\n")
	for _, p := range avd.DeviceProfiles() {
		if (p.ID == avd.OnePlus15SoCProfile) != soc {
			continue
		}
		fmt.Fprintf(&b, "  *\" %s%s \"*)\n", avd.DeviceProfileBootArg, p.ID)
		if soc {
			b.WriteString(`    [ "$(getprop ro.hardware.egl)" = angle ] || exit 0
`)
		}
		for _, field := range p.ReportedProperties() {
			value := strings.ReplaceAll(field[1], "'", "'\\''")
			fmt.Fprintf(&b, "    /data/adb/ksu/bin/resetprop -n %s '%s'\n", field[0], value)
		}
		b.WriteString("    ;;\n")
	}
	b.WriteString("esac\n")
	return b.String()
}

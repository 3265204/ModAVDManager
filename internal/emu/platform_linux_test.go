//go:build linux && amd64

package emu

import (
	"testing"

	"modavd/internal/root"
)

func TestLinuxClassicPreflight(t *testing.T) {
	if _, failed := firstBlockingFailure([]CheckItem{{ID: "disk", Blocking: true}}); !failed {
		t.Fatal("unknown free space permitted a boot")
	}
	const usable = "KVM (version 12) is installed and usable."
	for _, tc := range []struct {
		exit   int
		output string
		ready  bool
	}{
		{0, "accel:\n0\n" + usable + "\naccel", true},
		{0, "KVM is installed and usable", true},
		{1, usable, false},
		{0, "accel:\n1\n" + usable + "\naccel", false},
		{0, "KVM is not usable.", false},
		{0, "WHPX is installed and usable", false},
	} {
		if got := parseAccelCheck(tc.exit, tc.output); got.OK != tc.ready {
			t.Errorf("exit %d, %q: %+v", tc.exit, tc.output, got)
		}
	}
	if !root.OfficialEmulatorVersionSupported("37.3.10") || !root.OfficialEmulatorVersionSupported("37.3.10.0") || root.OfficialEmulatorVersionSupported("37.2.13") || root.OfficialEmulatorVersionSupported("") {
		t.Fatal("unexpected Linux emulator revision")
	}
}

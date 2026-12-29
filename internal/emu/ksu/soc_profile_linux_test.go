//go:build linux && amd64

package ksu

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os/exec"
	"strings"
	"testing"

	"modavd/internal/avd"
)

func TestSoCSelector(t *testing.T) {
	if strings.Contains(nextDeviceProfileScript(), avd.OnePlus15SoCProfile) || strings.Contains(nextDeviceProfileScript(), "debug.angle") {
		t.Fatal("existing profile hook changed")
	}
	data, err := socZip()
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	prop, err := fs.ReadFile(z, "module.prop")
	if err != nil || len(z.File) != 2 || !strings.HasPrefix(string(prop), "id=modavd_soc\n") {
		t.Fatalf("unexpected SoC package: %s, %v", prop, err)
	}
	script, err := fs.ReadFile(z, "post-fs-data.sh")
	if err != nil {
		t.Fatal(err)
	}
	// Replace every guest operation. No host properties or command line are read.
	body := strings.NewReplacer("$(cat /proc/cmdline)", "$1", "$(getprop ro.hardware.egl)", "$2", "/data/adb/ksu/bin/resetprop", "record").Replace(string(script))
	body = "record() { test \"$#\" = 3 && test \"$1\" = -n || exit 1; printf '%s=%s\\n' \"$2\" \"$3\"; }\n" + body
	const expected = "ro.product.manufacturer=OnePlus\nro.product.brand=OnePlus\nro.product.model=CPH2747\nro.soc.manufacturer=QTI\nro.soc.model=SM8850\ndebug.angle.gl_vendor=Qualcomm\ndebug.angle.gl_renderer=Adreno (TM) 840\n"
	const arg = avd.DeviceProfileBootArg + avd.OnePlus15SoCProfile
	for _, tc := range []struct{ args, egl, want string }{
		{arg, "angle", expected}, {"quiet " + arg + " extra", "angle", expected},
		{arg, "emulation", ""}, {"modavd.model=oneplus-15", "angle", ""},
		{"", "angle", ""}, {"x" + arg, "angle", ""}, {arg + "-x", "angle", ""},
	} {
		cmd := exec.Command("sh", "-c", body, "test", tc.args, tc.egl)
		cmd.Dir = t.TempDir()
		if got, err := cmd.CombinedOutput(); err != nil || string(got) != tc.want {
			t.Fatalf("args %q driver %q output %q: %v", tc.args, tc.egl, got, err)
		}
	}
}

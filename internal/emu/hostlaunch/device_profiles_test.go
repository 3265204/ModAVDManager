package hostlaunch

import (
	"strings"
	"testing"

	"modavd/internal/avd"
	"modavd/internal/engine"
)

func TestNextDeviceProfileBootArgs(t *testing.T) {
	for _, profile := range []string{"pixel-11-pro", "galaxy-a08", "default", "pixel-8 extra"} {
		for _, disk := range []string{"", "mod.img"} {
			for _, play := range []bool{true, false} {
				args, err := nextArgsFor(engine.LinuxNextProcess, "mas_1", 23010, 4096, ArgsOptions{NextPlay: play, NextRamdisk: disk, NextDeviceProfile: profile, GPUMode: "host"})
				if err != nil {
					t.Fatal(err)
				}
				want := play && disk != "" && (profile == "pixel-11-pro" || profile == "galaxy-a08")
				if strings.Contains(strings.Join(args, " "), "modavd.model=") != want {
					t.Errorf("profile %q, ramdisk %q, play %t: %v", profile, disk, play, args)
				}
			}
		}
	}
}

func TestDeviceNameArgumentsRequireLinuxPlayRamdisk(t *testing.T) {
	names := avd.DeviceNamePresets()["oneplus-15"]
	for _, host := range []engine.ProcessModel{engine.LinuxNextProcess, engine.WindowsNextProcess} {
		for _, play := range []bool{false, true} {
			for _, disk := range []string{"", "test.img"} {
				args, err := nextArgsFor(host, "mas_1", 23010, 4096, ArgsOptions{NextPlay: play, NextRamdisk: disk, GPUMode: "host", NextDeviceNames: names})
				if err != nil {
					t.Fatal(err)
				}
				line := strings.Join(args, " ")
				want := host == engine.LinuxNextProcess && play && disk != ""
				if strings.Contains(line, "modavd.gl_renderer=") != want || strings.Contains(line, "Adreno") || strings.Contains(line, "modavd.model=") {
					t.Errorf("unexpected device arguments: %s", line)
				}
			}
		}
	}
}

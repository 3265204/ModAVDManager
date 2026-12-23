package hostlaunch

import (
	"strings"
	"testing"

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

func TestNextLinkerBootArgs(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, disk := range []string{"", "mod.img"} {
			for _, play := range []bool{true, false} {
				args, err := nextArgsFor(engine.LinuxNextProcess, "mas_1", 23010, 4096, ArgsOptions{NextPlay: play, NextRamdisk: disk, NextLinkerAlias: enabled, NextDeviceProfile: "xiaomi-14", GPUMode: "host"})
				if err != nil {
					t.Fatal(err)
				}
				line := strings.Join(args, " ")
				ksu := play && disk != ""
				if strings.Contains(line, "modavd.linker_alias=1") != (ksu && enabled) || strings.Contains(line, "modavd.model=xiaomi-14") != ksu {
					t.Fatalf("play=%v disk=%q enabled=%v args=%v", play, disk, enabled, args)
				}
			}
		}
	}
}

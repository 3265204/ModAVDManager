//go:build windows

package avd

import (
	"os"
	"testing"

	"modavd/internal/engine"
	"modavd/internal/instsettings"
)

func TestCustomSizeLivesInSettingsFile(t *testing.T) {
	r := newRoot(t)
	setting := func(want string) {
		t.Helper()
		if s, warnings := instsettings.Load(Dir(r, 0), nil); s.Resolution != want || len(warnings) != 0 {
			t.Fatalf("resolution %q, want %q (%q)", s.Resolution, want, warnings)
		}
	}
	shown := func(want [3]int) {
		t.Helper()
		in, err := Get(r, 0)
		if err != nil {
			t.Fatal(err)
		}
		if w, h, dpi := in.Display(0); [3]int{w, h, dpi} != want {
			t.Fatalf("display = %dx%d DPI %d, want %v", w, h, dpi, want)
		}
	}
	onDisk := func(want DisplaySize) {
		t.Helper()
		cfg, err := ReadIni(ConfigPath(r, 0))
		if err != nil || configuredSize(cfg) != want {
			t.Fatalf("config.ini has %v, want %v (%v)", configuredSize(cfg), want, err)
		}
	}
	size := DisplaySize{1600, 900}
	if _, err := Create(r, 0, CreateOptions{MemoryMB: 4096, CPU: 4, FPS: 60, DataPartitionGB: 64, Size: &size}); err != nil {
		t.Fatal(err)
	}
	setting("1600x900")
	onDisk(size)

	size = DisplaySize{1920, 1200}
	if _, err := Update(r, 0, UpdateOptions{Size: &size}); err != nil {
		t.Fatal(err)
	}
	setting("1920x1200")
	onDisk(size)

	// an edit by hand shows at once and reaches the emulator's file with the next boot
	if err := instsettings.Save(Dir(r, 0), engine.Classic, [][2]string{{instsettings.KeyResolution, "1024x600"}}); err != nil {
		t.Fatal(err)
	}
	shown([3]int{1024, 600, 240})
	onDisk(size)
	for _, wantWrite := range []bool{true, false} {
		if wrote, err := ApplyDisplay(r, 0); err != nil || wrote != wantWrite {
			t.Fatalf("ApplyDisplay = %v, %v", wrote, err)
		}
	}
	onDisk(DisplaySize{1024, 600})

	portrait := OrientationPortrait
	if _, err := Update(r, 0, UpdateOptions{Orientation: &portrait}); err != nil {
		t.Fatal(err)
	}
	setting("1024x600")
	onDisk(DisplaySize{1024, 600})

	preset := 1080
	if _, err := Update(r, 0, UpdateOptions{Resolution: &preset}); err != nil {
		t.Fatal(err)
	}
	setting(instsettings.AutoValue)
	shown([3]int{1920, 1080, 280})
	if wrote, err := ApplyDisplay(r, 0); err != nil || wrote {
		t.Fatalf("ApplyDisplay after the preset = %v, %v", wrote, err)
	}
}

func TestPresetsLeaveSettingsFileAlone(t *testing.T) {
	r := newRoot(t)
	if _, err := Create(r, 0, CreateOptions{MemoryMB: 4096, CPU: 4, FPS: 60, DataPartitionGB: 64}); err != nil {
		t.Fatal(err)
	}
	preset, same := 720, DisplaySize{1920, 1080}
	for _, opt := range []UpdateOptions{{Resolution: &preset}, {Size: &same}} {
		if _, err := Update(r, 0, opt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(instsettings.Path(Dir(r, 0))); !os.IsNotExist(err) {
		t.Fatalf("a preset wrote modavd.toml: %v", err)
	}
}

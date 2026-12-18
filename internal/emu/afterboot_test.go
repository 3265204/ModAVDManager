//go:build windows

package emu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modavd/internal/avd"
)

func TestSetupOrientationPolicy(t *testing.T) {
	m, i := opsTestInstance(t)
	copyTestExe(t, m.Root.AdbExe())
	startFake(t, m.Root.AdbExe(), "server", m.Root.AdbServerPort())
	t.Setenv(fakeAdbEnv, "client")
	for _, tc := range []struct {
		orientation, rotation, fixed string
	}{
		{avd.OrientationPortrait, "3", "disabled"},
		{avd.OrientationLandscape, "0", "enabled"},
	} {
		if _, err := avd.Update(m.Root, i, avd.UpdateOptions{Orientation: &tc.orientation}); err != nil {
			t.Fatal(err)
		}
		logPath := filepath.Join(t.TempDir(), "adb.log")
		t.Setenv(fakeAdbLogEnv, logPath)
		inst, err := avd.Get(m.Root, i)
		if err != nil {
			t.Fatal(err)
		}
		m.setupOrientation(t.Context(), inst, tc.orientation)
		log, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"wm user-rotation lock " + tc.rotation, "wm fixed-to-user-rotation " + tc.fixed} {
			if !strings.Contains(string(log), want) {
				t.Errorf("%s: missing %q in %s", tc.orientation, want, log)
			}
		}
	}
}

func TestLineHelpers(t *testing.T) {
	if got := lastNonEmptyLine("NEED_UPLOAD\r\n\r\n  "); got != "NEED_UPLOAD" {
		t.Errorf("lastNonEmptyLine = %q", got)
	}
	if got := lastNonEmptyLine(""); got != "" {
		t.Errorf("lastNonEmptyLine empty = %q", got)
	}
	if got := joinNonEmptyLines(" 0\r\n\r\n1 \n", " / "); got != "0 / 1" {
		t.Errorf("joinNonEmptyLines = %q", got)
	}
	if orText("", "x") != "x" || orText("y", "x") != "y" {
		t.Error("orText")
	}
}

func TestAppendInstanceLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "qemu.log")
	appendInstanceLog(path, "实例 2 宿主调度: 实际优先级高于正常（0x8000）")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "[ModAVD] 实例 2 宿主调度: 实际优先级高于正常（0x8000）\r\n") {
		t.Fatalf("log = %q", b)
	}
}

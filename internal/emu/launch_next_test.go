//go:build windows

package emu

import (
	"modavd/internal/emu/hostlaunch"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/engine"
	"modavd/internal/instsettings"
	"modavd/internal/logx"
	"modavd/internal/root"
	"modavd/internal/testutil"
)

func TestNextBalloonLaunchArgs(t *testing.T) {
	for _, c := range []struct {
		name                     string
		patched, play, ksu, want bool
		value                    string
	}{
		{"old QEMU auto", false, true, true, false, "auto"},
		{"old QEMU on", false, true, true, false, "on"},
		{"old QEMU off", false, true, true, false, "off"},
		{"patched auto", true, true, true, true, "auto"},
		{"patched on", true, true, true, true, "on"},
		{"patched off", true, true, true, false, "off"},
		{"KernelSU off", true, true, false, false, "on"},
		{"not Play", true, false, true, false, "on"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := New(managerTestRoot(t), nil)
			spec, _ := engine.For(engine.Next)
			writeNextEngine(t, m.Root, spec)
			if c.patched {
				markNextBalloonSupported(t, m)
			}
			dir := t.TempDir()
			writeTestFile(t, instsettings.Path(dir), "[guest]\nnext_balloon = \""+c.value+"\"\n")
			settings, warnings := instsettings.Load(dir, func(string) string { return "" })
			if len(warnings) != 0 {
				t.Fatal(warnings)
			}
			o := hostlaunch.ArgsOptions{GPUMode: "host", NextPlay: c.play}
			if c.ksu {
				o.NextRamdisk = "rd.img"
			}
			o.NextBalloon = m.nextBalloonEnabled(settings, o.NextRamdisk)
			got, err := hostlaunch.NextArgs("mas_3", 20030, 6144, o, "-global", "unrelated")
			if err != nil {
				t.Fatal(err)
			}
			got = insertLauncherArgs(got, "-timezone", "Asia/Shanghai")
			tail := []string{"-timezone", "Asia/Shanghai"}
			if c.want {
				tail = append(tail, "-qemu", "-device virtio-balloon-pci,free-page-reporting=on,ioeventfd=off")
			}
			if len(got) < len(tail) || !slices.Equal(got[len(got)-len(tail):], tail) || !slices.Contains(got, "-QuickbootFileBacked") {
				t.Fatalf("unexpected launcher arguments: %q", got)
			}
			for _, a := range []string{"-qemu", "-device", "virtio-balloon-pci,free-page-reporting=on", "-device " + "virtio-balloon-pci,free-page-reporting=on" + ",ioeventfd=off", "-global", "unrelated"} {
				if slices.Contains(got[:len(got)-len(tail)], a) {
					t.Fatalf("unexpected %q before tail: %q", a, got)
				}
			}
		})
	}
}

// TestNextLaunchArgsRules: the individual rules behind the golden lists.
func TestNextEmulatorEnv(t *testing.T) {
	dir := testutil.TempDir(t)
	r, err := root.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Root: r, Log: logx.Nop(), ADB: adb.New(r, logx.Nop())}
	userLocal := testutil.TempDir(t)
	userTemp := testutil.TempDir(t)
	t.Setenv("LOCALAPPDATA", userLocal)
	t.Setenv("TEMP", userTemp)
	t.Setenv("TMP", userTemp)
	if err := os.Unsetenv("ANDROID_TMP"); err != nil {
		t.Fatal(err)
	}
	cache := r.ShaderCacheDir()
	spec, _ := engine.For(engine.Next)
	local := filepath.Join(dir, spec.LocalAppDataRel)
	tmp := filepath.Join(dir, spec.AndroidTmpRel)

	classic := mustEmulatorEnv(t, m, engine.Classic, 3, cache)
	if got, _ := lastEnv(classic, "LOCALAPPDATA"); got != userLocal {
		t.Errorf("classic LOCALAPPDATA = %q, want the user's %q", got, userLocal)
	}
	if _, ok := lastEnv(classic, "ANDROID_TMP"); ok {
		t.Error("classic got an ANDROID_TMP")
	}
	if _, ok := lastEnv(classic, "ANDROID_EMU_ENABLE_CRASH_REPORTING"); ok {
		t.Error("classic got the new engine's crash reporting switch")
	}
	if got, _ := lastEnv(classic, "TEMP"); got != userTemp {
		t.Errorf("classic TEMP = %q, want %q", got, userTemp)
	}
	for _, p := range []string{local, tmp} {
		if fileOrDirExists(p) {
			t.Errorf("a classic env made %s", p)
		}
	}

	next := mustEmulatorEnv(t, m, engine.Next, 3, cache)
	for key, want := range map[string]string{"LOCALAPPDATA": local, "ANDROID_TMP": tmp, "TEMP": userTemp, "TMP": userTemp,
		"ANDROID_EMU_ENABLE_CRASH_REPORTING": "0"} {
		if got, ok := lastEnv(next, key); !ok || got != want {
			t.Errorf("next %s = %q (%v), want %q", key, got, ok, want)
		}
	}
	for _, p := range []string{local, tmp} {
		fi, err := os.Stat(p)
		if err != nil || !fi.IsDir() {
			t.Errorf("next env directory %s: %v", p, err)
		}
	}
	// the same root's instances share the pair.
	again := mustEmulatorEnv(t, m, engine.Next, 4, cache)
	for key, want := range map[string]string{"LOCALAPPDATA": local, "ANDROID_TMP": tmp} {
		if got, _ := lastEnv(again, key); got != want {
			t.Errorf("instance 4 %s = %q, want %q", key, got, want)
		}
	}
}

func TestNextPlayLaunchArgs(t *testing.T) {
	inst := &avd.Instance{Engine: engine.Next, Name: "mas_3", Config: avd.NewIni(), Dir: t.TempDir()}
	o := hostlaunch.ArgsOptions{GPUMode: "host", Sound: true}
	baseline, err := hostlaunch.NextArgs(inst.Name, 20030, 6144, o)
	if err != nil {
		t.Fatal(err)
	}
	inst.Config.Set("tag.id", "google_apis")
	inst.Config.Set("image.sysdir.1", "system-images/android-37.0/google_apis_playstore/x86_64/")
	for _, path := range []string{"", `C:\test folder\rd.img`} {
		o.NextRamdisk = path
		got, err := launchArgsFor(engine.Next, inst, 20030, 6144, o)
		want := slices.Insert(slices.Clone(baseline), 10, "-append", "sysctl.vm.dirty_expire_centisecs=200 sysctl.vm.dirty_writeback_centisecs=100")
		if path != "" {
			want = slices.Insert(want, 12, "-ramdisk", path)
		}
		if err != nil || !inst.NextPlay() || !slices.Equal(got, want) {
			t.Fatalf("Play: %q, want %q, %v", got, want, err)
		}
	}
	inst.Engine = engine.Classic
	if inst.NextPlay() {
		t.Fatal("classic took Play path")
	}
}

//go:build windows

package emu

import (
	"bytes"
	"modavd/internal/emu/hostlaunch"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/instsettings"
	"modavd/internal/logx"
	"modavd/internal/root"
)

func syncIOManager(t *testing.T) (*Manager, *avd.Instance) {
	t.Helper()
	dir := t.TempDir()
	r, err := root.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	instDir := filepath.Join(r.AvdHome(), "mas_3.avd")
	for _, d := range []string{filepath.Dir(r.EmulatorExe()), instDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg := filepath.Join(instDir, "config.ini")
	if err := os.WriteFile(cfg, []byte("hw.cpu.ncore=4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ini, err := avd.ReadIni(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Root: r, Log: logx.Nop(), ADB: adb.New(r, logx.Nop())}
	return m, &avd.Instance{Index: 3, Name: "mas_3", Dir: instDir, Config: ini}
}

func TestSyncIOQemuArgs(t *testing.T) {
	t.Setenv(hostlaunch.SyncIOEnv, "")
	m, inst := syncIOManager(t)
	rel, err := filepath.Rel(filepath.Dir(m.Root.EmulatorExe()), filepath.Join(inst.Dir, hostlaunch.CSTFileName))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-global", "virtio-blk-pci.ioeventfd=off", "-acpitable", "file=" + rel}
	if got := hostlaunch.SyncIOArgs(m.Root, m.Log, inst, envSettings(inst).SyncIO); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if b, err := os.ReadFile(filepath.Join(inst.Dir, hostlaunch.CSTFileName)); err != nil || !bytes.Equal(b, hostlaunch.CSTTable(4, hostlaunch.CSTLatencyUS)) {
		t.Errorf("table for the instance's 4 CPUs: %d bytes, err %v", len(b), err)
	}
	// they end up after the manager's other QEMU arguments
	args := hostlaunch.ClassicArgs("mas_3", 20030, 4096, hostlaunch.ArgsOptions{Headless: true}, hostlaunch.SyncIOArgs(m.Root, m.Log, inst, envSettings(inst).SyncIO)...)
	if n := len(masArgsHeadless); !reflect.DeepEqual(args[:n], masArgsHeadless) || !reflect.DeepEqual(args[n:], want) {
		t.Errorf("launch arguments: %q", args)
	}

	// no CPU count: the disk argument alone, no table
	os.Remove(filepath.Join(inst.Dir, hostlaunch.CSTFileName))
	for _, cfg := range []string{"", "hw.cpu.ncore=0\n", "hw.cpu.ncore=256\n", "hw.cpu.ncore=many\n"} {
		path := filepath.Join(inst.Dir, "config.ini")
		if err := os.WriteFile(path, []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		ini, err := avd.ReadIni(path)
		if err != nil {
			t.Fatal(err)
		}
		got := hostlaunch.SyncIOArgs(m.Root, m.Log, &avd.Instance{Index: 3, Name: "mas_3", Dir: inst.Dir, Config: ini}, envSettings(inst).SyncIO)
		if !reflect.DeepEqual(got, want[:2]) {
			t.Errorf("config %q: got %q", cfg, got)
		}
		if _, err := os.Stat(filepath.Join(inst.Dir, hostlaunch.CSTFileName)); err == nil {
			t.Errorf("config %q: a table was written", cfg)
		}
	}

	// the table cannot be written (the instance folder is gone): still the disk argument
	gone := &avd.Instance{Index: 3, Name: "mas_3", Dir: filepath.Join(m.Root.AvdHome(), "mas_8.avd"), Config: inst.Config}
	if got := hostlaunch.SyncIOArgs(m.Root, m.Log, gone, envSettings(gone).SyncIO); !reflect.DeepEqual(got, want[:2]) {
		t.Errorf("missing folder: got %q", got)
	}
}

func TestSyncIOOff(t *testing.T) {
	m, inst := syncIOManager(t)
	for _, v := range []string{"off", "OFF", " off ", "0", "no"} {
		t.Setenv(hostlaunch.SyncIOEnv, v)
		if got := hostlaunch.SyncIOArgs(m.Root, m.Log, inst, envSettings(inst).SyncIO); got != nil {
			t.Errorf("%s=%q: got %q", hostlaunch.SyncIOEnv, v, got)
		}
		if got := hostlaunch.ClassicArgs("mas_3", 20030, 4096, hostlaunch.ArgsOptions{Headless: true}, hostlaunch.SyncIOArgs(m.Root, m.Log, inst, envSettings(inst).SyncIO)...); !reflect.DeepEqual(got, masArgsHeadless) {
			t.Errorf("%s=%q: launch arguments %q", hostlaunch.SyncIOEnv, v, got)
		}
	}
	if _, err := os.Stat(filepath.Join(inst.Dir, hostlaunch.CSTFileName)); err == nil {
		t.Error("switched off, yet a table was written")
	}
	// anything else is not off
	for _, v := range []string{"1", "yes", "on", "enable"} {
		t.Setenv(hostlaunch.SyncIOEnv, v)
		if got := hostlaunch.SyncIOArgs(m.Root, m.Log, inst, envSettings(inst).SyncIO); len(got) != 4 {
			t.Errorf("%s=%q: got %q", hostlaunch.SyncIOEnv, v, got)
		}
	}

	// sync_io = false in the instance's modavd.toml (ModAVD/ModAVD#491): off as well, unless the variable is set
	if err := os.WriteFile(instsettings.Path(inst.Dir), []byte("[emulator]\nsync_io = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(hostlaunch.SyncIOEnv, "")
	if got := hostlaunch.SyncIOArgs(m.Root, m.Log, inst, envSettings(inst).SyncIO); got != nil {
		t.Errorf("sync_io = false: got %q", got)
	}
	t.Setenv(hostlaunch.SyncIOEnv, "on")
	if got := hostlaunch.SyncIOArgs(m.Root, m.Log, inst, envSettings(inst).SyncIO); len(got) != 4 {
		t.Errorf("sync_io = false, %s=on: got %q", hostlaunch.SyncIOEnv, got)
	}
}

// envSettings is inst's modavd.toml under this process's environment, as a start reads it.
func envSettings(inst *avd.Instance) instsettings.Settings {
	s, _ := instsettings.Load(inst.Dir, os.Getenv)
	return s
}

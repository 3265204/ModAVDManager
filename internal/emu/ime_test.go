//go:build windows

package emu

import (
	"os"
	"path/filepath"
	"testing"

	"modavd/internal/emu/guestime"
	"modavd/internal/logx"
	"modavd/internal/root"
	"modavd/internal/testutil"
)

const (
	gboard   = "com.google.android.inputmethod.latin/com.android.inputmethod.latin.LatinIME"
	aospIME  = "com.android.inputmethod.latin/.LatinIME"
	sogouIME = "com.sohu.inputmethod.sogou/.SogouIME"
)

// TestSetupHostImeSkips: the quiet and the warned skips before the guest is touched (no adb here at all).
func TestSetupHostImeSkips(t *testing.T) {
	dir := testutil.TempDir(t)
	r, err := root.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	props := filepath.Join(dir, "sdk", "emulator", "source.properties")
	writeBuild := func(id string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(props), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(props, []byte("Pkg.Revision=37.2.10\nPkg.BuildId="+id+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var lines []logLine
	m := &Manager{Root: r, Log: logx.New(func(level logx.Level, msg string) { lines = append(lines, logLine{level, msg}) })}

	// no APK in the package: nothing, not even a debug line
	writeBuild("mas-35")
	if m.setupHostIme(t.Context(), 0, true, "", nil) || len(lines) != 0 {
		t.Errorf("no APK: %v", lines)
	}

	if err := os.MkdirAll(filepath.Dir(r.ImeAPK()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.ImeAPK(), []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	// an emulator without the channel: debug only
	writeBuild("mas-34")
	lines = nil
	if m.setupHostIme(t.Context(), 0, false, "", nil) || len(lines) != 1 || lines[0].level != logx.Debug ||
		lines[0].msg != "实例 0 宿主输入法跳过: 内测包 0.34.0 低于 0.35.0" {
		t.Errorf("old emulator: %v", lines)
	}
	// channel known (build): an unreadable APK is a warning
	writeBuild("mas-35")
	lines = nil
	if m.setupHostIme(t.Context(), 0, false, "", nil) || len(lines) != 1 || lines[0].level != logx.Warn ||
		lines[0].msg != "实例 0 宿主输入法没装: 读不出 "+r.ImeAPK()+" 的包名和版本号" {
		t.Errorf("bad APK: %v", lines)
	}
}

func TestClassicHostImeAcceptsPreSocketAPK(t *testing.T) {
	r, _ := portPlanRoot(t)
	m := New(r, nil)
	writeMinimalAPK(t, r.ImeAPK(), hostImePackage, 4900)
	logPath := filepath.Join(r.Dir, "classic.log")
	writeTestFile(t, logPath, hostImeChannelLine)
	f := &nextBootFake{ime: hostImeProbe{Default: gboard}}
	m.ADB.Exec = f.exec
	if !m.setupHostIme(t.Context(), 6, true, logPath, nil) || f.countExact("install -r "+r.ImeAPK()) != 1 {
		t.Fatalf("classic IME setup: %q", f.cmds)
	}
}

func TestHostImeChannel(t *testing.T) {
	dir := testutil.TempDir(t)
	r, err := root.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Root: r, Log: logx.Nop()}
	logWith := filepath.Join(dir, "with.log")
	logWithout := filepath.Join(dir, "without.log")
	os.WriteFile(logWith, []byte("INFO    | "+hostImeChannelLine+"\n"), 0o644)
	os.WriteFile(logWithout, []byte("INFO    | boot completed\n"), 0o644)
	props := filepath.Join(dir, "sdk", "emulator", "source.properties")
	os.MkdirAll(filepath.Dir(props), 0o755)

	cases := []struct {
		build    string // "" = no source.properties
		launched bool
		log      string
		ok       bool
	}{
		{"mas-35", false, "", true},
		{"mas-36", true, logWithout, true},
		{"mas-34", false, logWith, false}, // adopted: the log is not ours to judge
		{"mas-34", true, logWith, true},   // a dev SDK whose build id lags behind
		{"mas-34", true, logWithout, false},
		{"0.42.0", false, "", true}, // the version form, from 0.42 on
		{"0.35.0", false, "", true},
		{"0.34.9", false, "", false},
		{"", true, logWith, true},
		{"", false, "", false},
	}
	for _, c := range cases {
		os.Remove(props)
		if c.build != "" {
			os.WriteFile(props, []byte("Pkg.BuildId="+c.build+"\n"), 0o644)
		}
		ok, why := m.hostImeChannel(c.launched, c.log)
		if ok != c.ok || (ok && why != "") || (!ok && why == "") {
			t.Errorf("build %q launched %v log %s: %v %q", c.build, c.launched, filepath.Base(c.log), ok, why)
		}
	}
}

type hostImeProbe = guestime.Probe

const (
	hostImePackage        = guestime.Package
	hostImeID             = guestime.ID
	hostImeMarker         = guestime.Marker
	hostImeProbeScript    = guestime.ProbeCommand
	hostImeReadDefault    = guestime.ReadDefaultCommand
	hostImeWaitScript     = guestime.WaitCommand
	nextHostImeMinVersion = guestime.NextMinVersion
)

type logLine struct {
	level logx.Level
	msg   string
}

func recordingManager() (*Manager, *[]logLine) {
	var lines []logLine
	m := &Manager{Log: logx.New(func(level logx.Level, msg string) { lines = append(lines, logLine{level, msg}) })}
	return m, &lines
}

func TestFileSHA256(t *testing.T) {
	f := filepath.Join(testutil.TempDir(t), "x.apk")
	if err := os.WriteFile(f, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := fileSHA256(f), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"; got != want {
		t.Errorf("fileSHA256 = %s, want %s", got, want)
	}
	if got := fileSHA256(f + ".missing"); got != "" {
		t.Errorf("missing file: %q", got)
	}
}

func TestInstallSourcesScriptUnchanged(t *testing.T) {
	if c := ([2]string{allowInstallSourcesScript, `set -o pipefail; list=$(dumpsys package packages 2>/dev/null | awk '/^  Package \[/ { n++; p = substr($2, 2, length($2) - 2) } /android.permission.REQUEST_INSTALL_PACKAGES/ { if (p != "" && p != "android") print p } END { if (n == 0) exit 3 }' | sort -u) || { echo "dumpsys package failed"; exit 2; }; fail=0; changed=0; for p in $list; do m=$(appops get "$p" REQUEST_INSTALL_PACKAGES 2>&1) || { echo "failed: $p"; fail=1; continue; }; case "$m" in *"REQUEST_INSTALL_PACKAGES: default"*) ;; *"REQUEST_INSTALL_PACKAGES: "*) continue ;; esac; if appops set "$p" REQUEST_INSTALL_PACKAGES allow; then echo "$p"; changed=1; else echo "failed: $p"; fail=1; fi; done; if [ $changed = 1 ] && ! appops write-settings >/dev/null 2>&1; then echo "write-settings failed"; fail=1; fi; exit $fail`}); c[0] != c[1] {
		t.Fatal("first-boot script changed")
	}
}

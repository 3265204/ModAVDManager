package emu

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"modavd/internal/adb"
	"modavd/internal/apk"
	"modavd/internal/emu/guestime"
	"modavd/internal/root"
)

const hostImeChannelLine = "modavd_ime: host input method pipe service registered"

var hostImeMinBuild = root.EmuBuild{Minor: 35}

// fileSHA256 is the lower-case hex SHA-256 of a file, "" when it cannot be read.
func fileSHA256(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// hostImeChannel verifies the modavd_ime channel. Windows accepts the 0.35.0+
// build contract or the current boot's registration log. Other hosts require
// that registration in the verified current emulator boot's log. why says what
// is missing.
func (m *Manager) hostImeChannel(launched bool, logPath string) (ok bool, why string) {
	build, known := m.Root.EmulatorBuild()
	// The build-number contract describes the Windows core. Other hosts need
	// the registration message from the boot being configured.
	if root.CurrentPlatform().Windows() && build.AtLeast(hostImeMinBuild) {
		return true, ""
	}
	if launched && fileContains(logPath, hostImeChannelLine) {
		return true, ""
	}
	if !root.CurrentPlatform().Windows() {
		return false, "当前开机日志没有 modavd_ime 通道注册记录"
	}
	if known {
		return false, fmt.Sprintf("内测包 %s 低于 %s", build.VersionText(), hostImeMinBuild.VersionText())
	}
	return false, fmt.Sprintf("读不到内测包编号（要 %s 起），模拟器日志里也没有 modavd_ime 通道", hostImeMinBuild.VersionText())
}

// guestIO is how the IME step reaches the guest: `adb shell <command>` and other adb commands of one instance. The
// real one goes through Manager; tests use a fake guest.
type guestIO struct {
	shell func(command string, timeout time.Duration) adb.Result
	adb   func(timeout time.Duration, args ...string) adb.Result
}

func (m *Manager) guestIO(ctx context.Context, i int) guestIO {
	return guestIO{
		shell: func(command string, timeout time.Duration) adb.Result { return m.shell(ctx, i, command, timeout) },
		adb: func(timeout time.Duration, args ...string) adb.Result {
			return m.ADB.Run(ctx, adb.RunOptions{Serial: m.Root.Ports().Serial(i), Timeout: timeout, Reregister: true},
				args...)
		},
	}
}

// setupHostIme installs the host IME when missing, upgrades it when older, installs it again when the version is the
// same but the bytes differ, enables it and makes it the default by the rules (planHostIme), every boot (user 10-28:
// typing in the window should just work). Skipped quietly when the package has no APK or the emulator has no
// modavd_ime channel. Returns whether the default is the host IME at the end of the step (AUTO-MAS _setup_host_ime).
func (m *Manager) setupHostIme(ctx context.Context, i int, launched bool, logPath string, prog *progressor) bool {
	apkPath := m.Root.ImeAPK()
	if !regularFile(apkPath) {
		return false
	}
	if ok, why := m.hostImeChannel(launched, logPath); !ok {
		m.Log.Debugf("实例 %d 宿主输入法跳过: %s", i, why)
		return false
	}
	return m.setupHostImeAPK(ctx, i, apkPath, 0, prog)
}

// The new engine's socket belongs to the APK. Neither the classic emulator build
// nor a connected window is needed, including on a headless boot or a take-over.
func (m *Manager) setupNextHostIme(ctx context.Context, i int, prog *progressor) bool {
	apkPath := m.Root.ImeAPK()
	if !regularFile(apkPath) {
		return false
	}
	return m.setupHostImeAPK(ctx, i, apkPath, guestime.NextMinVersion, prog)
}

func (m *Manager) setupHostImeAPK(ctx context.Context, i int, apkPath string, minVersion int64, prog *progressor) bool {
	man, err := apk.ReadManifest(apkPath)
	if err != nil || man == nil || man.Package != guestime.Package || man.VersionCode == 0 {
		m.Log.Warnf("实例 %d 宿主输入法没装: 读不出 %s 的包名和版本号", i, apkPath)
		return false
	}
	if minVersion > 0 && man.VersionCode < minVersion {
		m.Log.Infof("实例 %d 宿主输入法跳过：APK 版本号 %d 过低，新引擎的套接字通道需要 %d 或更高版本", i, man.VersionCode, minVersion)
		return false
	}
	prog.emit("ime", fmt.Sprintf("实例 %d 宿主输入法", i), progressIme)
	// hashed once per boot (about 20 KB); "" (unreadable) makes the same versionCode count as up to date
	g := m.guestIO(ctx, i)
	return guestime.Run(m.Log, i, apkPath, man.VersionCode, minVersion, fileSHA256(apkPath), guestime.IO{Shell: g.shell, ADB: g.adb}, prog.needReady)
}

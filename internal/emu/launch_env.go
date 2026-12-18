package emu

import (
	"encoding/json"
	"fmt"

	"modavd/internal/emu/hostlaunch"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/keymap"
	"modavd/internal/root"
	"modavd/internal/theme"
)

// emulatorEnv is the private adb environment plus the emulator-only variables (AUTO-MAS launch_emulator):
//   - the host GPU driver's shader cache in <root>\shader-cache, apart from the user's other programs, so it can be
//     wiped by us (launcher -ShaderCache);
//   - ANDROID_EMU_VK_HIDE_REBAR=1: the host's "device local + host visible" memory type (NVIDIA ReBAR) is reported to
//     the guest as device local only. Endfield waited for write-combine drains on every vertex write there (title
//     screen 14.6 -> 60 fps); games that never touch that memory are unaffected, emulators before mas-27 ignore it.
//
// Darwin keeps unified memory host-visible and does not inject the NVIDIA cache
// settings. The backend keeps the last environment entry for each name, using
// the platform's case rules, so these override inherited values.
//
// extra is the launch's own (launchPlan.env, regionalLaunch). KeepGuestTimeZoneEnv is never inherited: only
// regionalLaunch decides it, so a boot that has to set the time zone does not get it from modavd's own environment.
//
// The new engine also gets its per-root LOCALAPPDATA and ANDROID_TMP (see the branch below); the classic engine gets
// neither, so its environment is exactly what it was.
func (m *Manager) emulatorEnv(k engine.Kind, i int, shaderCache string, extra ...string) ([]string, error) {
	env := slices.DeleteFunc(m.ADB.Env(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return strings.EqualFold(key, KeepGuestTimeZoneEnv) || strings.HasPrefix(strings.ToUpper(key), "MODAVD_KEYMAP_")
	})
	env = append(env, hostlaunch.GPUEnv(shaderCache)...)
	// Both the GUI and CLI handle the callback, even when --root points at
	// another installation which has an older CLI or no CLI of its own.
	exe, _ := os.Executable()
	// The title bar's theme is the manager's saved one, the same whoever starts the instance (the manager, the CLI,
	// AUTO-MAS through the CLI); it is read when the emulator starts (ModAVD/ModAVD#386).
	env = append(env, "MODAVD_CLI="+exe,
		root.EnvRoot+"="+m.Root.Dir, "MODAVD_INSTANCE_INDEX="+strconv.Itoa(i), theme.Env())
	if k != engine.Next {
		// The classic engine's environment is unchanged.
		return append(env, extra...), nil
	}
	// The new engine wipes the shared discovery directory of other instances when
	// it exits, so each root gets its own LOCALAPPDATA; its launcher also checks
	// that ANDROID_TMP belongs to the current user. TEMP and TMP stay as they are.
	local, tmp := nextEngineEnvDirs(m.Root)
	for _, dir := range []string{local, tmp} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, errs.Wrap(errs.Internal, err, fmt.Sprintf("建新引擎的进程目录 %s 失败: %v", dir, err))
		}
	}
	env = append(env, extra...)
	// The new engine starts crashpad_handler.exe at every launch; crash reporting is off (as in the manual
	// on-machine tests). The classic engine's environment is unchanged.
	// LOGNAME and HOSTNAME: the engine appends " <user>@<host>" to the adb public key it writes into the guest's
	// bootconfig, taking the first set of LOGNAME/USER/USERNAME and HOSTNAME/COMPUTERNAME. A user or computer name
	// that is not ASCII is a non-printable byte to the kernel's bootconfig parser: the whole bootconfig is dropped,
	// first-stage init finds no fstab and the kernel panics a second into boot (WHPX "Unexpected VP exit code 4",
	// seen on a user's machine 12-15). The two Windows does not set themselves come first in the engine's lookup;
	// the comment is only a label, adb authorizes by the key.
	return append(env, "LOCALAPPDATA="+local, "ANDROID_TMP="+tmp, "ANDROID_EMU_ENABLE_CRASH_REPORTING=0",
		"LOGNAME="+nextKeyLabel, "HOSTNAME="+nextKeyLabel), nil
}

// nextKeyLabel is the ASCII user and host name the new engine puts after the adb public key (see emulatorEnv).
const nextKeyLabel = "modavd"

// nextEngineEnvDirs are the per-root process directories of the new engine
// (ENGINE-DESIGN §2.6, names for the maintainer to confirm): LOCALAPPDATA is
// private to the root, ANDROID_TMP is a directory the current user owns. All
// new-engine instances of one root share them.
func nextEngineEnvDirs(r *root.Root) (localAppData, androidTmp string) {
	spec, _ := engine.For(engine.Next)
	return filepath.Join(r.Dir, spec.LocalAppDataRel), filepath.Join(r.Dir, spec.AndroidTmpRel)
}

func keymapLaunchEnv(r *root.Root, index int, attach bool) []string {
	if !attach || !root.CurrentPlatform().Windows() {
		return nil
	}
	// Both Manager and CLI can handle the editor callback. Use the binary
	// that launched this window so --root can point at an older package.
	exe, _ := os.Executable()
	document := keymap.Path(r, index)
	// Bind the writable instance to its document. A standalone launch can
	// override any of the individual variables inherited from a managed window.
	owner, _ := json.Marshal(struct {
		Root     string `json:"root"`
		Instance int    `json:"instance"`
		Document string `json:"document"`
	}{r.Dir, index, document})
	return []string{
		"MODAVD_KEYMAP_DOCUMENT=" + document,
		"MODAVD_KEYMAP_MANAGER_PROTOCOL=1",
		"MODAVD_KEYMAP_CAPABILITY_REPORT=" + document + ".capabilities.json",
		"MODAVD_KEYMAP_MANAGED_CONTEXT=" + string(owner),
		"MODAVD_KEYMAP_CLI=" + exe,
		"MODAVD_KEYMAP_INSTANCE=" + strconv.Itoa(index),
		"MODAVD_KEYMAP_ROOT=" + r.Dir,
	}
}

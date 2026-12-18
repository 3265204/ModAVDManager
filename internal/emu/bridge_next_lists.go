package emu

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/errs"
	"modavd/internal/instsettings"
)

const (
	nextBridgeBootPrefix  = "androidboot.modavd.bridge."
	defaultNextBridgeGame = "com.hypergryph.arknights"
	// A manager budget, not the mutable Android property limit. Leave room
	// for the other bootconfig entries and for the Windows command line.
	nextBridgeListBytes = 1024
)

type nextBridgeLists [3]string

var nextListNames = [...]string{"games", "nosigsegv", "chain"}

// Both the cold boot and a live replacement carry all three lists, never deltas. The launcher
// quotes each value in bootconfig without escaping it. Only validated package
// names, commas and the explicit empty sentinel (as in the environment) can
// cross this boundary. Auto uses the independently curated Next game; the two
// optimization lists remain empty by default and never inherit Classic defaults.
func encodeNextBridgeLists(s *instsettings.Settings) (nextBridgeLists, error) {
	var lists nextBridgeLists
	for i, list := range []struct {
		key      string
		packages []string
	}{
		{instsettings.KeyBridgeGames, s.BridgeGames},
		{instsettings.KeyNDKFastSigsegv, s.NDKFastSigsegv},
		{instsettings.KeyNDKDirectChain, s.NDKDirectChain},
	} {
		value := "0"
		if s.Source(list.key) == instsettings.Auto {
			list.packages = nil
			if list.key == instsettings.KeyBridgeGames && !s.Unreadable() && !s.Invalid(list.key) {
				list.packages = []string{defaultNextBridgeGame}
			}
		}
		if len(list.packages) != 0 {
			size := len(list.packages) - 1 // commas
			for _, name := range list.packages {
				if !instsettings.ValidPackage(name) {
					return nextBridgeLists{}, errs.Newf(errs.InvalidArgument, "执行桥开机名单 %s 里有无效的包名", list.key)
				}
				size += len(name)
				if size > nextBridgeListBytes {
					return nextBridgeLists{}, errs.Newf(errs.InvalidArgument, "执行桥开机名单 %s 超过 %d 字节，请缩短名单", list.key, nextBridgeListBytes)
				}
			}
			value = strings.Join(list.packages, ",")
		}
		lists[i] = value
	}
	return lists, nil
}

func nextBridgeBootArgs(s *instsettings.Settings) ([]string, error) {
	lists, err := encodeNextBridgeLists(s)
	if err != nil {
		return nil, err
	}
	var args []string
	for i, value := range lists {
		args = append(args, "-append-userspace-opt", nextBridgeBootPrefix+nextListNames[i]+"="+value)
	}
	return args, nil
}

// addNextBridgeBootArgs uses Start's decision (capability, instance setting
// and NoBridge) and this boot's resolved settings. Do this after the manager
// has logged its plan, so its log never includes the user's package lists.
// Only the Play KernelSU ramdisk can consume them. Launcher options belong
// before any -qemu passthrough, not among the device arguments.
func (p *launchPlan) addNextBridgeBootArgs(inst *avd.Instance, wanted bool, s *instsettings.Settings) error {
	if !wanted || !inst.NextPlay() || s.NextKernelSU == "off" {
		return nil
	}
	at := slices.Index(p.args, "-qemu")
	if at < 0 {
		at = len(p.args)
	}
	if !slices.Contains(p.args[:at], "-ramdisk") {
		return nil
	}
	args, err := nextBridgeBootArgs(s)
	if err != nil {
		return err
	}
	p.args = slices.Insert(p.args, at, args...)
	return nil
}

const (
	nextLivePrefix = "debug.modavd.bridge"
	nextChunkBytes = 90 // leave room for NUL even on short mutable properties
)

// Only a deliberate adoption of an already running Next Play instance. The
// start lock serializes writers; a watch, a cold launch or a disabled feature
// must not send an extra guest command. The current boot ID is checked again
// before publishing, so a restarted guest keeps its own baseline.
func (m *Manager) setupNextBridgeLists(ctx context.Context, inst *avd.Instance, s *instsettings.Settings, mode bootSetup, opt StartOptions, bootID string) {
	if !inst.NextPlay() || s.NextKernelSU == "off" ||
		!opt.nextBridgeWanted || opt.NoBridge || opt.watchQemu != nil {
		return
	}
	if mode == setupLaunched {
		if opt.nextBridgeAction == "" {
			switch m.nextBridgeFallback(ctx, inst.Index, bootID, false) {
			case nextBridgeTrialMarked:
				if err := m.setNextBridge(ctx, inst.Index, nextBridgeID(), nextBridgeRecovery); err != nil {
					m.Log.Warnf("实例 %d 无法记录执行桥待恢复状态：%v", inst.Index, err)
				}
				m.Log.Warnf("实例 %d 本次未加载执行桥，请正常关机后停用执行桥或重新安装", inst.Index)
			case nextBridgeTrialUnmarked:
				// Without a trial marker, a transient failure can heal on the next boot.
				m.Log.Warnf("实例 %d 本次未加载执行桥，未更改设置；下次冷启动会重试", inst.Index)
			}
		}
		return
	}
	ok := syncNextLists(s, bootID, func(script string) adb.Result {
		return m.shell(ctx, inst.Index, script, 0)
	})
	if !ok && m.nextBridgeFallback(ctx, inst.Index, bootID, false) != nextBridgeTrialMarked {
		// Shell errors can contain the user's package names. A lost final
		// acknowledgement is not proof of either success or rollback.
		m.Log.Warnf("实例 %d 的执行桥名单未确认，请检查配置和桥版本后再运行 start", inst.Index)
	}
}

// Probe only the pinned reader pair and a complete boot request. Properties
// use the existing r08 debug_prop label, never su, resetprop or persist.*.
func nextListsProbe() string {
	files := nextBridgeProfile().Files
	return `set -e
[ "$(getenforce)" = Enforcing ]
[ "$(getprop sys.boot_completed)" = 1 ]
[ "$(getprop ro.dalvik.vm.native.bridge)" = libmodavd_bridge.so ]
[ "$(getprop -Z debug.modavd.bridge.current)" = u:object_r:debug_prop:s0 ]
check() {
  digest=$(sha256sum "/system/lib64/$1")
  [ "${digest%% *}" = "$2" ]
}
check ` + files[0].Name + " " + files[0].SHA256 + `
check ` + files[1].Name + " " + files[1].SHA256 + `
cat /proc/sys/kernel/random/boot_id
getprop ro.boot.modavd.bridge.games
getprop ro.boot.modavd.bridge.nosigsegv
getprop ro.boot.modavd.bridge.chain
getprop debug.modavd.bridge.current
echo ok`
}

func validNextCSV(value string) bool {
	if value == "0" {
		return true
	}
	if len(value) == 0 || len(value) > nextBridgeListBytes {
		return false
	}
	for name := range strings.SplitSeq(value, ",") {
		if !instsettings.ValidPackage(name) {
			return false
		}
	}
	return true
}

// Both readers and writers use a fixed, canonical 27-byte marker. FNV-1a
// covers each complete list including the NUL separator. This is a consistency
// check, not authentication: only the guest property service authorizes writes.
func (lists nextBridgeLists) marker(bank byte) string {
	h := fnv.New64a()
	for _, value := range lists {
		h.Write([]byte(value))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("1%c%03x%03x%03x%016x", bank, len(lists[0]), len(lists[1]), len(lists[2]), h.Sum64())
}

func validNextMarker(s string) bool {
	if len(s) != 27 || s[0] != '1' || (s[1] != 'a' && s[1] != 'b') ||
		strings.Trim(s[2:], "0123456789abcdef") != "" {
		return false
	}
	for i := 2; i < 11; i += 3 {
		n, err := strconv.ParseUint(s[i:i+3], 16, 16)
		if err != nil || n == 0 || n > nextBridgeListBytes {
			return false
		}
	}
	return true
}

// Every interpolated word is either constant, a UUID, a validated commit
// marker or a fragment of a validated package CSV (letters, digits, _ . ,).
// Nothing read from a guest is ever evaluated. Each list is split on the host,
// so the guest needs neither byte-counting tools nor a per-package property.
func (lists nextBridgeLists) script(bootID, old string) string {
	bank := byte('a')
	if old != "" && old[1] == 'a' {
		bank = 'b'
	}
	verifyOnly := old != "" && lists.marker(old[1]) == old
	if verifyOnly {
		bank = old[1]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "p=%s\nid=%s\nold='%s'\n", nextLivePrefix, bootID, old)
	b.WriteString(`guard() {
  v=$(getprop "$p.current") && [ "$v" = "$old" ] &&
  boot=$(cat /proc/sys/kernel/random/boot_id) && [ "$boot" = "$id" ] &&
  [ "$(getprop ro.dalvik.vm.native.bridge)" = libmodavd_bridge.so ] &&
  [ "$(getprop -Z "$p.current")" = u:object_r:debug_prop:s0 ] &&
  [ "$(getenforce)" = Enforcing ] || exit 1
}
put() {
`)
	if !verifyOnly {
		b.WriteString("  setprop \"$1\" \"$2\" || exit 1\n")
	}
	b.WriteString(`  got=$(getprop "$1") && [ "$got" = "$2" ] || exit 1
}
stage() {
  key=$1; shift; i=0
  for part do
    put "$key.$i" "$part"
    i=$((i+1))
  done
}
guard
`)
	for i, value := range lists {
		fmt.Fprintf(&b, "stage $p.%c.%s", bank, nextListNames[i])
		for len(value) > 0 {
			n := min(len(value), nextChunkBytes)
			b.WriteByte(' ')
			b.WriteString(value[:n])
			value = value[n:]
		}
		b.WriteByte('\n')
	}
	b.WriteString("guard\n")
	if !verifyOnly {
		fmt.Fprintf(&b, "put $p.current %s\n", lists.marker(bank))
	}
	b.WriteString("echo ok")
	return b.String()
}

func syncNextLists(settings *instsettings.Settings, bootID string, run func(string) adb.Result) bool {
	want, err := encodeNextBridgeLists(settings)
	if err != nil || !isUUID(bootID) {
		return false
	}
	r := run(nextListsProbe())
	lines := strings.Split(strings.ReplaceAll(r.Out, "\r\n", "\n"), "\n")
	if r.Code != 0 || len(lines) != 6 || lines[0] != bootID || lines[5] != "ok" {
		return false
	}
	boot := nextBridgeLists(lines[1:4])
	for _, list := range boot {
		if !validNextCSV(list) {
			return false
		}
	}
	old := lines[4]
	if old != "" && !validNextMarker(old) {
		return false
	}
	if old == "" && boot == want {
		return true
	}
	script := want.script(bootID, old)
	if len(script) > 4000 { // keep even the largest shell service request under 4 KiB
		return false
	}
	r = run(script)
	return r.Code == 0 && r.Out == "ok"
}

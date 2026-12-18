package emu

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/emu/hostsched"
	"modavd/internal/host"
	"modavd/internal/instsettings"
	"modavd/internal/root"
)

// hostSchedulingReadback reports the state Windows left on qemu after the tuning calls. It is diagnostic only and
// deliberately tolerates a process disappearing or an older Windows lacking one of the read APIs.
func hostSchedulingReadback(p host.Process) string {
	var parts []string
	if class, err := host.GetPriorityClass(p); err != nil {
		parts = append(parts, fmt.Sprintf("实际优先级读不到（%v）", err))
	} else {
		parts = append(parts, fmt.Sprintf("实际优先级 %s（0x%x）", priorityClassText(class), class))
	}
	if mask, err := host.GetAffinity(p); err != nil {
		parts = append(parts, fmt.Sprintf("实际亲和性掩码读不到（%v）", err))
	} else {
		parts = append(parts, fmt.Sprintf("实际亲和性掩码 0x%x", mask))
	}
	if controlled, throttled, err := host.ExecutionThrottling(p); err != nil {
		parts = append(parts, fmt.Sprintf("实际进程节流状态读不到（%v）", err))
	} else {
		parts = append(parts, fmt.Sprintf("实际进程节流 controlled=%t、throttled=%t", controlled, throttled))
	}
	return strings.Join(parts, "，")
}

func priorityClassText(class uint32) string {
	switch class {
	case 0x40:
		return "低"
	case 0x4000:
		return "低于正常"
	case 0x20:
		return "正常"
	case 0x8000:
		return "高于正常"
	case 0x80:
		return "高"
	case 0x100:
		return "实时"
	default:
		return "未知"
	}
}

// affinityLockWait is how long tuneHostScheduling waits for the lock around read-choose-pin.
const affinityLockWait = 10 * time.Second

// affinityLockPath is that lock, %LOCALAPPDATA%\ModAVD\affinity.lock: instances booting at the same time (one modavd
// process each, or several roots) must not all read the same load and pick the same group. The same for every process
// of the user, elevated or not; other users' processes are not excluded.
func affinityLockPath() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Local")
	}
	return filepath.Join(base, "ModAVD", "affinity.lock")
}

// tuneHostScheduling raises the instance's qemu p to above normal priority and, on X3D parts, pins it to one of the L3
// groups (09-28 on a 7950X3D, Honkai: qemu CPU -20%, the game's main thread CPU per frame -25%; the high-clock CCD was
// no better than default). Only pinned when the L3 sizes differ; otherwise Windows decides. Which group: see hostsched.PlanAffinity
// (ModAVD#34: pinning every instance to the big group left the other CCD idle). Only p is changed; every other qemu
// on the host, production's included, is only read. Returns the note for the log and the plan (its Spare sizes the
// busy loops of setupIdlepoll). settings says whether qemu's power throttling is turned off (qos_boost).
func (m *Manager) tuneHostScheduling(p host.Process, cores int, settings instsettings.Settings) (string, hostsched.Plan) {
	if !root.CurrentPlatform().Windows() {
		plan := hostsched.PlanAffinity(nil, hostsched.CPUCount(nil), m.otherQemus(p, cores), cores)
		return "使用系统默认调度", plan
	}
	var notes []string
	if err := host.SetAboveNormalPriority(p); err != nil {
		notes = append(notes, fmt.Sprintf("设优先级失败（%v）", err))
	} else {
		notes = append(notes, "优先级高于正常")
	}
	notes = append(notes, hostsched.QoSBoostNote(settings.QoSBoost, settings.Origin(instsettings.KeyQoSBoost),
		func() error { return host.DisableExecutionThrottling(p) }))
	groups := host.L3Groups()
	if hostsched.HasHeterogeneousL3(groups) {
		lock, ok, err := host.Lock(affinityLockPath(), affinityLockWait)
		if err != nil || !ok {
			notes = append(notes, "拿不到绑核锁，不绑核")
			plan := hostsched.PlanAffinity(nil, hostsched.CPUCount(groups), m.otherQemus(p, cores), cores)
			return strings.Join(notes, "，"), plan
		}
		defer lock.Unlock()
	}
	plan := hostsched.PlanAffinity(groups, hostsched.CPUCount(groups), m.otherQemus(p, cores), cores)
	if !hostsched.HasHeterogeneousL3(groups) {
		return strings.Join(notes, "，"), plan
	}
	if plan.Unread > 0 {
		notes = append(notes, fmt.Sprintf("%d 个 qemu 读不到绑核，按绑在大 L3 算", plan.Unread))
	}
	if plan.Group < 0 {
		notes = append(notes, fmt.Sprintf("各组 L3 空余核数 %v 都不够 %d 个 vCPU，不绑核", plan.Free, cores))
	} else if err := host.SetAffinity(p, plan.Mask); err != nil {
		notes = append(notes, fmt.Sprintf("绑核失败（%v）", err))
	} else {
		notes = append(notes, fmt.Sprintf("绑定 L3 %d MB 的核心 %s（各组空余核数 %v，本实例 %d 个 vCPU）",
			groups[plan.Group].Size>>20, hostsched.FormatMask(plan.Mask), plan.Free, cores))
	}
	return strings.Join(notes, "，"), plan
}

// otherQemus reads (never changes) every qemu process on the host except self: this root's, another root's,
// production's. vCPUs: hw.cpu.ncore of this root's instance it runs, else "-cores N" on its command line, else cores
// (the vCPU count is in the AVD config, not on a modavd or AUTO-MAS command line).
func (m *Manager) otherQemus(self host.Process, cores int) []hostsched.OtherQemu {
	procs, err := host.ListProcesses()
	if err != nil {
		return nil
	}
	var insts []*avd.Instance
	var plan root.PortPlan
	if m.Root != nil {
		insts, _ = avd.List(m.Root)
		plan = m.Root.Ports()
	}
	var out []hostsched.OtherQemu
	for _, q := range procs {
		if q.PID == self.PID || !isQemuName(q.Name) {
			continue
		}
		o := hostsched.OtherQemu{Cores: cores}
		if mask, err := host.GetAffinity(q); err == nil {
			o.Mask = mask
		}
		if cmdline, err := q.CommandLine(); err == nil {
			o.Cores = m.qemuCores(q, cmdline, insts, plan, cores)
		}
		out = append(out, o)
	}
	return out
}

// qemuCores is the vCPU count of qemu q (see otherQemus); insts are this root's instances, plan its port plan.
func (m *Manager) qemuCores(q host.Process, cmdline []string, insts []*avd.Instance, plan root.PortPlan, def int) int {
	for _, in := range insts {
		if cmdlineMatches(cmdline, root.AvdName(in.Index), plan.Console(in.Index)) &&
			adb.QemuBelongsTo(m.Root, q, in.Index) {
			if n, ok := in.CPU(); ok && n > 0 {
				return n
			}
			break
		}
	}
	for k := 0; k+1 < len(cmdline); k++ {
		if cmdline[k] == "-cores" {
			if n, err := strconv.Atoi(cmdline[k+1]); err == nil && n > 0 {
				return n
			}
		}
	}
	return def
}

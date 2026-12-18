package emu

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/root"
)

// otherRootInstance is the process listening on one of instance i's ports in plan (console, adb, gRPC) when it is the
// same-numbered instance of another root on the same ports: a qemu-system* whose command line has "-avd mas_<i>" and
// "-ports <console>,..." (cmdlineMatches) that adb.QemuBelongsTo does not give to m.Root. where names that instance:
// the avd.dir of its emulator runtime file (in adb.EmulatorDiscoveryDir, where qemu writes it and adb.QemuBelongsTo
// reads it), else its executable. found=false also when the listener table or a process cannot be read: the port
// check after the host checks still reports busy ports.
func (m *Manager) otherRootInstance(plan root.PortPlan, i int) (p host.Process, where string, found bool) {
	console := plan.Console(i)
	ls, err := host.Listeners()
	if err != nil {
		return host.Process{}, "", false
	}
	seen := map[uint32]bool{}
	for _, l := range ls {
		if l.Port < console || l.Port > console+2 || l.PID == 0 || seen[l.PID] {
			continue
		}
		seen[l.PID] = true
		q, ok := host.FindProcess(l.PID)
		if !ok {
			continue
		}
		cmdline, err := q.CommandLine()
		if err != nil {
			continue
		}
		if otherRootQemu(q, cmdline, i, console, func(q host.Process) bool { return claimProcess(m.Root, i, q) }) {
			kind, _ := instanceEngine(m.Root, i)
			return q, qemuWhere(runtimeAvdDir(discoveryDirFor(m.Root, kind), q), cmdline), true
		}
	}
	return host.Process{}, "", false
}

// otherRootQemu: q (with its command line) is instance i of some root by name and console port, and ours says it is
// not m.Root's.
func otherRootQemu(q host.Process, cmdline []string, i, console int, ours func(host.Process) bool) bool {
	return isQemuName(q.Name) && cmdlineMatches(cmdline, root.AvdName(i), console) && !ours(q)
}

// otherRootBusy is the error of a start whose ports the same-numbered instance of another root holds.
func otherRootBusy(i int, p host.Process, where string) *errs.Error {
	return errs.WithDetails(errs.Newf(errs.Busy, "ModAVD 实例 %d 的端口被另一个根目录的同编号实例占用（pid %d，%s）", i, p.PID, where).
		WithAdvice("先在那个根目录把它关掉再启动"), map[string]string{errs.Reason: "port_other_root"})
}

// qemuWhere names a qemu for the messages: avdDir when known, else its executable (argv[0]), else "路径读不到".
func qemuWhere(avdDir string, cmdline []string) string {
	if avdDir != "" {
		return avdDir
	}
	if len(cmdline) > 0 && cmdline[0] != "" {
		return cmdline[0]
	}
	return "路径读不到"
}

// runtimeAvdDir is the avd.dir= of q's runtime file pid_<pid>.ini in dir; "" when there is no current one (missing,
// unreadable, without that line, or older than q: a leftover of an earlier process with that PID).
func runtimeAvdDir(dir string, q host.Process) string {
	path := filepath.Join(dir, "pid_"+strconv.FormatUint(uint64(q.PID), 10)+".ini")
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	if started := q.StartedAt(); !started.IsZero() && st.ModTime().Before(started) {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range outputLines(string(b)) {
		if key, value, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(key), "avd.dir") {
			if v := strings.TrimSpace(value); v != "" {
				return v
			}
		}
	}
	return ""
}

package emu

import (
	"context"
	"modavd/internal/emu/bridgebackup"
	"modavd/internal/emu/bridgejournal"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modavd/internal/avd"
	"modavd/internal/emu/bridgepayload"
	emudisk "modavd/internal/emu/disk"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/host"
)

type bridgeSnapshot = bridgejournal.Snapshot

func (m *Manager) bridgePayloadID() string {
	hashes, ok := bridgepayload.HostHashes(m.bridgePayloadDir())
	if !ok {
		return ""
	}
	return bridgepayload.ID(hashes)
}

func (m *Manager) bridgeRecoveryPending(i int) bool {
	return bridgejournal.Pending(avd.Dir(m.Root, i))
}

func (m *Manager) bridgePendingError(i int) error {
	if !m.bridgeRecoveryPending(i) {
		return nil
	}
	err := errs.Newf(errs.NotReady, "实例 %d 的执行桥更新后尚未确认开机成功", i)
	if s := bridgejournal.Read(avd.Dir(m.Root, i)); s != nil && s.RetryBoot {
		return bridgejournal.RetryError(i, err, "")
	}
	return bridgejournal.RecoveryError(i, err, "")
}

func (m *Manager) overlayPendingError(i int) error {
	if err := m.installerXPendingError(i); err != nil {
		return err
	}
	return m.bridgePendingError(i)
}

// The start lock excludes launches. Keep the bridge lock from the offline copy through the
// update decision, so Play, GLES and the installer cannot change the system in between.
func (b *bridgeBoot) prepareBackup(ctx context.Context) *bridgeSnapshot {
	m, i := b.m, b.i
	dir := avd.Dir(m.Root, i)
	payload := m.bridgePayloadID()
	if payload == "" {
		return nil
	}
	checked, _ := os.ReadFile(filepath.Join(dir, bridgejournal.CheckedFile))
	if string(checked) == payload || string(checked) == "hold "+payload {
		return nil
	}
	lock, err := m.lockBridgeOperation(i)
	if err != nil {
		return nil
	}
	b.backupLock = lock
	if m.bridgeRecoveryPending(i) || m.installerXPending(i) {
		return nil
	}
	snap, err := bridgebackup.Capture(ctx, dir, payload, hostDiskFree)
	if err != nil {
		bridgebackup.Discard(dir)
		m.Log.Warnf("实例 %d 无法备份执行桥，暂缓自动更新：%v", i, err)
		return nil
	}
	return snap
}

// Take over the preparation lock, or get one for an ordinary boot with no copy.
func (m *Manager) takeBridgeLock(i int, b *bridgeBoot) (*host.FileLock, bool, error) {
	if b != nil && b.backupLock != nil {
		l := b.backupLock
		b.backupLock = nil
		return l, true, nil
	}
	return host.TryLock(m.lockPath(i, "bridge"))
}

func (m *Manager) discardUnusedBridgeBackup(i int) {
	if !m.bridgeRecoveryPending(i) {
		bridgebackup.Discard(avd.Dir(m.Root, i))
	}
}

func (m *Manager) finishBridgeUpdate(i int, checked string) error {
	dir := avd.Dir(m.Root, i)
	if err := emudisk.WriteRecoveryRecord(filepath.Join(dir, bridgejournal.CheckedFile), checked); err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, bridgejournal.PendingFile))
}

// The boot's own watcher has stopped by the time we verify the new files.
// Keep watching through both adb reads. Only a matching stop or close is
// proof of an intentional shutdown; a process exit alone is not.
func (m *Manager) probeUpdatedBridge(ctx context.Context, i int, q host.Process) (string, error) {
	defer retainBootCloseEvent(q)()
	probe, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	m.watchBootProcess(probe, i, q, cancel, false)
	id := bridgeGuestIDHook(m, probe, i, true)
	switch {
	case context.Cause(probe) == errBootStopped || m.bootStopped(i, q):
		return "", errBootStopped
	case context.Cause(probe) == errBootClosing || bootWindowClosing(q):
		return "", errBootClosing
	}
	return id, ctxErr(ctx)
}

// The bridge and task locks stay held across this boot. Never run install again
// here. A cancellation before shutdown may leave the old process alive with
// new files on disk but the old libraries in memory.
func (m *Manager) confirmBridgeBoot(ctx context.Context, i int, opt StartOptions, snap *bridgeSnapshot) (*StartResult, error) {
	dir := avd.Dir(m.Root, i)
	if !regularFile(bridgeMarker(m.Root, i)) || !regularFile(filepath.Join(dir, "system.img.qcow2")) {
		return nil, bridgejournal.RecoveryError(i, errs.New(errs.NotReady, "执行桥开机标记或系统覆盖层缺失，请从实例备份恢复"), "")
	}
	retry := opt.bridgeBoot != nil
	if snap.Retry || snap.RetryBoot {
		snap.Retry, snap.RetryBoot = false, false
		if err := snap.Save(dir); err != nil {
			return nil, bridgejournal.RecoveryError(i, err, "")
		}
	}
	res, err := bridgeStart(m, ctx, i, StartOptions{Window: opt.Window, Headless: opt.Headless, Timeout: opt.Timeout,
		Progress: opt.Progress, bridgeBoot: opt.bridgeBoot, NoBridge: true, bridgeLocked: true, bridgeRecovery: true,
		prefetchPackage: opt.prefetchPackage})
	if err != nil {
		if retry {
			return nil, snap.BootFailure(ctx, dir, i, err, "")
		}
		return nil, bridgejournal.RecoveryError(i, err, "")
	}
	if !res.Launched && (!retry || snap.PreviousQemu == 0 || res.qemu.Created <= snap.PreviousQemu) {
		err := errs.Newf(errs.Busy, "请先正常关闭实例 %d，再开机核对更新后的执行桥", i)
		if retry {
			snap.RetryBoot = true
			if e := snap.Save(dir); e != nil {
				return nil, bridgejournal.RecoveryError(i, e, "")
			}
			return nil, bridgejournal.RetryError(i, err, "")
		}
		return nil, err
	}
	id, err := m.probeUpdatedBridge(ctx, i, res.qemu)
	if err != nil {
		if retry {
			return nil, snap.BootFailure(ctx, dir, i, err, "")
		}
		return nil, bridgejournal.RecoveryError(i, err, "")
	}
	// Only an explicit keep-current may also accept the complete previous payload.
	if id != snap.Payload && (retry || id != snap.Previous) {
		return nil, bridgejournal.RecoveryError(i, errs.Newf(errs.NotReady, "实例 %d 冷启动后未能确认执行桥文件与更新一致", i), "")
	}
	if err := m.finishBridgeUpdate(i, id); err != nil {
		return nil, bridgejournal.RecoveryError(i, err, "")
	}
	m.discardUnusedBridgeBackup(i)
	res.Instance.BridgeRecovery, res.Instance.BridgeRetry, res.Instance.Busy = false, false, ""
	return res, nil
}

// RestoreBridge is an explicit manager action on a stopped instance. Never stop a running
// instance on the user's behalf, including one left running by a timed-out cold boot.
func (m *Manager) RestoreBridge(ctx context.Context, i int) (*StartResult, error) {
	if err := requireWindows(); err != nil {
		return nil, err
	}
	in, err := m.instance(i)
	if err != nil {
		return nil, err
	}
	if in.Engine == engine.Next {
		_, sr, err := m.nextBridgeCommand(ctx, i, "restore")
		return sr, err
	}
	return m.recoverBridge(ctx, i, false)
}

func (m *Manager) recoverBridge(ctx context.Context, i int, keep bool) (*StartResult, error) {
	if err := requireWindows(); err != nil {
		return nil, err
	}
	lock, err := m.lockBridgeOperation(i)
	if err != nil {
		return nil, err
	}
	defer lock.Unlock()
	for _, kind := range []string{bridgeTaskLock, bridgeBootLock} {
		l, ok, err := m.tryOperationLock(i, kind)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errs.WithDetails(errs.Newf(errs.Busy, "实例 %d 有操作正在进行，请等结束后重试", i), map[string]string{errs.Reason: "locked", errs.Lock: kind})
		}
		defer l.Unlock()
	}
	inst, err := m.instance(i)
	if err != nil {
		return nil, err
	}
	if err := m.installerXPendingError(i); err != nil {
		return nil, err
	}
	if !m.bridgeWanted(i, inst.Config) || !m.bridgeRecoveryPending(i) {
		return nil, errs.Newf(errs.NotReady, "实例 %d 没有待恢复的执行桥更新", i)
	}
	if err := m.creationAttempt().RequireReady(i, "不能恢复执行桥"); err != nil {
		return nil, err
	}
	dir := avd.Dir(m.Root, i)
	if keep {
		if _, running, err := bridgeFindQemu(m, i); err != nil {
			return nil, err
		} else if running {
			return nil, errs.Newf(errs.Busy, "请先正常关闭实例 %d，再开机核对更新后的执行桥", i)
		}
		snap := bridgejournal.Read(dir)
		if snap == nil {
			return nil, errs.New(errs.NotReady, "执行桥恢复记录损坏，请从实例备份恢复")
		}
		return m.confirmBridgeBoot(ctx, i, StartOptions{Window: true}, snap)
	}
	snap, err := m.restoreBridgeFiles(ctx, i, dir, false)
	if err != nil {
		return nil, err
	}
	res, err := bridgeStart(m, ctx, i, StartOptions{Window: true, NoBridge: true, bridgeLocked: true, bridgeRecovery: true})
	if err != nil {
		return nil, bridgejournal.RecoveryError(i, err, "")
	}
	if res == nil || !res.Launched || bridgeGuestIDHook(m, ctx, i, false) != snap.Previous {
		return nil, bridgejournal.RecoveryError(i, errs.Newf(errs.NotReady, "实例 %d 未能确认恢复后的执行桥已加载", i), "")
	}
	if err := m.finishBridgeUpdate(i, "hold "+snap.Payload); err != nil {
		return nil, errs.Wrap(errs.Internal, err, "未能保存执行桥恢复结果").WithAdvice(bridgejournal.UpdateAdvice(i, ""))
	}
	bridgebackup.Discard(dir)
	res.Instance.BridgeRecovery = false
	res.Instance.Busy = ""
	return res, nil
}

// install may append this line and record ownership on the writable marker.
// Restore only that exact addition. Keep any other edits made since the backup.
func (m *Manager) restoreBridgeTransport(i int, dir string) error {
	lock, err := m.Root.LockInstanceConfig(i)
	if err != nil {
		return err
	}
	defer lock.Unlock()
	path := filepath.Join(dir, "config.ini")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(string(data), "\n")
	for k, line := range lines {
		if strings.TrimRight(line, "\r\n") == "hw.gltransport=asg" {
			lines[k] = ""
			return emudisk.WriteRecoveryRecord(path, strings.Join(lines, ""))
		}
	}
	return nil
}

// A failed script may leave mixed files, so restore offline before retrying it.
// A completed script followed by a host failure only needs a verification boot.
func (b *bridgeBoot) resumeUpdate(ctx context.Context) (*bridgeSnapshot, error) {
	m, i := b.m, b.i
	lock, err := m.lockBridgeOperation(i)
	if err != nil {
		return nil, err
	}
	b.backupLock = lock
	if err := m.installerXPendingError(i); err != nil {
		return nil, err
	}
	dir := avd.Dir(m.Root, i)
	if snap := bridgejournal.Read(dir); snap != nil && !snap.Retry {
		if snap.RetryBoot {
			return snap, nil
		}
		// A slow boot can finish after a timeout. Do not try launching on
		// speculation: first prove a newer process is up with the exact target.
		if snap.PreviousQemu != 0 {
			q, running, err := bridgeFindQemu(m, i)
			if err != nil {
				return nil, err
			}
			if running && q.Created > snap.PreviousQemu {
				if up, _, _ := m.guestBoot(ctx, i, true); up && bridgeGuestIDHook(m, ctx, i, true) == snap.Payload {
					if m.bootStopped(i, q) || bootWindowClosing(q) {
						return nil, bridgejournal.RecoveryError(i, errBootStopped, "")
					}
					b.confirmQemu = &q
					snap.RetryBoot = true
					return snap, nil
				}
			}
		}
		return nil, m.bridgePendingError(i)
	}
	return m.restoreBridgeFiles(ctx, i, dir, true)
}

func (m *Manager) restoreBridgeFiles(ctx context.Context, i int, dir string, automatic bool) (*bridgeSnapshot, error) {
	for _, kind := range []string{"start", "stop", "create", "guest"} {
		l, ok, err := m.tryOperationLock(i, kind)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errs.WithDetails(errs.Newf(errs.Busy, "实例 %d 有操作正在进行，请等结束后重试", i), map[string]string{errs.Reason: "locked", errs.Lock: kind})
		}
		defer l.Unlock()
	}
	if _, running, err := bridgeFindQemu(m, i); err != nil {
		return nil, err
	} else if running {
		return nil, errs.Newf(errs.Busy, "请先正常关闭实例 %d，再恢复执行桥", i)
	}
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	return bridgebackup.Restore(ctx, i, dir, automatic,
		func() error { return m.bridgePendingError(i) },
		func() error { return m.restoreBridgeTransport(i, dir) })
}

// bridgeGuestHashTimeout bounds the guest's sha256sum of the three installed files (a few MB).
const bridgeGuestHashTimeout = 15 * time.Second

// bridgePayloadDir is the payload of the SDK the instance runs on (the script's default is <root>\sdk, the same in a
// package root).
func (m *Manager) bridgePayloadDir() string {
	return filepath.Join(m.Root.RuntimeSDK(), "emulator", "resources", "modavd")
}

// bridgeGuestHashScript prints, for each of targets, "<sha256> <target>", "- <target>" when it is not there and
// "? <target>" when it is there but cannot be hashed (POSIX sh: the guest's mksh, sh in the tests).
func bridgeGuestHashScript(targets []string) string {
	return "for f in " + strings.Join(targets, " ") + `; do if [ ! -e "$f" ]; then echo "- $f"; ` +
		`elif s=$(sha256sum "$f" 2>/dev/null); then echo "${s%% *} $f"; else echo "? $f"; fi; done`
}

func (m *Manager) guestBridgeID(ctx context.Context, i int, requireAll bool) string {
	if !regularFile(bridgeMarker(m.Root, i)) || m.guestBridge(ctx, i) != bridgeProp {
		return ""
	}
	res := m.shell(ctx, i, bridgeGuestHashScript(bridgepayload.Targets()), bridgeGuestHashTimeout)
	if res.Code != 0 {
		return ""
	}
	return bridgepayload.GuestID(res.Out, requireAll)
}

func isSHA256Hex(s string) bool { return bridgepayload.IsDigest(s) }

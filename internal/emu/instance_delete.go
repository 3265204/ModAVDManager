package emu

import (
	"context"
	"fmt"
	"modavd/internal/emu/provision"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modavd/internal/avd"
	"modavd/internal/diagnostics"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/root"
)

// Delete removes a stopped instance with all its data. errs.Busy while it runs or is being started / stopped.
//
// The start and stop locks are held during the delete: AUTO-MAS only looks at the status, so a delete could slip in
// while an open has not started qemu yet (status still offline).
//
// An incomplete instance is deleted too, like AUTO-MAS's delete_instance lets NOT_FOUND through to
// delete_instance_files: os.RemoveAll goes on past a file it cannot delete (a data disk held by a virus scanner), so a
// failed delete leaves mas_<i>.ini with a directory that lost its config.ini, and a create killed half-way leaves a
// directory without the .ini. Neither is listed, auto-create skips the index, and an explicit create refuses it;
// without this the retry the error advises would end in "不存在". errs.NotFound only when none of mas_<i>.ini,
// mas_<i>.avd and instances.<i> is there.
func (m *Manager) Delete(ctx context.Context, i int) (*DeleteResult, error) {
	if err := requireLifecycle(); err != nil {
		return nil, err
	}
	in, err := m.instance(i)
	var leftovers []string
	if errs.CodeOf(err) == errs.NotFound {
		if leftovers = provision.Leftovers(m.Root, i); len(leftovers) == 0 {
			return nil, err
		}
		in = &avd.Instance{Index: i, Name: root.AvdName(i), Dir: avd.Dir(m.Root, i)}
	} else if err != nil {
		return nil, err
	}
	// a start's bridge task (bridgeboot.go): between the boots it restarts, no other lock is held
	taskLock, err := m.tryInstanceLock(i, bridgeTaskLock, "正在启动")
	if err != nil {
		return nil, err
	}
	defer taskLock.Unlock()
	startLock, err := m.tryInstanceLock(i, "start", "正在启动")
	if err != nil {
		return nil, err
	}
	stopLock, err := m.tryInstanceLock(i, "stop", "正在关闭")
	if err != nil {
		startLock.Unlock()
		return nil, err
	}
	bridgeLock, err := m.tryInstanceLock(i, "bridge", "正在装卸执行桥")
	if err != nil {
		startLock.Unlock()
		stopLock.Unlock()
		return nil, err
	}
	// a create still setting the instance up (between its boots no other lock is held); a failed one may go
	createLock, err := m.tryInstanceLock(i, "create", "正在新建")
	if err != nil {
		bridgeLock.Unlock()
		startLock.Unlock()
		stopLock.Unlock()
		return nil, err
	}
	unlock := func() {
		createLock.Unlock()
		bridgeLock.Unlock()
		stopLock.Unlock()
		startLock.Unlock()
	}
	if _, running, err := m.qemuOf(i); err != nil {
		unlock()
		return nil, err
	} else if running {
		unlock()
		return nil, errs.WithDetails(errs.Newf(errs.Busy, "ModAVD 实例 %d 未关闭，无法删除", i), map[string]string{errs.Reason: "running"})
	}
	// Linux can unlink a live disk. Even a successful process snapshot may
	// omit the owner. Require positive absence of this instance's run lock;
	// an unreadable, stale or inconsistent lock is not proof of shutdown.
	if root.CurrentPlatform().Linux() {
		if _, err := os.Lstat(filepath.Join(in.Dir, "hardware-qemu.ini.lock")); !os.IsNotExist(err) {
			unlock()
			return nil, errs.WithDetails(errs.Newf(errs.Busy, "无法确认实例 %d 的模拟器运行锁已释放，暂不能删除", i), map[string]string{errs.Reason: "run_lock"})
		}
	}
	// qemu is off; a window program it left behind is ended here, by its recorded PID only.
	m.settleWindowProgram(i, host.Process{}, 2*time.Second, nil)
	if len(leftovers) > 0 {
		m.Log.Warnf("ModAVD 实例 %d 不完整（只剩：%s），可能是上次删除或新建到一半，把这些残留删掉", i,
			strings.Join(leftovers, "、"))
	}
	if err := m.prepareDiagnosticDelete(ctx, i); err != nil {
		unlock()
		return nil, err
	}
	if err := avd.Delete(m.Root, i); err != nil {
		unlock()
		return nil, err
	}
	// Confirm it is gone: a later create must not find a half-deleted instance under this index.
	if left := provision.FilesOnDisk(m.Root, i); len(left) > 0 {
		unlock()
		return nil, errs.Newf(errs.Internal, "ModAVD 实例 %d 没有删干净，还剩：%s", i, strings.Join(left, "、")).
			WithAdvice(fmt.Sprintf("关掉占用这些文件的程序后再运行一次 modavd delete %d --yes，会接着删", i))
	}
	// Clear the task state while its lock still excludes another start.
	m.clearBridgeBoot(i)
	// The lock files can only go once nobody holds them (an open file cannot be deleted).
	unlock()
	taskLock.Unlock()
	m.removeLockFiles(i)
	if len(leftovers) > 0 {
		m.Log.Infof("已清掉 ModAVD 实例 %d 的残留", i)
	} else {
		m.Log.Infof("已删除 ModAVD 实例 %d", i)
	}
	return &DeleteResult{Index: i, Name: in.Name, Path: in.Dir}, nil
}

// Retire diagnostic history before removing its metadata. Otherwise up to 4 GiB immediately joins the ordinary
// 1 GiB pool. An explicit off value also retries a previous partial cleanup before a repeated delete.
func (m *Manager) prepareDiagnosticDelete(ctx context.Context, i int) error {
	l, err := m.Root.LockInstanceConfig(i)
	if err != nil {
		if errs.CodeOf(err) == errs.NotFound {
			return nil // avd home itself is absent; only metadata can remain
		}
		return err
	}
	meta, err := m.Root.ReadMetadata()
	if err != nil {
		l.Unlock()
		return err
	}
	states, err := diagnostics.Parse(meta.Obj())
	needed := meta.Obj().Get("instances").Obj().Get(strconv.Itoa(i)).Obj().Has("diagnostics")
	if err != nil || !needed {
		l.Unlock()
		return err
	}
	retention, err := m.retentionLock()
	if err != nil {
		l.Unlock()
		return err
	}
	if states[i].Enabled {
		err = diagnostics.Set(m.Root, i, false, time.Now())
	}
	// Do not expose the diagnostic history to another instance's ordinary-pool prune between off and its first
	// cleanup. Only the short selection/deletion phase holds this lock, never a background dump copy.
	if err == nil {
		var plan cleanupPlan
		plan, err = m.diagnosticCleanup(i, false)
		if err == nil {
			_, _, err = applyCleanup(plan, m.Log)
		}
	}
	retention.Unlock()
	l.Unlock()
	if err != nil {
		return err
	}
	if err := m.waitCrashArchiveStopped(ctx, i); err != nil {
		return err
	}
	_, _, err = m.cleanupDiagnostics(ctx, i)
	return err
}

// tryInstanceLock takes lock kind of instance i now or fails with errs.Busy ("ModAVD 实例 0 正在启动，无法删除").
func (m *Manager) tryInstanceLock(i int, kind, what string) (*host.FileLock, error) {
	l, ok, err := m.tryOperationLock(i, kind)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errs.WithDetails(errs.Newf(errs.Busy, "ModAVD 实例 %d %s，无法删除", i, what), map[string]string{errs.Reason: "locked", errs.Lock: kind})
	}
	return l, nil
}

// fileOrDirExists: something is at path. Lstat: a link whose target is gone still occupies the name (and
// avd.Delete refuses to follow it).
func fileOrDirExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Lstat(path)
	return err == nil
}

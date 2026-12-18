package emu

import (
	"context"
	"modavd/internal/emu/provision"
	"modavd/internal/host"
)

func (m *Manager) creationAttempt() provision.Attempt {
	return provision.Attempt{Root: m.Root,
		Held: func(i int) bool { return m.lockHeld(i, "create") },
		LockStop: func(ctx context.Context, i int) (*host.FileLock, error) {
			return m.lock(ctx, i, "stop", stopLockWait, "正在关机")
		},
		TryCreate: func(i int) (*host.FileLock, error) { return m.tryInstanceLock(i, "create", "正在新建") },
	}
}
func (m *Manager) allocator() provision.Allocator {
	return provision.Allocator{Root: m.Root, DiskFree: hostDiskFree}
}
func (m *Manager) FreeIndex() (int, error)          { return m.allocator().FreeIndex() }
func (m *Manager) FreeIndexes(n int) ([]int, error) { return m.allocator().FreeIndexes(n) }
func (m *Manager) CreateSpaceError() error          { return m.allocator().CreateSpaceError() }

// Copyright 2026 Ji Mao Cai
// SPDX-License-Identifier: AGPL-3.0-or-later

package emu

import (
	"context"
	"errors"
	"os"
	"testing"

	"modavd/internal/host"
)

func TestHostWatchManagedStopMatchesProcess(t *testing.T) {
	m, _ := opsTestManager(t)
	w := bootWatch{m: m, i: 3, q: host.Process{PID: 999999, Created: 123}}
	if err := os.MkdirAll(m.Root.AvdHome(), 0755); err != nil {
		t.Fatal(err)
	}
	if !w.unexpectedQemuExit() {
		t.Fatal("unrequested exit suppressed")
	}
	m.recordStoppedQemu(3, w.q)
	if w.unexpectedQemuExit() {
		t.Fatal("completed stop labelled as unexpected")
	}
	w.q.Created++
	if !w.unexpectedQemuExit() {
		t.Fatal("stale stop marker suppressed exit")
	}
}

func TestDeleteClearsLastStop(t *testing.T) {
	m := New(managerTestRoot(t, 3), nil)
	m.recordStoppedQemu(3, host.Process{PID: 100, Created: 200})
	path := m.stoppedQemuPath(3)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Delete(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stop marker after delete: %v", err)
	}
}

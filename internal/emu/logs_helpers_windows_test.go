//go:build windows

package emu

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"modavd/internal/win"
)

// Shared fixture helpers for Windows integration tests in package emu.
var logFixtureTime = time.Now().Add(-24 * time.Hour).Truncate(time.Minute)

func mkLog(t *testing.T, dir, name string, size int, minute int) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := logFixtureTime.Add(time.Duration(minute) * time.Minute)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
	return path
}

func mkDiag(t *testing.T, dir, name string, minute int) {
	t.Helper()
	d := filepath.Join(dir, name)
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	mkLog(t, d, "logcat.txt", 25, minute)
	mkLog(t, d, "summary.txt", 25, minute)
	mt := logFixtureTime.Add(time.Duration(minute) * time.Minute)
	if err := os.Chtimes(d, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func endProcesses(procs []win.Process, timeout time.Duration) {
	for _, p := range procs {
		p.Kill()
	}
	deadline := time.Now().Add(timeout)
	for _, p := range procs {
		if left := time.Until(deadline); left > 0 {
			p.Wait(left)
		}
	}
}

// TestEndProcesses: processes already gone (or never there) neither fail nor make it wait.
func TestEndProcesses(t *testing.T) {
	start := time.Now()
	endProcesses([]win.Process{{PID: 0}, {PID: 0xFFFFFFF0, Created: 1}}, 5*time.Second)
	if time.Since(start) > 3*time.Second {
		t.Errorf("waited %v for processes that are gone", time.Since(start))
	}
}

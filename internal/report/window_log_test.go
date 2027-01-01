package report

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modavd/internal/root"
)

func TestWindowLogs(t *testing.T) {
	dir, stage := t.TempDir(), t.TempDir()
	logs := filepath.Join(dir, root.LogsDir)
	// A window can exit after the emulator has started, leaving the reason only at the end of its log.
	tail := strings.Repeat("x", (256<<10)-5) + "exit\n"
	putDiagnosticFile(t, filepath.Join(logs, "mas_0-window.log"), "old\n"+tail)
	putDiagnosticFile(t, filepath.Join(logs, "mas_3-window.log"), "short\n")
	for _, name := range []string{"mas_0-window.log.1", "mas_3-window.log.lock", "mas_03-window.log",
		"mas_5-window.log", "mas_10-window.log", "other-window.log"} {
		putDiagnosticFile(t, filepath.Join(logs, name), "ignored")
	}
	c := &collector{ctx: t.Context(), root: dir, stage: stage}
	if err := c.emulatorLogs(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(stage, root.LogsDir)
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 2 {
		t.Fatalf("collected logs = %v, %v", entries, err)
	}
	for name, want := range map[string]string{"mas_0-window.log": tail, "mas_3-window.log": "short\n"} {
		got, err := os.ReadFile(filepath.Join(out, name))
		if err != nil || string(got) != want {
			t.Errorf("%s: got %d bytes, %v, want the last %d bytes", name, len(got), err, len(want))
		}
	}
}

func TestWindowLogsWhileAppending(t *testing.T) {
	c := &collector{ctx: t.Context(), root: t.TempDir(), stage: t.TempDir()}
	name := filepath.Join(root.LogsDir, "mas_1-window.log")
	src := filepath.Join(c.root, name)
	putDiagnosticFile(t, src, "before")
	c.opt.beforeBoundedRead = func() {
		f, err := os.OpenFile(src, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString("after"); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.emulatorLogs(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(c.stage, name)); err != nil || string(data) != "before" {
		t.Errorf("snapshot = %q, %v", data, err)
	}
}

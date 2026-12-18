package emu

import (
	"strings"
	"testing"

	"modavd/internal/logx"
	"modavd/internal/root"
)

// setTestVar sets *v for the test and restores it after (withVar lives in a Windows-only test file).
func setTestVar[T any](t *testing.T, v *T, val T) {
	t.Helper()
	old := *v
	*v = val
	t.Cleanup(func() { *v = old })
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func rootManager(t *testing.T) *Manager {
	t.Helper()
	r, err := root.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &Manager{Root: r, Log: logx.Nop()}
}

func importQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

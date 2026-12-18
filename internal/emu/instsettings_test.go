package emu

import (
	"modavd/internal/instsettings"
	"modavd/internal/logx"
	"os"
	"testing"
)

// allLines keeps every log line, info included.
type allLines struct{ lines []string }

func (a *allLines) sink(_ logx.Level, msg string) { a.lines = append(a.lines, msg) }

func writeSettingsFile(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(instsettings.Path(dir), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

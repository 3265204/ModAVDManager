package emu

import (
	"modavd/internal/emu/bootsetup"
	"modavd/internal/emu/contract"
	"modavd/internal/jsonord"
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

// No test creates ModAVD in the real Pictures folder: boots in tests have none, unless a test gives one.
func init() {
	picturesDir = func() (string, string) { return "", "tests have no Pictures folder" }
}

// usePictures points picturesDir at dir for the test.
func usePictures(t *testing.T, dir string) {
	t.Helper()
	old := picturesDir
	picturesDir = func() (string, string) { return dir, "" }
	t.Cleanup(func() { picturesDir = old })
}

// writeInitMetaFixture seeds the ordinary first-boot record for integration tests.
func writeInitMetaFixture(r *root.Root, i int, ok bool, launcher, renderer string, software bool, gpuMode string, failures []string) error {
	return bootsetup.RecordInitialization(r, i, ok, launcher, renderer, software, gpuMode, failures)
}

func jsonTruthy(v *jsonord.Value) bool { return contract.JSONTruthy(v) }

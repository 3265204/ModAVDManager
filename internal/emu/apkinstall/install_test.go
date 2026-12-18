package apkinstall

import (
	"os"
	"path/filepath"
	"testing"

	"modavd/internal/errs"
)

func TestCheckAPKPath(t *testing.T) {
	dir := t.TempDir()
	apk := filepath.Join(dir, "app.apk")
	if err := os.WriteFile(apk, []byte("PK"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := CheckAPKPath(`"` + apk + `"`); err != nil || got != apk {
		t.Fatalf("CheckAPKPath(%q) = %q, %v", apk, got, err)
	}
	for _, bad := range []string{"", "   ", filepath.Join(dir, "missing.apk"), filepath.Join(dir, "a.xapk")} {
		if _, err := CheckAPKPath(bad); errs.CodeOf(err) != errs.InvalidArgument {
			t.Errorf("CheckAPKPath(%q) = %v", bad, err)
		}
	}
	sub := filepath.Join(dir, "d.apk")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckAPKPath(sub); errs.CodeOf(err) != errs.InvalidArgument {
		t.Errorf("directory .apk accepted: %v", err)
	}
}

func TestResultLine(t *testing.T) {
	if got := ResultLine("Performing Streamed Install\r\nSuccess\r\n\r\n"); got != "Success" {
		t.Errorf("got %q", got)
	}
	if got := ResultLine("  \n"); got != "" {
		t.Errorf("got %q", got)
	}
}

package clonetree

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modavd/internal/emu/sharedisk"
	"modavd/internal/engine"
	"modavd/internal/errs"
)

func TestFullCloneValidatesSharedMarkerBeforeWalking(t *testing.T) {
	spec := engine.Spec{DataDisk: []string{"userdata.img", "userdata.img.qcow2"}}
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, sharedisk.Marker), []byte(strings.Repeat("f", 64)), 0600); err != nil {
		t.Fatal(err)
	}
	c := Copier{RunImage: func(context.Context, time.Duration, ...string) ([]byte, []byte, int, error) {
		t.Fatal("called qemu-img before checking the shared reference")
		return nil, nil, 0, nil
	}}
	if _, _, err := c.Plan(t.Context(), src, spec, ""); errs.CodeOf(err) != errs.PrecheckFailed {
		t.Fatalf("missing layer: %v", err)
	}
	// A syntactically valid header pointing to a local disk still conflicts
	// with the marker, even though it would never need flattening.
	base := spec.DataDiskBacking()
	h := make([]byte, 104+len(base))
	copy(h, "QFI\xfb")
	binary.BigEndian.PutUint32(h[4:], 3)
	binary.BigEndian.PutUint64(h[8:], 104)
	binary.BigEndian.PutUint32(h[16:], uint32(len(base)))
	binary.BigEndian.PutUint32(h[20:], 16)
	binary.BigEndian.PutUint64(h[24:], 4<<20)
	binary.BigEndian.PutUint32(h[100:], 104)
	copy(h[104:], base)
	if err := os.WriteFile(filepath.Join(src, spec.DataDiskOverlay()), h, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Plan(t.Context(), src, spec, ""); errs.CodeOf(err) != errs.PrecheckFailed {
		t.Fatalf("marker with local backing: %v", err)
	}
}

func TestSparseFallbackKeepsReserveAndRemainingFiles(t *testing.T) {
	// Simulate two sparse files on a destination that cannot preserve holes.
	// The first expands from 1 to 8 bytes. The second still needs the last
	// file's allocation, regardless of how many bytes have been written.
	src := t.TempDir()
	files := []File{{rel: "a", size: 8, alloc: 1}, {rel: "b", size: 8, alloc: 1}, {rel: "c", size: 4, alloc: 4}}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(src, f.rel), make([]byte, f.size), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		free    uint64
		stop    string
		written int64
	}{
		{"reserve", Headroom + 7, "a", 0},
		{"remaining", Headroom + 12, "a", 0},
		{"second fallback", Headroom + 19, "b", 8},
		{"exact fit", Headroom + 20, "", 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := t.TempDir()
			c := Copier{KeepsHoles: true,
				SparseCopy: func(context.Context, string, string, int64, []byte, func(int64)) (bool, error) { return false, nil },
				DiskFree: func(string) (uint64, error) {
					if _, err := os.Stat(filepath.Join(dst, "a")); err == nil {
						return tc.free - 8, nil
					}
					return tc.free, nil
				},
			}
			wrote, err := c.Copy(t.Context(), 3, src, dst, files, 6, nil)
			if wrote != tc.written {
				t.Fatalf("copied %d, want %d: %v", wrote, tc.written, err)
			}
			if tc.stop == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if errs.CodeOf(err) != errs.PrecheckFailed || errs.DetailsOf(err)[errs.Reason] != "disk_space" {
				t.Fatalf("expected disk space refusal, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(dst, tc.stop)); !os.IsNotExist(err) {
				t.Fatalf("started writing %s: %v", tc.stop, err)
			}
		})
	}
}

func TestPlanAndCopyExcludeVolatileFiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for _, name := range []string{"disk.img", "instance.lock", "hardware-qemu.ini"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte("disk"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := Copier{SparseCopy: func(context.Context, string, string, int64, []byte, func(int64)) (bool, error) { return false, nil }}
	files, need, err := c.Plan(t.Context(), src, engine.Spec{}, "")
	if err != nil || len(files) != 1 || need != 4 {
		t.Fatalf("files=%v size=%d err=%v", files, need, err)
	}
	wrote, err := c.Copy(t.Context(), 3, src, dst, files, need, nil)
	if err != nil || wrote != 4 {
		t.Fatalf("wrote=%d err=%v", wrote, err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "disk.img"))
	if err != nil || string(got) != "disk" {
		t.Fatalf("%s %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "instance.lock")); !os.IsNotExist(err) {
		t.Fatal("source lock should not be copied")
	}
}

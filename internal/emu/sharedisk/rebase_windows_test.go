package sharedisk

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"modavd/internal/errs"
)

// Exercise the Windows transfer even on CI machines without qemu-img.
// The 256 GiB disk has 512 MiB of data and explicit zeros everywhere else.
func TestRawPrivateConversion(t *testing.T) {
	for _, tc := range []string{"detach", "copy", "masked", "no-space", "lost-space", "cancel", "failed-check", "failed-convert"} {
		t.Run(tc, func(t *testing.T) {
			dir := t.TempDir()
			target := stageFile(t, dir, "userdata.img")
			dest := filepath.Join(dir, "staged.qcow2")
			v := Volume{Local: target, Overlay: stageFile(t, dir, "source.qcow2")}
			if tc == "copy" {
				v.Local = stageFile(t, t.TempDir(), "userdata.img")
			}
			obj := object{Virtual: 256 << 30, Seed: "userdata.img", dir: t.TempDir()}
			stageFile(t, obj.dir, obj.Seed)
			runs := []extent{
				{Length: 512 << 20, Depth: 1, Data: true},
				{Start: 512 << 20, Length: obj.Virtual - 512<<20, Zero: true},
			}
			if tc == "masked" {
				// The guest zeroed an entire indexed base. None of its
				// old data belongs in the conversion budget.
				obj.Content, obj.Blocks = digest(nil), int(obj.Virtual/cluster)
				runs = []extent{{Length: obj.Virtual, Zero: true}}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var flat string
			var checked, converted bool
			v.Free = func(path string) (uint64, error) {
				if path != dir {
					t.Fatalf("checked wrong volume: %s", path)
				}
				if tc == "no-space" {
					return 3 << 30, nil // enough for just one image
				}
				if tc == "lost-space" && checked {
					return 2 << 30, nil
				}
				return 4 << 30, nil
			}
			v.Run = func(_ context.Context, _ time.Duration, a ...string) ([]byte, []byte, int, error) {
				if tc == "no-space" {
					t.Fatalf("started despite insufficient space: %q", a)
				}
				switch {
				case a[0] == "convert" && flat == "":
					flat = a[len(a)-1]
					if filepath.Dir(flat) != dir || flat == dest || !slices.Equal(a, []string{
						"convert", "-f", "qcow2", "-O", "qcow2", "-o", "cluster_size=65536", v.Overlay, flat,
					}) {
						t.Fatalf("not a standalone conversion: %q", a)
					}
					h := make([]byte, 104)
					copy(h, "QFI\xfb")
					binary.BigEndian.PutUint32(h[4:], 3)
					binary.BigEndian.PutUint32(h[20:], 16)
					binary.BigEndian.PutUint64(h[24:], uint64(obj.Virtual))
					mustSwap(t, os.WriteFile(flat, h, 0600))
					if tc == "cancel" {
						cancel()
					}
				case a[0] == "check" && a[len(a)-1] == flat:
					if tc == "failed-check" {
						return nil, nil, 2, nil
					}
					checked = true
				case checked && slices.Equal(a, []string{"convert", "-f", "qcow2", "-O", "qcow2",
					"-o", "cluster_size=65536,backing_file=userdata.img,backing_fmt=raw", flat, dest}):
					if tc == "failed-convert" {
						return nil, nil, 1, nil
					}
					converted = true
				default:
					t.Fatalf("unexpected command: %q", a)
				}
				return nil, nil, 0, nil
			}
			err := v.privateLayer(ctx, obj, runs, dest, target, "raw")
			ok := tc == "detach" || tc == "copy" || tc == "masked"
			if (err == nil) != ok || converted != ok {
				t.Fatalf("converted=%v err=%v", converted, err)
			}
			if (tc == "no-space" || tc == "lost-space") && errs.DetailsOf(err)[errs.Reason] != "disk_space" {
				t.Fatalf("expected space failure: %v", err)
			}
			if tc == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation: %v", err)
			}
			if flat != "" {
				if _, err := os.Lstat(flat); !os.IsNotExist(err) {
					t.Fatalf("temporary disk retained: %v", err)
				}
			}
		})
	}
}

func TestRawPrivateImages(t *testing.T) {
	root := t.TempDir()
	src := testVolume(t, filepath.Join(root, "mas_1.avd"), "raw")
	dst := testVolume(t, filepath.Join(root, "mas_2.avd"), "raw")
	write := func(path string, off int64) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		mustSwap(t, err)
		_, err = f.WriteAt([]byte("guest data"), off)
		mustSwap(t, errors.Join(err, f.Close()))
	}
	// The guest must inherit the last cluster from the snapshot. Another
	// instance's local seed may also contain data where the guest sees zeros.
	write(src.Local, 32<<20-cluster)
	write(dst.Local, 2*cluster)
	run(t, src, "create", "-q", "-u", "-f", "qcow2", "-F", "raw", "-b", "userdata.img", src.Overlay, "32M")
	src.CopyBase = copyTestSeed
	perform(t, src, "clone")
	expected := filepath.Join(root, "expected.raw")
	mustSwap(t, copyTestSeed(t.Context(), src.Local, expected))
	original := src.Run
	conversions := 0
	src.Run = func(ctx context.Context, d time.Duration, a ...string) ([]byte, []byte, int, error) {
		switch a[0] {
		case "rebase":
			t.Fatalf("unsafe NTFS reservation: %q", a)
		case "convert":
			conversions++
		}
		return original(ctx, d, a...)
	}
	mustSwap(t, src.PrivateCopy(t.Context(), dst.Overlay))
	perform(t, src, "detach")
	if conversions != 4 {
		t.Fatalf("got %d conversions for full copy and detach", conversions)
	}
	for _, v := range []Volume{src, dst} {
		run(t, v, "compare", "-q", "-f", "raw", "-F", "qcow2", expected, v.Overlay)
	}
}

// Without an extent map, only confirmed zero clusters are free. Exercise
// a run across the read boundary and a partial last cluster without QEMU.
func TestImplicitRawRanges(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "raw")
	mustSwap(t, err)
	defer f.Close()
	for _, pos := range []int64{batch - 1, batch, batch + 2*cluster} {
		_, err := f.WriteAt([]byte{1}, pos)
		mustSwap(t, err)
	}
	const size = batch + 2*cluster + 1
	got, err := nonzeroRanges(t.Context(), f, size)
	mustSwap(t, err)
	want := []rawRange{{Offset: batch - cluster, Length: 2 * cluster}, {Offset: size - 1, Length: 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("nonzero ranges = %v, want %v", got, want)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := nonzeroRanges(ctx, f, size); !errors.Is(err, context.Canceled) {
		t.Fatalf("ignored cancellation: %v", err)
	}
}

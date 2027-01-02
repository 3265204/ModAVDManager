package sharedisk

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"modavd/internal/win"
)

// qemu-img 2.12 rebase can exhaust NTFS reservations even when the
// sparse raw backing is read-only. Never use that path for a raw seed,
// including when the caller is making a full copy on a different volume.
func (v Volume) privateLayer(ctx context.Context, obj object, runs []extent, dest, target, format string) (err error) {
	if format != "raw" {
		return v.rebasePrivate(ctx, obj, runs, dest, target, format)
	}
	if _, err := regular(target); err != nil {
		return err
	}
	// A write or explicit zero in the private layer can hide indexed data.
	base := min(int64(obj.Blocks)*cluster, mappedBytes(runs, 1)+mappedBytes(runs, 2))
	if obj.checksum() == "" {
		base, err = snapshotBytes(ctx, runs, 1, obj.path(obj.Seed))
		if err != nil {
			return err
		}
	}
	// Both outputs can hold all nonzero guest clusters at the same time.
	// Allow for the temporary image's L2 tables in addition to spaceAt's
	// allowance for the final image (one 8-byte entry per 64 KiB cluster).
	data := min(obj.Virtual, base+mappedBytes(runs, 0))
	dir := filepath.Dir(dest)
	if err := v.spaceAt(dir, 2*data+obj.Virtual/cluster*8); err != nil {
		return err
	}
	// A detach owns the pool lock. Its scratch file can be swept like
	// any interrupted swap. A full copy owns only its new directory.
	pattern := ".modavd-private-*.tmp"
	if target == v.Local {
		pattern = ".modavd-share-*.tmp"
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	flat := f.Name()
	defer func() {
		if e := os.Remove(flat); e != nil {
			err = errors.Join(err, e)
		}
	}()
	if err := f.Close(); err != nil {
		return err
	}
	// Supplying backing_file directly on a chained source can silently
	// drop inherited bytes in 2.12. Flatten and check it first.
	if err := v.convertStandalone(ctx, v.Overlay, flat, obj.Virtual); err != nil {
		return err
	}
	if err := v.spaceAt(dir, data); err != nil {
		return err
	}
	opts := "cluster_size=65536,backing_file=" + filepath.Base(target) + ",backing_fmt=raw"
	_, err = v.command(ctx, "convert", "-f", "qcow2", "-O", "qcow2", "-o", opts, flat, dest)
	return err
}

type rawRange = win.FileRange

func rawRanges(ctx context.Context, f *os.File, size int64) ([]rawRange, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Some hosts (including Wine) support holes but report the entire
	// file as one data range. Count only confirmed nonzero clusters there.
	if _, ok := win.ImplicitSparseSize(f.Name()); ok {
		return nonzeroRanges(ctx, f, size)
	}
	ranges, err := win.FileAllocatedRanges(f, size)
	if err == windows.ERROR_INVALID_FUNCTION || err == windows.ERROR_NOT_SUPPORTED {
		return []rawRange{{Offset: 0, Length: size}}, nil
	}
	return ranges, err
}

func nonzeroRanges(ctx context.Context, f *os.File, size int64) ([]rawRange, error) {
	var ranges []rawRange
	buf := make([]byte, batch)
	for off := int64(0); off < size; off += batch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		part := buf[:min(size-off, batch)]
		if _, err := f.ReadAt(part, off); err != nil {
			return nil, err
		}
		for i := 0; i < len(part); i += cluster {
			data := part[i:min(i+cluster, len(part))]
			if bytes.Equal(data, emptyCluster[:len(data)]) {
				continue
			}
			start, n := off+int64(i), int64(len(data))
			if j := len(ranges) - 1; j >= 0 && ranges[j].Offset+ranges[j].Length == start {
				ranges[j].Length += n
			} else {
				ranges = append(ranges, rawRange{Offset: start, Length: n})
			}
		}
	}
	return ranges, nil
}

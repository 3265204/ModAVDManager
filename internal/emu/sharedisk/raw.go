package sharedisk

import (
	"bytes"
	"context"
	"os"
	"slices"
)

// NTFS may omit dirty ranges until the last writes are flushed. Sealed
// snapshot seeds have already been synced and must stay read-only.
func openRaw(path string) (*os.File, int64, error) {
	st, err := regular(path)
	if err != nil {
		return nil, 0, err
	}
	mode := os.O_RDONLY
	if syncBeforeRangeQuery && st.Mode().Perm()&0200 != 0 {
		mode = os.O_RDWR
	}
	f, err := os.OpenFile(path, mode, 0)
	if err != nil {
		return nil, 0, err
	}
	if mode == os.O_RDWR {
		if err = f.Sync(); err != nil {
			f.Close()
			return nil, 0, err
		}
	}
	return f, st.Size(), nil
}

// Even a single nonzero byte in a 4 KiB host block can require a full
// 64 KiB destination cluster. Count the union of the rounded ranges.
func rawClusterBytes(ctx context.Context, path string) (int64, error) {
	f, size, err := openRaw(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	ranges, err := rawRanges(ctx, f, size)
	if err != nil {
		return 0, err
	}
	var count clusterCount
	for _, r := range ranges {
		count.add(r.Offset, min(size-r.Offset, r.Length))
	}
	return count.bytes, nil
}

// Allocation and length alone cannot prove two seeds are interchangeable.
// The final compare still verifies the guest bytes against the local seed.
func matchingRaw(ctx context.Context, target, seed string, size int64) ([]rawRange, bool) {
	a, n, err := openRaw(target)
	if err != nil {
		return nil, false
	}
	defer a.Close()
	if n != size {
		return nil, false
	}
	b, n, err := openRaw(seed)
	if err != nil {
		return nil, false
	}
	defer b.Close()
	if n != size {
		return nil, false
	}
	ra, err := rawRanges(ctx, a, size)
	if err != nil {
		return nil, false
	}
	rb, err := rawRanges(ctx, b, size)
	if err != nil || !slices.Equal(ra, rb) {
		return nil, false
	}
	left, right := make([]byte, batch), make([]byte, batch)
	for _, r := range ra {
		for off, end := r.Offset, min(r.Offset+r.Length, size); off < end; {
			n := min(int64(batch), end-off)
			if ctx.Err() != nil {
				return nil, false
			}
			if _, err := a.ReadAt(left[:n], off); err != nil {
				return nil, false
			}
			if _, err := b.ReadAt(right[:n], off); err != nil || !bytes.Equal(left[:n], right[:n]) {
				return nil, false
			}
			off += n
		}
	}
	return ra, true
}

// An explicit zero may mask allocated data in the destination's raw seed.
// Zeros over holes never need data clusters, even on a large virtual disk.
func changedBytes(runs []extent, raw []rawRange) int64 {
	var count clusterCount
	for _, r := range runs {
		if r.Depth >= 2 {
			continue
		}
		if !r.Zero {
			count.add(r.Start, r.Length)
			continue
		}
		end := r.Start + r.Length
		for len(raw) > 0 && raw[0].Offset < end {
			a := raw[0]
			stop := a.Offset + a.Length
			start := max(a.Offset, r.Start)
			if start < stop {
				count.add(start, min(stop, end)-start)
			}
			if stop > end {
				break
			}
			raw = raw[1:]
		}
	}
	return count.bytes
}

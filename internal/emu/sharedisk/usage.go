package sharedisk

import "path/filepath"

// Usage is the host allocation of the data disk. Charge SharedBytes once
// per object in a group of instances. HostBytes belongs to this instance.
type Usage struct {
	Object      string
	SharedBytes int64
	HostBytes   int64
}

// Measure is a metadata-only read for list/info. The marker lookup also
// keeps ordinary instances off the potentially large disk-image path.
func Measure(dir, local, overlay string) (Usage, bool) {
	id, err := marker(dir)
	if err != nil || id == "" {
		return Usage{}, false
	}
	path := filepath.Join(dir, overlay)
	p := Plan{Volume: Volume{Overlay: path, Local: filepath.Join(dir, local)}}
	if err = p.describe(id); err != nil {
		return Usage{}, false
	}
	base, err := allocated(p.Local)
	if err != nil {
		return Usage{}, false
	}
	layer, err := allocated(path)
	if err != nil {
		return Usage{}, false
	}
	return Usage{Object: id, SharedBytes: p.Result.ImageBytes + p.Result.IndexBytes, HostBytes: base + layer}, true
}

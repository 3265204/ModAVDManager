// Package nextbridge owns the Next engine's boot service profile, per-boot
// service receipts and execution-bridge list rules.
package nextbridge

import (
	"modavd/internal/emu/bootsetup"
	"modavd/internal/logx"
	"modavd/internal/root"
)

// Service binds the Next service rules to a manager's root, log and the few
// root-owned persistence hooks they need.
type Service struct {
	Root            *root.Root
	Log             *logx.Logger
	WriteAtomic     func(path string, data []byte, tag string) error
	ReadSetupMarker func(i int) (bootsetup.Marker, bool)
}

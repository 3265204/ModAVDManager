package report

import (
	"io/fs"
	"path/filepath"
	"strings"

	"modavd/internal/root"
)

// The window can exit while the emulator stays up. Its last messages go to a separate, per-instance log.
func (c *collector) windowLogs(dir string, files []fs.FileInfo) {
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), "-window.log")
		if !ok || !f.Mode().IsRegular() {
			continue
		}
		i, ok := diagnosticIndex(name)
		if !ok || name != root.AvdName(i) || !c.opt.includes(i) {
			continue
		}
		src := filepath.Join(dir, f.Name())
		dst := filepath.Join(c.stage, root.LogsDir, f.Name())
		if _, _, err := c.copySnapshot(src, dst, 256<<10, true); err != nil {
			c.L("  " + f.Name() + "：" + errText(err))
		}
	}
}

// Package entry routes hidden helper subcommands shared by the CLI and GUI executables.
package entry

import (
	"io"
	"os"

	"modavd/internal/emu"
	"modavd/internal/host"
)

// RouteHidden runs a hidden helper subcommand before normal flag parsing or root
// lookup. Both executables route these same arguments because either one can be
// selected as the helper process that host.StartOrphan re-runs.
//
// It returns handled=false for a normal command line.
func RouteHidden(args []string, stdout, stderr io.Writer) (handled bool, code int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case emu.SaveUserOrientationArg:
		return true, emu.RunSaveUserOrientation(args[1:], stderr)
	case host.SpawnHelperArg:
		f, ok := stdout.(*os.File)
		if !ok {
			f = os.Stdout
		}
		return true, host.SpawnHelperMain(args[1:], f)
	case emu.VulkanProbeArg:
		return true, emu.RunVulkanProbe(stdout)
	case emu.BootWatchArg:
		return true, emu.RunBootWatch(args[1:], stderr)
	case emu.BootOverlayArg:
		return true, emu.RunBootOverlay(args[1:], stderr)
	case emu.LogcatCaptureArg:
		return true, emu.RunLogcatCapture(args[1:], stderr)
	case emu.DiagnosticArchiveArg:
		return true, emu.RunDiagnosticArchive(args[1:], stderr)
	}
	return false, 0
}

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"modavd/internal/root"
)

// runKeymapCallback forwards the keymap editor's command line to the root's
// independent console CLI. The editor invokes the manager executable with
// "--root <root> keymap ..."; keeping this a process boundary lets the GUI be
// built without linking internal/cli just for this callback.
func runKeymapCallback(args []string) int {
	if len(args) < 4 || args[0] != "--root" || args[2] != "keymap" {
		return 2
	}
	r, err := root.Resolve(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	exe := filepath.Join(r.Dir, "tools", root.CurrentPlatform().CLI())
	cmd := exec.Command(exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "运行命令行 %s 失败：%v\n", exe, err)
		return 1
	}
	return 0
}

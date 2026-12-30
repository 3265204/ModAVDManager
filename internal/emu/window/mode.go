package window

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"modavd/internal/avd"
	"modavd/internal/errs"
)

// CheckNextDisplay mirrors NextDisplay's FrameRules.h. This is a window
// limit only. When attaching, prefer the live canvas over pending edits.
func CheckNextDisplay(in *avd.Instance, running bool) error {
	w, h, _ := in.Display(0)
	if running {
		if hw, err := avd.ReadIni(filepath.Join(in.Dir, "hardware-qemu.ini")); err == nil {
			x, _ := strconv.Atoi(hw.Value("hw.lcd.width"))
			y, _ := strconv.Atoi(hw.Value("hw.lcd.height"))
			if x > 0 && y > 0 {
				w, h = x, y
			}
		}
	}
	if w > 2400 || h > 2400 || w*h > 2592000 {
		return errs.Newf(errs.Unsupported, "macOS 窗口无法显示 %d×%d。请使用后台模式，或将每边设为不超过 2400 且总像素不超过 2592000，关机后再启动", w, h)
	}
	return nil
}

// ModeRequest is the caller's explicit mode of an already-running instance.
type ModeRequest struct {
	Window   bool
	Headless bool
}

// ClassicWindowed tells a windowed qemu from a headless one by its executable and command line: for -no-window the
// emulator starts the -headless build of qemu (main-emulator.cpp; on Linux and macOS both builds have the same name)
// and passes -no-window on to it.
func ClassicWindowed(name string, cmdline []string, cmdlineErr error) (windowed, known bool) {
	if strings.Contains(strings.ToLower(name), "-headless") {
		return false, true
	}
	if cmdlineErr != nil {
		return false, false
	}
	return !slices.Contains(cmdline, "-no-window"), true
}

// AdoptionConflict is the error of a start that would adopt instance i running the other way than opt asks for
// (windowed: how it runs now). Switching would take a restart, which nobody asked for: the caller shuts it down first.
func AdoptionConflict(i int, opt ModeRequest, windowed bool) error {
	switch {
	case opt.Window && !windowed:
		return errs.WithDetails(errs.Newf(errs.Busy, "实例 %d 正在后台运行，不能直接切换为带窗口运行", i).
			WithAdvice("请先正常关机，再用所需方式开机"), map[string]string{errs.Reason: "window_mismatch"})
	case opt.Headless && windowed:
		return errs.WithDetails(errs.Newf(errs.Busy, "实例 %d 正在窗口中运行，不能直接切换为后台运行", i).
			WithAdvice("请先正常关机，再用所需方式开机"), map[string]string{errs.Reason: "window_mismatch"})
	}
	return nil
}

//go:build windows

package emu

func (w *bootWatch) unexpectedQemuExit() bool {
	return w.ensure().UnexpectedQemuExit()
}

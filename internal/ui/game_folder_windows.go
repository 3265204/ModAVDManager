// Copyright 2026 jinghero. SPDX-License-Identifier: AGPL-3.0-or-later
package ui

import (
	"os"
	"runtime"
	"slices"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/win"
	"modavd/internal/windowrec"
)

// Use the same Windows folder picker for Wails and the browser fallback.
// The page must never be able to name a directory to run a program from.
func pickGameFolder(title string) (string, error) {
	failed := errs.New(errs.Internal, "无法打开模拟器目录选择窗口")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentOle1)
	if int32(hr) < 0 {
		return "", failed
	}
	defer procCoUninitialize.Call()

	// IFileOpenDialog inherits IFileDialog and IModalWindow.
	type dialog struct {
		vt *struct {
			query, addRef, release, show                                   uintptr
			fileTypes, typeIndex, getIndex, advise, unadvise               uintptr
			setOptions, getOptions, defaultFolder, folder, getFolder       uintptr
			selection, name, getName, setTitle, okLabel, nameLabel, result uintptr
		}
	}
	clsid, _ := windows.GUIDFromString("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}")
	iid, _ := windows.GUIDFromString("{D57C7288-D4AD-4768-BE02-9D969532D960}")
	var d *dialog
	hr, _, _ = modole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&clsid)), 0, 1,
		uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&d)))
	if int32(hr) < 0 || d == nil {
		return "", failed
	}
	p := uintptr(unsafe.Pointer(d))
	defer syscall.SyscallN(d.vt.release, p)
	const flags = 0x20 | 0x40 | 0x800 | 0x2000000 // PICKFOLDERS, FORCEFILESYSTEM, PATHMUSTEXIST, DONTADDTORECENT
	hr, _, _ = syscall.SyscallN(d.vt.setOptions, p, flags)
	if int32(hr) < 0 {
		return "", failed
	}
	label, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return "", failed
	}
	hr, _, _ = syscall.SyscallN(d.vt.setTitle, p, uintptr(unsafe.Pointer(label)))
	if int32(hr) < 0 {
		return "", failed
	}
	hr, _, _ = syscall.SyscallN(d.vt.show, p, managerWindowInFront())
	if uint32(hr) == 0x800704c7 { // HRESULT_FROM_WIN32(ERROR_CANCELLED)
		return "", nil
	}
	if int32(hr) < 0 {
		return "", failed
	}
	type shellItem struct {
		vt *struct{ query, addRef, release, bind, parent, displayName uintptr }
	}
	var item *shellItem
	hr, _, _ = syscall.SyscallN(d.vt.result, p, uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 || item == nil {
		return "", failed
	}
	q := uintptr(unsafe.Pointer(item))
	defer syscall.SyscallN(item.vt.release, q)
	var path *uint16
	const fileSystemPath = 0x80058000 // SIGDN_FILESYSPATH
	hr, _, _ = syscall.SyscallN(item.vt.displayName, q, fileSystemPath, uintptr(unsafe.Pointer(&path)))
	if int32(hr) < 0 || path == nil {
		return "", failed
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), nil
}

// managerWindowInFront is the manager's window while the user works in it, else 0. It belongs to a child process,
// and Windows gives the foreground to that one only: a dialog of ours without it as its owner can open behind it.
func managerWindowInFront() uintptr {
	hwnd := windows.GetForegroundWindow()
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == 0 {
		return 0
	}
	self, err := os.Executable()
	if err != nil {
		return 0
	}
	p, ok := host.FindProcess(pid)
	if !ok {
		return 0
	}
	if image, err := p.ImagePath(); err != nil || !windowrec.SamePath(image, self) {
		return 0
	}
	own, err := win.ProcessWindows(pid, wailsWindowClass)
	if err != nil || !slices.ContainsFunc(own, func(w win.EdgeWindow) bool { return w.HWND() == uintptr(hwnd) }) {
		return 0
	}
	return uintptr(hwnd)
}

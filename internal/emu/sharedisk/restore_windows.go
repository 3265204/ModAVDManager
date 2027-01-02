package sharedisk

import (
	"os"

	"golang.org/x/sys/windows"
	"modavd/internal/host"
)

// qemu-img check shares only reads. Even a writable image must be pinned
// read-only until the scan finishes. Deny writers and deletion throughout it.
func openRestored(path string, _ bool) (*os.File, error) { return host.OpenStableRead(path) }

// FlushFileBuffers requires write access. FILE_SHARE_READ prevents an
// in-place upgrade, so recheck the identity and change stamp
// of the new handle before changing any attributes.
func (f *restoredFile) prepareSeal() error {
	if !f.seal {
		return f.check()
	}
	path := f.file.Name()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err = f.file.Close(); err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	f.file = os.NewFile(uintptr(h), path)
	return f.check()
}

func restoreChange(f *os.File) string { return host.FileChangeStamp(f) }

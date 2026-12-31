package sharedisk

import (
	"os"

	"golang.org/x/sys/windows"
	"modavd/internal/host"
)

func singleFile(path string, fi os.FileInfo) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !os.SameFile(fi, now) {
		return false
	}
	var info windows.ByHandleFileInformation
	return windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info) == nil &&
		info.NumberOfLinks == 1 && info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}

func allocated(path string) (int64, error) {
	n, err := host.AllocatedFileBytes(path)
	return int64(n), err
}

// New object directories are published with a write-through move. Each
// individual file was already flushed and closed.
func syncDir(string) error { return nil }

func publishIndex(from, to string) error { return host.ReplaceFileDurable(from, to) }

func publish(from, to string) error {
	a, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(a, b, windows.MOVEFILE_WRITE_THROUGH)
}

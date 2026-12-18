// Package host selects the operating system implementation used by ModAVD.
// Windows calls internal/platform/win, macOS with cgo calls internal/platform/macos, and other
// builds expose the unsupported API. The platform packages do not call each other.
package host

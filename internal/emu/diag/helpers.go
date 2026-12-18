package diag

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/emu/contract"
	"modavd/internal/engine"
	"modavd/internal/host"
	"modavd/internal/logx"
	"modavd/internal/root"
)

// Service wires Manager primitives into the diagnostics, logcat, retention,
// crash archive, boot failure, shutdown recording, and clocksource operations.
type Service struct {
	Root             *root.Root
	Log              *logx.Logger
	ADB              *adb.Client
	Reader           *OperationalReader
	WithRuntime      func(*root.Root) *Service
	RequireWindows   func() error
	Instance         func(int) (*avd.Instance, error)
	StrictEngine     func(*avd.Instance) (engine.Spec, error)
	RequireFeature   func(engine.Spec, bool, string) error
	RequireNextSvcs  func(*avd.Instance, bool) error
	NextSvcsAvail    func(*avd.Instance) bool
	NextBufferScript func(bool) string
	LockPath         func(int, string) string
	LockHeld         func(int, string) bool
	Stopping         func(int) bool
	QemuOf           func(int) (host.Process, bool, error)
	FindQemu         func(int) (host.Process, bool, error)
	ReadBootRecord   func(int) (contract.BootRecord, bool)
	Shell            func(context.Context, int, string, time.Duration) adb.Result
	Su               func(context.Context, int, string, time.Duration) adb.Result
	ServerProcess    func() host.Process
}

func (s *Service) log() *logx.Logger {
	if s.Log != nil {
		return s.Log
	}
	return logx.Nop()
}

func (s *Service) serverProcess() host.Process {
	if s.ServerProcess != nil {
		return s.ServerProcess()
	}
	return PrivateServerProcess(s.Root)
}

func (s *Service) withRuntime(r *root.Root) *Service {
	if s.WithRuntime != nil {
		return s.WithRuntime(r)
	}
	c := *s
	c.Root = r
	return &c
}

func consolePortOfSerial(serial string) (int, bool) {
	rest, ok := strings.CutPrefix(serial, "emulator-")
	if !ok {
		return 0, false
	}
	port, err := strconv.Atoi(rest)
	return port, err == nil
}

func orText(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func tail(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxBytes {
		return s
	}
	return s[len(s)-maxBytes:]
}

func outputLines(s string) []string {
	return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func pyList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = "'" + s + "'"
	}
	return "[" + strings.Join(q, ", ") + "]"
}

func writeFileReplace(path string, b []byte, suffix string) error {
	tmp := path + "." + suffix + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

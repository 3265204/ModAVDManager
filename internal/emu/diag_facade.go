package emu

import (
	"context"
	"io"
	"time"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/diagnostics"
	emudiag "modavd/internal/emu/diag"
	"modavd/internal/host"
	"modavd/internal/logx"
	"modavd/internal/root"
)

// Thin facade forwarding diagnostics, logcat capture, log retention, crash
// archiving, boot failure capture, pre-shutdown recording, and clocksource
// diagnostics to internal/emu/diag.
const (
	LogcatCaptureArg         = emudiag.LogcatCaptureArg
	DiagnosticArchiveArg     = emudiag.DiagnosticArchiveArg
	logcatSegmentBytes       = emudiag.LogcatSegmentBytes
	capturePollInterval      = emudiag.CapturePollInterval
	bootDiagSuffix           = emudiag.BootDiagSuffix
	bootDiagTotal            = emudiag.BootDiagTotal
	bootDiagKeep             = emudiag.BootDiagKeep
	hgDownloadCommand        = emudiag.HGDownloadCommand
	hgDownloadService        = emudiag.HGDownloadService
	hgDownloadTimeout        = emudiag.HGDownloadTimeout
	shutdownKernelLogMax     = emudiag.ShutdownKernelLogMax
	shutdownKernelLogKeep    = emudiag.ShutdownKernelLogKeep
	shutdownKernelSuffix     = emudiag.ShutdownKernelSuffix
	shutdownKernelMinTime    = emudiag.ShutdownKernelMinTime
	gracefulWindowMin        = emudiag.GracefulWindowMin
	beforeShutdownMin        = emudiag.BeforeShutdownMin
	clocksourceScript        = emudiag.ClocksourceScript
	clocksourceTimeout       = emudiag.ClocksourceTimeout
	clocksourceKernelCommand = emudiag.ClocksourceKernelCommand
	clocksourceKernelTimeout = emudiag.ClocksourceKernelTimeout
	clocksourceKernelMax     = emudiag.ClocksourceKernelMax
	clocksourceMatchMax      = emudiag.ClocksourceMatchMax
	clocksourceKernelKeep    = emudiag.ClocksourceKernelKeep
	clocksourceSuffix        = emudiag.ClocksourceSuffix

	unlinkRemoved = emudiag.UnlinkRemoved
	unlinkFailed  = emudiag.UnlinkFailed
	unlinkGone    = emudiag.UnlinkGone

	emulatorLog = emudiag.EmulatorLog
	guestLog    = emudiag.GuestLog
	bridgeLog   = emudiag.BridgeLog
	failedBoot  = emudiag.FailedBoot
	crashDump   = emudiag.CrashDump
)

type (
	DiagnosticsCleanup     = emudiag.DiagnosticsCleanup
	DiagnosticsPreview     = emudiag.DiagnosticsPreview
	operationalDiagnostics = emudiag.OperationalReader
	captureState           = emudiag.CaptureState
	logcatWriter           = emudiag.LogcatWriter
	logFile                = emudiag.LogFile
	unlinkResult           = emudiag.UnlinkResult
	logKind                = emudiag.LogKind
	retainedLog            = emudiag.RetainedLog
	cleanupPlan            = emudiag.CleanupPlan
	crashScanState         = emudiag.CrashScanState
	crashSource            = emudiag.CrashSource
	crashParent            = emudiag.CrashParent
	bootDiagItem           = emudiag.BootDiagItem
	bootDiagRun            = emudiag.BootDiagRun
	hgDownload             = emudiag.HGDownload
	clocksourceRecord      = emudiag.ClocksourceRecord
)

// Test hooks kept in package emu and bridged live into internal/emu/diag.
var (
	errLogcatPresent           = emudiag.ErrLogcatPresent
	readOperationalDiagnostics = diagnostics.Read
	captureServerProcess       = (*Manager).privateServerProcess
	copyDiagnosticDump         = emudiag.CopyDiagnosticDump
	logcatListProcesses        = host.ListProcesses
	removeRetainedLog          = removeLog
	diagnosticDiskFree         = host.DiskFree
	bootDiagSelfProcess        = emudiag.BootDiagSelfProcess
	bootDiagNow                = time.Now
)

func init() {
	defaultCopy := copyDiagnosticDump
	defaultSelf := bootDiagSelfProcess
	emudiag.ReadOperationalDiagnostics = func(r *root.Root) (map[int]diagnostics.State, error) {
		return readOperationalDiagnostics(r)
	}
	emudiag.CopyDiagnosticDump = func(ctx context.Context, out io.Writer, in io.Reader, size int64) (int64, error) {
		if copyDiagnosticDump == nil {
			return defaultCopy(ctx, out, in, size)
		}
		return copyDiagnosticDump(ctx, out, in, size)
	}
	emudiag.LogcatListProcesses = func() ([]host.Process, error) { return logcatListProcesses() }
	emudiag.RemoveRetainedLog = func(f logFile, log *logx.Logger) unlinkResult { return removeRetainedLog(f, log) }
	emudiag.DiagnosticDiskFree = func(path string) (uint64, error) { return diagnosticDiskFree(path) }
	emudiag.BootDiagSelfProcess = func() (host.Process, bool) {
		if bootDiagSelfProcess == nil {
			return defaultSelf()
		}
		return bootDiagSelfProcess()
	}
	emudiag.BootDiagNow = func() time.Time { return bootDiagNow() }
}

func (m *Manager) diagService() *emudiag.Service {
	return &emudiag.Service{
		Root:             m.Root,
		Log:              m.Log,
		ADB:              m.ADB,
		Reader:           m.diagnosticReader,
		WithRuntime:      func(r *root.Root) *emudiag.Service { return m.withRuntime(r).diagService() },
		RequireWindows:   requireWindows,
		Instance:         m.instance,
		StrictEngine:     strictEngine,
		RequireFeature:   requireEngineFeature,
		RequireNextSvcs:  requireNextServices,
		NextSvcsAvail:    nextServicesAvailable,
		NextBufferScript: nextBufferScript,
		LockPath:         m.lockPath,
		LockHeld:         m.lockHeld,
		Stopping:         m.stopping,
		QemuOf:           m.qemuOf,
		FindQemu:         m.findQemu,
		ReadBootRecord:   m.readBootRecord,
		Shell:            m.shell,
		Su:               m.su,
		ServerProcess:    func() host.Process { return captureServerProcess(m) },
	}
}

func newDiagService(r *root.Root, log *logx.Logger) *emudiag.Service {
	return New(r, log).diagService()
}

func RunLogcatCapture(args []string, stderr io.Writer) int {
	return emudiag.RunLogcatCapture(args, stderr, newDiagService)
}

func runLogcatCapture(args []string, stderr io.Writer, limit int64) int {
	return emudiag.RunLogcatCaptureWithLimit(args, stderr, limit, newDiagService)
}

func RunDiagnosticArchive(args []string, stderr io.Writer) int {
	return emudiag.RunDiagnosticArchive(args, stderr, newDiagService)
}

func newLogcatWriter(dir string, i int, limit int64, prune func()) (*logcatWriter, error) {
	return emudiag.NewLogcatWriter(dir, i, limit, prune)
}

func captureLogcat(ctx context.Context, exe string, args, env []string, output io.Writer) error {
	return emudiag.CaptureLogcat(ctx, exe, args, env, output)
}

func captureLogcatStarted(ctx context.Context, exe string, args, env []string, output io.Writer, beforeStart func() error, started func(int) error) error {
	return emudiag.CaptureLogcatStarted(ctx, exe, args, env, output, beforeStart, started)
}

func captureRuntimeToken(r *root.Root) (string, error) { return emudiag.CaptureRuntimeToken(r) }
func captureRuntimeFromToken(r *root.Root, token string) (*root.Root, error) {
	return emudiag.CaptureRuntimeFromToken(r, token)
}
func capturePathMatches(a, b string) bool             { return emudiag.CapturePathMatches(a, b) }
func captureChildOf(client, helper host.Process) bool { return emudiag.CaptureChildOf(client, helper) }
func captureServerChanged(obs *host.Process, next host.Process) bool {
	return emudiag.CaptureServerChanged(obs, next)
}
func diagnosticLogcatArgs(server int, serial string, enabled bool) []string {
	return emudiag.DiagnosticLogcatArgs(server, serial, enabled)
}
func diagnosticBufferScript(enabled bool) string { return emudiag.DiagnosticBufferScript(enabled) }
func pruneLogDir(dir string, i, keep int, maxBytes int64, log *logx.Logger) (int, int64, error) {
	return emudiag.PruneLogDir(dir, i, keep, maxBytes, log)
}
func managedLogFiles(dir string) ([]logFile, error)      { return emudiag.ManagedLogFiles(dir) }
func isManagedLog(name string) bool                      { return emudiag.IsManagedLog(name) }
func sortLogFiles(files []logFile, desc bool)            { emudiag.SortLogFiles(files, desc) }
func removeLog(f logFile, log *logx.Logger) unlinkResult { return emudiag.RemoveLog(f, log) }
func fileInUse(path string) (busy, vanished bool)        { return emudiag.FileInUse(path) }
func logcatArgs(serverPort int, serial string) []string {
	return emudiag.LogcatArgs(serverPort, serial)
}
func logcatCmdlineMatches(cmdline []string, port, serial string) bool {
	return emudiag.LogcatCmdlineMatches(cmdline, port, serial)
}
func openLogFile(dir, prefix, suffix string) string { return emudiag.OpenLogFile(dir, prefix, suffix) }
func planCleanup(files []retainedLog, i, keep int, normalCap int64, states map[int]diagnostics.State, lowDisk bool, now time.Time) cleanupPlan {
	return emudiag.PlanCleanup(files, i, keep, normalCap, states, lowDisk, now)
}
func applyCleanup(plan cleanupPlan, log *logx.Logger) (int, int64, error) {
	return emudiag.ApplyCleanup(plan, log)
}
func diagnosticCrashSources(since, through time.Time) ([]crashSource, error) {
	return emudiag.DiagnosticCrashSources(since, through)
}
func bootFailed(ctx context.Context, err error) bool { return emudiag.BootFailed(ctx, err) }
func beforeShutdownBudget(elapsed time.Duration) time.Duration {
	return emudiag.BeforeShutdownBudget(elapsed)
}
func beforeShutdown(ctx context.Context, log *logx.Logger, i int, elapsed time.Duration, step func(budget time.Duration)) error {
	return emudiag.BeforeShutdown(ctx, log, i, elapsed, step)
}
func parseHGDownloads(out string) ([]hgDownload, bool) { return emudiag.ParseHGDownloads(out) }
func parseClocksource(out string) (string, string, string, bool) {
	return emudiag.ParseClocksource(out)
}

func (m *Manager) diagnosticPolicy(i int) diagnostics.State {
	return m.diagService().DiagnosticPolicy(i)
}
func (m *Manager) readDiagnosticPolicy(i int) (diagnostics.State, error) {
	return m.diagService().ReadDiagnosticPolicy(i)
}
func (m *Manager) PreviewDiagnostics(ctx context.Context, i int) (*DiagnosticsPreview, error) {
	return m.diagService().PreviewDiagnostics(ctx, i)
}
func (m *Manager) SetDiagnostics(ctx context.Context, i int, enabled bool) (*DiagnosticsCleanup, error) {
	return m.diagService().SetDiagnostics(ctx, i, enabled)
}
func (m *Manager) persistDiagnostics(ctx context.Context, i int, enabled bool) (*DiagnosticsCleanup, error) {
	return m.diagService().PersistDiagnostics(ctx, i, enabled)
}
func (m *Manager) applyDiagnosticGuest(ctx context.Context, i int) (bool, error) {
	return m.diagService().ApplyDiagnosticGuest(ctx, i)
}
func (m *Manager) nextDiagnosticsAvailable(in *avd.Instance, q *host.Process) bool {
	return m.diagService().NextDiagnosticsAvailable(in, q)
}
func (m *Manager) captureStatePath(i int) string { return m.diagService().CaptureStatePath(i) }
func (m *Manager) readCaptureState(i int) (captureState, error) {
	return m.diagService().ReadCaptureState(i)
}
func (m *Manager) writeCaptureState(i int, state captureState) error {
	return m.diagService().WriteCaptureState(i, state)
}
func (m *Manager) ownsCaptureHelper(i int, state captureState) bool {
	return m.diagService().OwnsCaptureHelper(i, state)
}
func (m *Manager) ownedCapture(i int, state captureState) (host.Process, bool) {
	return m.diagService().OwnedCapture(i, state)
}
func (m *Manager) findOwnedLogcatProcesses(serial string) ([]host.Process, error) {
	return m.diagService().FindOwnedLogcatProcesses(serial)
}
func (m *Manager) waitDiagnosticCapture(ctx context.Context, i int, timeout time.Duration) error {
	return m.diagService().WaitDiagnosticCapture(ctx, i, timeout)
}
func (m *Manager) pruneLogs(i int) { m.diagService().PruneLogs(i) }
func (m *Manager) findLogcatProcesses(serial string) ([]host.Process, error) {
	return m.diagService().FindLogcatProcesses(serial)
}
func (m *Manager) logcatStartGuard(i int) error { return m.diagService().LogcatStartGuard(i) }
func (m *Manager) ensureLogcat(ctx context.Context, i int) string {
	return m.diagService().EnsureLogcat(ctx, i)
}
func (m *Manager) logcatAfterReregister(serial string) {
	m.diagService().LogcatAfterReregister(serial)
}
func (m *Manager) privateServerProcess() host.Process { return emudiag.PrivateServerProcess(m.Root) }
func (m *Manager) retentionLock() (*host.FileLock, error) {
	return m.diagService().RetentionLock()
}
func (m *Manager) diagnosticCleanup(i int, previewOff bool) (cleanupPlan, error) {
	return m.diagService().DiagnosticCleanup(i, previewOff)
}
func (m *Manager) cleanupDiagnostics(ctx context.Context, i int) (int, int64, error) {
	return m.diagService().CleanupDiagnostics(ctx, i)
}
func (m *Manager) waitCrashArchiveStopped(ctx context.Context, i int) error {
	return m.diagService().WaitCrashArchiveStopped(ctx, i)
}
func (m *Manager) startDiagnosticArchive(i int) { m.diagService().StartDiagnosticArchive(i) }
func (m *Manager) crashScanPath(i int) string   { return m.diagService().CrashScanPath(i) }
func (m *Manager) archiveDiagnosticCrashes(ctx context.Context, i int, expected diagnostics.State, through time.Time) error {
	return m.diagService().ArchiveDiagnosticCrashes(ctx, i, expected, through)
}
func (m *Manager) copyAndPublishCrash(ctx context.Context, i int, expected diagnostics.State, source crashSource) error {
	return m.diagService().CopyAndPublishCrash(ctx, i, expected, source)
}
func (m *Manager) saveBootFailure(ctx context.Context, i int, err error, running bool) error {
	return m.diagService().SaveBootFailure(ctx, i, err, running)
}
func (m *Manager) collectBootFailure(i int, cause error) string {
	return m.diagService().CollectBootFailure(i, cause)
}
func (m *Manager) recordBeforeShutdown(i int, budget time.Duration, run func(command string, timeout time.Duration) adb.Result, now func() time.Time) {
	m.diagService().RecordBeforeShutdown(i, budget, run, now)
}
func (m *Manager) recordClocksource(ctx context.Context, inst *avd.Instance) {
	m.diagService().RecordClocksource(ctx, inst)
}
func (m *Manager) clocksourcePath(i int) string { return m.diagService().ClocksourcePath(i) }

func logTail(path string, n int) string { return emudiag.LogTail(path, n) }

func logTailFrom(path string, from int64, n int) string { return emudiag.LogTailFrom(path, from, n) }

func logSize(path string) int64 { return emudiag.LogSize(path) }

func fileContains(path, needle string) bool { return emudiag.FileContains(path, needle) }

func bootTimeoutError(i int, timeout time.Duration, logsDir, logPath string) error {
	return emudiag.BootTimeoutError(i, timeout, logsDir, logPath)
}

func emulatorExitedError(i int, code, logPath string) error {
	return emudiag.EmulatorExitedError(i, code, logPath)
}

func (m *Manager) newestEmulatorLog(i int, since time.Time) string {
	return emudiag.NewestEmulatorLog(m.Root.LogsDir(), i, since)
}

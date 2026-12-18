package emu

import (
	"context"
	"os"
	"time"

	"modavd/internal/avd"
	emudisk "modavd/internal/emu/disk"
	"modavd/internal/engine"
	"modavd/internal/host"
	"modavd/internal/instsettings"
	"modavd/internal/jsonord"
	"modavd/internal/root"
)

// Thin facade forwarding data-disk, compact, auto-grow, data-grow, auto-trim,
// and download-disk APIs to internal/emu/disk.
const (
	userdataOverlay            = emudisk.UserdataOverlay
	userdataBacking            = emudisk.UserdataBacking
	userdataCompactTmp         = emudisk.UserdataCompactTmp
	diskInfoTimeout            = emudisk.DiskInfoTimeout
	compactSpaceSlack          = emudisk.CompactSpaceSlack
	compactConverted           = emudisk.CompactConverted
	vdcDiscardMaxPath          = emudisk.VDCDiscardMaxPath
	nextDiscardProbe           = emudisk.NextDiscardProbe
	damagedDiskAdvice          = emudisk.DamagedDiskAdvice
	dataLowBytes               = emudisk.DataLowBytes
	dataLowPercent             = emudisk.DataLowPercent
	hostLowBytes               = emudisk.HostLowBytes
	dataSizeSlack              = emudisk.DataSizeSlack
	dataSpaceKey               = emudisk.DataSpaceKey
	dataStateLow               = emudisk.DataStateLow
	dataStateHostLow           = emudisk.DataStateHostLow
	dataSizeScript             = emudisk.DataSizeScript
	nextDataSizeRead           = emudisk.NextDataSizeRead
	nextDataMount              = emudisk.NextDataMount
	dataGrowMin                = emudisk.DataGrowMin
	guestPending               = emudisk.GuestPending
	guestPartial               = emudisk.GuestPartial
	guestFailed                = emudisk.GuestFailed
	guestLimited               = emudisk.GuestLimited
	nextBackupBytes            = emudisk.NextBackupBytes
	nextGrowthKey              = emudisk.NextGrowthKey
	nextGrowthUnsafe           = emudisk.NextGrowthUnsafe
	autoTrimInterval           = emudisk.AutoTrimInterval
	autoTrimTimeout            = emudisk.AutoTrimTimeout
	diskTrimAtKey              = emudisk.DiskTrimAtKey
	downloadDiskProbe          = emudisk.DownloadDiskProbe
	downloadDiskReleaseTimeout = emudisk.DownloadDiskReleaseTimeout
)

type (
	DiskTrimResult    = emudisk.TrimResult
	DiskInfoResult    = emudisk.InfoResult
	DiskFileInfo      = emudisk.FileInfo
	DiskDetailsResult = emudisk.DetailsResult
	DiskCompactResult = emudisk.CompactOutcome
	DataSpace         = emudisk.DataSpace
	dataSpaceRecord   = emudisk.DataSpaceRecord
	DataGrowth        = emudisk.DataGrowth
	dataSize          = emudisk.DataSize
	qcow2Header       = emudisk.Qcow2Header
	qemuImgCheck      = emudisk.QemuImgCheck
	qemuImgInfoResult = emudisk.QemuImgInfoResult
)

// Test hooks kept in package emu and bridged live into internal/emu/disk.
var (
	hostDiskFree        = host.DiskFree
	hostAllocated       = host.AllocatedFileBytes
	autoDiskPreviewMeta = (*root.Root).InstanceMeta
	volumeFileSystem    = host.VolumeFileSystem
	compactFileSystems  = emudisk.CompactFileSystems
)

func init() {
	emudisk.HostDiskFree = func(path string) (uint64, error) { return hostDiskFree(path) }
	emudisk.HostAllocated = func(path string) (uint64, error) { return hostAllocated(path) }
	emudisk.AutoDiskPreviewMeta = func(r *root.Root, i int) *jsonord.Obj { return autoDiskPreviewMeta(r, i) }
	emudisk.VolumeFileSystem = func(path string) (string, error) { return volumeFileSystem(path) }
}

func gib(b int64) string                                      { return emudisk.GiB(b) }
func dirHasEntries(path string) bool                          { return emudisk.DirHasEntries(path) }
func diskToolRefusal(i int, k engine.Kind, what string) error { return emudisk.ToolRefusal(i, k, what) }
func checkCompactOverlayLinks(path string, st os.FileInfo) error {
	return emudisk.CheckCompactOverlayLinks(path, st)
}
func qemuImgFail(stdout, stderr []byte) string                { return emudisk.QemuImgFail(stdout, stderr) }
func syncFile(path string) error                              { return emudisk.SyncFile(path) }
func requireCompactFS(overlay string) error                   { return emudisk.RequireCompactFS(overlay) }
func readQcow2Header(path string) (qcow2Header, error)        { return emudisk.ReadQcow2Header(path) }
func parseQcow2Header(b []byte) (qcow2Header, error)          { return emudisk.ParseQcow2Header(b) }
func parseQemuImgCheck(out []byte) (qemuImgCheck, error)      { return emudisk.ParseQemuImgCheck(out) }
func decodeQemuImgInfo(so []byte) (*qemuImgInfoResult, error) { return emudisk.DecodeQemuImgInfo(so) }
func reclaimable(onDisk, allocated int64) int64               { return emudisk.Reclaimable(onDisk, allocated) }
func compactHostBytes(path string) (int64, error)             { return emudisk.CompactHostBytes(path) }
func compactRequiredSpace(allocated int64) (int64, error) {
	return emudisk.CompactRequiredSpace(allocated)
}
func compactWritten(tmp string, total int64) int { return emudisk.CompactWritten(tmp, total) }
func compactTempPath(in *avd.Instance, spec engine.Spec) string {
	return emudisk.CompactTempPath(in, spec)
}
func trustedNextGrowthDir(dir, want string) bool          { return emudisk.TrustedNextGrowthDir(dir, want) }
func nextDiskHeader(in *avd.Instance) (qcow2Header, bool) { return emudisk.NextDiskHeader(in) }
func nextGrowthStatus(in *avd.Instance, meta *jsonord.Obj, startHeld bool, actual int64) *DataGrowth {
	return emudisk.NextGrowthStatus(in, meta, startHeld, actual)
}
func setNextGrowth(meta *jsonord.Obj, gb int, actual int64, state, detail string, guest dataSize) {
	emudisk.SetNextGrowth(meta, gb, actual, state, detail, guest)
}
func readDataSpace(meta *jsonord.Obj) (dataSpaceRecord, bool) { return emudisk.ReadDataSpace(meta) }
func dataSpaceInfo(i int, meta *jsonord.Obj, current int, hostFree int64) DataSpace {
	return emudisk.DataSpaceInfo(i, meta, current, hostFree)
}
func hostDataBytes(dir string, kind engine.Kind) int64 { return emudisk.HostDataBytes(dir, kind) }
func withoutAutoTrim(ctx context.Context) context.Context {
	return emudisk.WithoutAutoTrim(ctx)
}
func downloadDiskReleaseCommand() string { return emudisk.DownloadDiskReleaseCommand() }

func (m *Manager) diskService() *emudisk.Service {
	return &emudisk.Service{
		Root:                  m.Root,
		Log:                   m.Log,
		RequireLifecycle:      requireLifecycle,
		Instance:              m.instance,
		StrictEngine:          strictEngine,
		RequireDiskEngine:     requireDiskEngine,
		RequireDiskInfoEngine: requireDiskInfoEngine,
		LockPath:              m.lockPath,
		CompactBusy:           m.compactBusy,
		TryOperationLock:      m.tryOperationLock,
		QemuRunning: func(i int) (bool, error) {
			_, running, err := m.qemuOf(i)
			return running, err
		},
		BootCompleted:   m.bootCompleted,
		Shell:           m.shell,
		Su:              m.su,
		PushGuestScript: m.pushGuestScript,
		CreateBoot:      m.creationAttempt().IsCreating,
		BridgeWanted:    m.bridgeWanted,
	}
}

func (m *Manager) runQemuImg(ctx context.Context, timeout time.Duration, args ...string) (stdout, stderr []byte, code int, err error) {
	return m.diskService().RunQemuImg(ctx, timeout, args...)
}

func (m *Manager) qemuImgInfo(ctx context.Context, image string) (*qemuImgInfoResult, error) {
	return m.diskService().QemuImgInfo(ctx, image)
}

func (m *Manager) runQemuImgCheck(ctx context.Context, image string) (out []byte, failure string, err error) {
	return m.diskService().RunQemuImgCheck(ctx, image)
}

func (m *Manager) lockInstanceForCompact(i int) (func(), error) {
	return m.diskService().LockInstanceForCompact(i)
}

func (m *Manager) compareEqual(ctx context.Context, a, b string) (bool, error) {
	return m.diskService().CompareEqual(ctx, a, b)
}

func (m *Manager) writeDiskTrimAt(ctx context.Context, i int, unix int64) error {
	return m.diskService().WriteDiskTrimAt(ctx, i, unix)
}

func (m *Manager) skipDiskStep(in *avd.Instance, op func(engine.DiskOps) bool, what string) bool {
	return m.diskService().SkipStep(in, op, what)
}

func (m *Manager) DiskTrim(ctx context.Context, i int) (*DiskTrimResult, error) {
	return m.diskService().Trim(ctx, i)
}

func (m *Manager) DiskInfo(ctx context.Context, i int) (*DiskInfoResult, error) {
	return m.diskService().Info(ctx, i)
}

func (m *Manager) DiskDetails(ctx context.Context, i int) (*DiskDetailsResult, error) {
	return m.diskService().Details(ctx, i)
}

func (m *Manager) DiskCompact(ctx context.Context, i int) (*DiskCompactResult, error) {
	return m.diskService().Compact(ctx, i, nil)
}

func (m *Manager) diskCompact(ctx context.Context, i int, progress func(Progress)) (*DiskCompactResult, error) {
	return m.diskService().Compact(ctx, i, progress)
}

func (m *Manager) applyAutoDisk(i int) { m.diskService().ApplyAutoDisk(i) }

func (m *Manager) checkDataSpace(ctx context.Context, i int) {
	m.diskService().CheckDataSpace(ctx, i)
}

func (m *Manager) growData(ctx context.Context, i int) (dataSize, bool, bool) {
	return m.diskService().GrowData(ctx, i)
}

func (m *Manager) recordDataSpace(i int, size dataSize, behind bool) {
	m.diskService().RecordDataSpace(i, size, behind)
}

func (m *Manager) updateNextGrowth(ctx context.Context, i int, spec engine.Spec, opt avd.UpdateOptions) (map[string]any, error) {
	return m.diskService().UpdateNextGrowth(ctx, i, spec, opt)
}

func (m *Manager) clearInterruptedNextGrow(in *avd.Instance, spec engine.Spec) error {
	return m.diskService().ClearInterruptedNextGrow(in, spec)
}

func (m *Manager) prepareNextDataDisk(ctx context.Context, i int, spec engine.Spec) error {
	return m.diskService().PrepareNextDataDisk(ctx, i, spec)
}

func (m *Manager) autoTrim(ctx context.Context, i int, mode bootSetup) {
	m.diskService().AutoTrim(ctx, i, mode == setupAdopted)
}

func (m *Manager) autoTrimSkipped(i int, firstBoot bool) bool {
	return m.diskService().AutoTrimSkipped(i, firstBoot)
}

func (m *Manager) tryAutoTrim(ctx context.Context, i int, afterBridge bool) {
	m.diskService().TryAutoTrim(ctx, i, afterBridge)
}

func (m *Manager) setupDownloadDisk(ctx context.Context, i int, settings instsettings.Settings) error {
	return m.diskService().SetupDownloadDisk(ctx, i, settings)
}

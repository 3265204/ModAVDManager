package emu

import (
	"context"
	"errors"
	"fmt"

	"modavd/internal/emu/contract"
	"modavd/internal/emu/hostlaunch"
	"modavd/internal/emu/runtimeproc"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"modavd/internal/avd"
	"modavd/internal/emu/precheck"
	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/host"
	"modavd/internal/instsettings"
	"modavd/internal/keymap"
	"modavd/internal/root"
)

// adbServerStartTimeout is how long a launch waits for the private server (AUTO-MAS ensure_adb_server default).
const adbServerStartTimeout = 20 * time.Second

const balloonDevice = "virtio-balloon-pci,free-page-reporting=on"

// buildLaunchArgs is the emulator.exe argument list: AUTO-MAS build_launch_args item for item, then no netsim (each
// switch was verified on real instances; the long reasons for AUTO-MAS's switches are in its docstring):
//   - cold boot (-no-snapshot), like MAS does with LDPlayer / MuMu every round;
//   - no boot animation (-no-boot-anim) without a window, and on Windows with one too: there the manager's boot
//     cover hides the window until the boot is done (overlay.go), so nobody sees it, and without it the boot
//     completes 1–2.5 s sooner (12-11, a windowed 4-core instance: 27.3–28.7 -> 26.2 s until start returns). The
//     cover is Windows only (overlay_other.go), so a window elsewhere keeps the animation as its only sign of
//     progress (skipBootAnim);
//   - -audio none and -feature -VirtioSndCard: no host sound and no guest sound card (the image's virtio-snd ignores
//     hw.audio*); qemu CPU on the 1999 main screen 147% -> 104%. Both are left out only for a boot that gets sound
//     (o.sound): the instance's sound mode (avd.SoundModeMeta; ModAVD/ModAVD#226, #373) is "always", or "window"
//     and this boot has the window; the emulator shows its volume button exactly when it was not started with
//     -audio none;
//   - -save-path: the folder the emulator's screenshot button saves to (o.savePath, hostlaunch.ScreenshotSavePath;
//     ModAVD/ModAVD#231); left out when empty, and the emulator keeps its own default;
//   - -memory: the instance's own setting (avd.MemoryFor), hw.ramSize is left alone;
//   - the Windows balloon (free page reporting) is on; QuickbootFileBacked has to be off for it, or the guest RAM is
//     a file mapping whose pages qemu cannot drop;
//   - VulkanBatchedDescriptorSetUpdate: without it Endfield's render thread spent 67.5% in synchronous
//     vkAllocateDescriptorSets round trips;
//   - disk write-through: the guest sends no flushes, yet a hard kill keeps what was written (nobarrier broke 3/3
//     AVDs, this 6/6 survived). Everything after -qemu belongs to QEMU, so it comes last;
//   - no netsim (-WiFiPacketStream, -BluetoothEmulation, -Uwb): all emulators of a Windows user share one netsimd
//     (found in TMPDIR, else %LOCALAPPDATA%\Temp), and once it wedges no instance on the machine boots (ModAVDManager
//     #32). Wi-Fi then comes from the emulator's own hostapd and slirp, where it falls back when netsim is unreachable;
//     no Bluetooth, which the first boot turns off anyway. Uwb is on in the SDK defaults, only the image keeps it off.
//
// qemuExtra comes last, still inside the -qemu part: the manager's own QEMU arguments (hostlaunch.SyncIOArgs).
//
// On Windows the guest kernel also gets tsc=nowatchdog (tscNoWatchdogArgs).
//
// The window is not an instance option: it is decided at boot by whoever starts it.
func buildLaunchArgs(avdName string, console, memoryMB int, o launchOptions, qemuExtra ...string) []string {
	args := []string{
		"-avd", avdName,
		"-no-snapshot",
		"-gpu", "host",
		"-ports", fmt.Sprintf("%d,%d", console, console+1),
		"-grpc", strconv.Itoa(console + 2),
		"-grpc-use-token",
	}
	if !o.sound {
		args = append(args, "-audio", "none")
	}
	args = append(args, "-memory", strconv.Itoa(memoryMB))
	if o.savePath != "" {
		args = append(args, "-save-path", o.savePath)
	}
	if o.headless {
		args = append(args, "-no-window")
	}
	if skipBootAnim(o.headless, root.CurrentPlatform().Windows()) {
		args = append(args, "-no-boot-anim")
	}
	if p := root.CurrentPlatform(); p.MirrorOS == "macos" && p.GuestABI == "arm64-v8a" {
		// API35 uses guest ANGLE over Vulkan/MoltenVK for GLES3.1 on Apple
		// Silicon. -gpu host alone selects the older host GLES translation path.
		args = append(args, "-feature", "GuestAngle,Vulkan")
	}
	args = append(args, "-feature", "-QuickbootFileBacked")
	if !o.sound {
		args = append(args, "-feature", "-VirtioSndCard")
	}
	args = append(args,
		"-feature", "VulkanBatchedDescriptorSetUpdate",
		"-feature", "-WiFiPacketStream",
		"-feature", "-BluetoothEmulation",
		"-feature", "-Uwb",
		"-qemu",
		"-global", "virtio-blk-device.write-cache=off",
		"-global", "virtio-blk-device.config-wce=off",
	)
	// Google's stock QEMU does not implement ModAVD's custom balloon property.
	if root.CurrentPlatform().Windows() {
		args = append(args, "-device", balloonDevice)
	}
	if root.CurrentPlatform().MirrorOS == "win" {
		args = append(args, tscNoWatchdogArgs...)
	}
	return append(args, qemuExtra...)
}

// skipBootAnim: the boot animation is left out without a window, and with one where the boot cover hides it (Windows).
func skipBootAnim(headless, bootCover bool) bool { return headless || bootCover }

// launchOptions are the per-boot choices of buildLaunchArgs. The zero value is a windowed boot without sound or
// screenshot folder.
type launchOptions struct {
	nextPlay      bool
	nextRamdisk   string
	nextServiceID string
	nextBalloon   bool   // enable free page reporting on this Next boot
	headless      bool   // no window
	sound         bool   // this boot gets host sound and a guest sound card (avd.SoundMode.Card)
	savePath      string // -save-path; "" leaves it out
	gpuMode       string // config.ini hw.gpu.mode; only the new engine reads it (nextGPU)
}

// tscNoWatchdogArgs keeps the guest on the TSC clocksource for the whole run (ModAVD/ModAVD#110). WHPX gives the
// guest no kvm-clock, so when the kernel's clocksource watchdog drops the TSC the only clock left is the HPET, which
// QEMU emulates: every clock read exits to the host. The watchdog compares the TSC against that HPET and gives up on
// the TSC when an HPET read is slow three times in a row ("hpet read-back delay ..., attempt 3, marking unstable"),
// which a busy host eventually causes. On a production instance it happened after 13.8 hours; from then on
// Arknights' render thread spent 72% of its time in read_hpet and the game fell to about 5 fps until the next cold
// boot. tsc=nowatchdog only takes the TSC out of the watchdog; the boot-time TSC synchronization check still runs, so
// vCPUs whose TSCs really differ are still caught (unlike tsc=reliable, which skips that check too). "-append" after
// -qemu is merged into the kernel command line by the emulator, not passed on to QEMU as a replacement.
var tscNoWatchdogArgs = []string{"-append", "tsc=nowatchdog"}

// launchPlan is what prepareLaunch settled before emulator.exe is started.
type launchPlan struct {
	engine       engine.Kind
	args         []string
	env          []string // added to emulatorEnv: KeepGuestTimeZoneEnv (regionalLaunch), modavd.toml's (EmulatorEnv), the keymap's
	logPath      string
	memoryMB     int
	nextServices *nextServiceExpect // snapshot of the rooted Next launch, not its later settings
}

// prepareLaunch is AUTO-MAS _launch up to the Popen: the root's ports, components, another root's instance on our
// ports, host checks against the memory -memory will get, then launchPlanFor. Errors stop the start.
func (m *Manager) prepareLaunch(ctx context.Context, inst *avd.Instance, settings instsettings.Settings, window bool,
	kernelSURamdisk ...string) (*launchPlan, error) {
	i := inst.Index
	// One strict engine read for the whole boot path: an unknown engine is
	// refused before ports, files, overlays or state are touched, and every
	// step below uses this result instead of judging inst.Engine again.
	spec, err := strictEngine(inst)
	if err != nil {
		return nil, err
	}
	k := spec.Kind
	// mas-avd.json's portBase and adb server ports (root.CheckPorts): nothing is started on ports that are not this
	// root's to use. Every boot comes through here: start, create's setup, the bridge's cold boot.
	if err := m.Root.CheckPorts(); err != nil {
		return nil, err
	}
	if err := m.prepareBridgeBackings(ctx, inst); err != nil {
		return nil, err
	}
	if missing := precheck.MissingFor(m.Root, k); len(missing) > 0 {
		return nil, m.Root.MissingErrorFor(string(k), missing)
	}
	ports := m.Root.Ports()
	// The same-numbered instance of another root without a port plan of its own (production D:\ModAVD next to a test
	// root that sets no portBase) runs on exactly our ports. Said before the host checks, which would otherwise fail
	// first with a message that does not name the real cause.
	if p, where, found := m.otherRootInstance(ports, i); found {
		return nil, runtimeproc.OtherRootBusy(i, p, where)
	}
	nextGrow := k == engine.Next && inst.NextPlay() && settings.NextKernelSU != "off" && spec.Disk.Grow
	if err := m.precheckBeforeLaunch(ctx, k, func() CheckItem {
		return m.launchDiskItem(inst, spec)
	}); err != nil {
		return nil, err
	}
	// Classic grows its own image at launch. Next only reads the size on first creation;
	// an existing disk needs a checked offline rewrite before handing it to the launcher.
	if k == engine.Next {
		if nextGrow {
			m.applyAutoDisk(i)
			if err := m.prepareNextDataDisk(ctx, i, spec); err != nil {
				return nil, errs.Wrap(errs.CodeOf(err), err, "新引擎数据盘扩容失败："+err.Error())
			}
		}
	} else {
		m.applyAutoDisk(i)
	}
	// -memory is the instance's own setting, not one guessed per game
	var memoryMB int
	if k == engine.Next {
		meta, err := m.Root.ReadInstanceMeta(i)
		if err != nil {
			return nil, err
		}
		memoryMB = avd.NextMemoryMB(meta)
	} else {
		memoryMB = avd.MemoryFor(m.Root, i)
	}
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}
	return m.launchPlanFor(ctx, inst, settings, memoryMB, window, kernelSURamdisk...)
}

// launchPlanFor is the rest of prepareLaunch, once the checks passed: the instance's ports in the root's plan (free?),
// the private adb server, the selected display preset, old logs, the log file name, the emulator's arguments and the
// variables settings (the instance's modavd.toml) adds to its environment.
func (m *Manager) launchPlanFor(ctx context.Context, inst *avd.Instance, settings instsettings.Settings, memoryMB int, window bool,
	kernelSURamdisk ...string) (*launchPlan, error) {
	i := inst.Index
	// The strict engine read again: callers outside prepareLaunch (tests, the
	// bridge's own plan) must not be able to launch an unknown engine either.
	spec, err := strictEngine(inst)
	if err != nil {
		return nil, err
	}
	k := spec.Kind
	if k == engine.Next {
		if err := inst.CheckNextResources(memoryMB); err != nil {
			return nil, err
		}
	}
	var ramdisk, serviceID string
	var nextServices *nextServiceExpect
	if inst.NextPlay() {
		profile, err := m.readNextServices(i)
		if err != nil {
			return nil, err
		}
		if settings.NextKernelSU == "off" && len(profile.proxy) != 0 {
			return nil, errs.New(errs.NotReady, "按应用代理已开启，请先开启 KernelSU 或关闭按应用代理再启动实例")
		}
		if settings.NextKernelSU != "off" {
			serviceID = profile.id()
			expect := profile.expect()
			nextServices = &expect
		}
	}
	if inst.NextPlay() && settings.NextKernelSU != "off" {
		ramdisk, err = m.nextRamdisk()
		if err != nil {
			return nil, err
		}
	}
	port := m.Root.Ports().Console(i)
	busy, err := host.BusyPorts([]int{port, port + 1, port + 2})
	if err != nil {
		return nil, errs.Wrap(errs.Internal, err, fmt.Sprintf("ModAVD 实例 %d 读不出系统的 TCP 监听表: %v", i, err))
	}
	if len(busy) > 0 {
		return nil, errs.WithDetails(errs.Newf(errs.Busy, "ModAVD 实例 %d 要用的端口 %s 已被占用，请先关闭占用它们的程序",
			i, joinInts(busy, ", ")), map[string]string{errs.Reason: "port_in_use"})
	}

	// The emulator registers with the private server once, at the end of its boot: it has to be up first.
	if ok, err := m.ADB.EnsureServer(ctx, adbServerStartTimeout); err != nil {
		return nil, err
	} else if !ok {
		m.Log.Warnf("私有 adb server（端口 %d）%.0f 秒内没起来，照常开机", m.Root.AdbServerPort(),
			adbServerStartTimeout.Seconds())
	}
	if err := ctxErr(ctx); err != nil {
		return nil, err
	}

	wrote, err := avd.ApplyDisplay(m.Root, i)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) {
			return nil, e
		}
		return nil, errs.Wrap(errs.Internal, err, fmt.Sprintf("实例 %d 写显示设置（config.ini）失败: %v", i, err))
	}
	if wrote {
		// Display normalizes the config read before the write the same way ApplyDisplay did
		w, h, dpi := inst.Display(avd.DPIMeta(m.Root.InstanceMeta(i)))
		m.Log.Infof("实例 %d 显示设为 %d×%d、DPI %d、不显示导航栏（已写入 config.ini）", i, w, h, dpi)
	}
	if k == engine.Classic {
		// ModAVD/ModAVD#286: a frame rate from before the three steps (36, 45 ...) is taken to its step now. A failure
		// only means this boot runs at the old rate: said, not stopping the start.
		if from, to, wrote, err := avd.ApplyFPS(m.Root, i); err != nil {
			m.Log.Warnf("实例 %d 的帧率没能调整到 15 / 30 / 60 中的一档（config.ini 里是 %d），这次照原样开机: %v", i, from, err)
		} else if wrote {
			m.Log.Infof("实例 %d 的%s，已写入 config.ini", i, avd.FPSAdjusted(from, to))
		}
	}
	if k == engine.Next {
		// The emulator reads config.ini's hw.lcd.vsync as it is: an unusable saved rate (the settings page already asks for a
		// repair) is written as 60 for this boot, nothing else is touched. A failure only leaves the old value behind.
		if from, wrote, err := avd.ApplyNextFPS(m.Root, i); err != nil {
			m.Log.Warnf("实例 %d 的帧率（config.ini 里是 %q）没能改成 60，这次照原样开机: %v", i, from, err)
		} else if wrote {
			m.Log.Warnf("实例 %d config.ini 里的帧率 %q 不可用，这次按 60 开机，已写入 config.ini", i, from)
		}
	}

	headless := !window
	// ModAVD/ModAVD#373: the sound mode and the way this boot runs decide whether it gets a sound card; config.ini's
	// hw.audio* say the same. A failed write only leaves those keys behind (the arguments are the real switch).
	soundMode := avd.SoundModeMeta(m.Root.InstanceMeta(i))
	sound := soundMode.Card(headless)
	if _, err := avd.ApplySound(m.Root, i, sound); err != nil {
		m.Log.Warnf("实例 %d 的声音设置没能写进 config.ini，这次照样按开机参数开机: %v", i, err)
	}
	o := launchOptions{headless: headless, sound: sound, savePath: hostlaunch.ScreenshotSavePath(m.Log, picturesDir),
		gpuMode: inst.Config.Value("hw.gpu.mode")}
	o.nextRamdisk = ramdisk
	o.nextServiceID = serviceID
	span := bootTiming(ctx).Begin("balloon-launch-plan")
	o.nextBalloon = m.nextBalloonEnabled(settings, ramdisk)
	if o.nextBalloon {
		span.End("configured")
	} else {
		span.End("omitted")
	}
	args, err := launchArgsFor(k, inst, port, memoryMB, o, m.qemuPassthroughArgs(k, inst, settings)...)
	if err != nil {
		return nil, err
	}
	// Both engines get regionalLaunch: it writes this boot's language/time-zone
	// receipts, which the after-boot setup consumes (applyRegional, applyZoneOnce),
	// and returns the -timezone argument. Keep launcher options before -qemu.
	regionalArgs, regionalEnv, err := m.regionalLaunch(i)
	if err != nil {
		return nil, err
	}
	args = insertLauncherArgs(args, regionalArgs...)
	if k != engine.Next {
		if len(kernelSURamdisk) > 0 && kernelSURamdisk[0] != "" {
			args = insertLauncherArgs(args, "-ramdisk", kernelSURamdisk[0])
		} else if ksuArgs := m.kernelSULaunchArgsFor(inst); len(ksuArgs) > 0 {
			args = insertLauncherArgs(args, ksuArgs...)
		}
	}
	m.pruneLogs(i)
	logPath, err := hostlaunch.LogPath(m.Root.LogsDir(), inst.Name)
	if err != nil {
		return nil, errs.Wrap(errs.Internal, err, "创建模拟器日志失败: "+err.Error())
	}

	mode := "带窗口"
	if headless {
		mode = "无头"
	}
	cpu := "?"
	if n, ok := inst.CPU(); ok {
		cpu = strconv.Itoa(n)
	}
	balloon := "气球开，"
	if !root.CurrentPlatform().Windows() {
		balloon = ""
	}
	card := "不带声卡"
	if sound {
		card = "带声卡"
	} else if soundMode == avd.SoundWindow {
		card = "不带声卡（声音只在带窗口时开启）"
	}
	// whpx_kernel_irqchip of modavd.toml (ModAVD/ModAVD#487, #491); ANDROID_EMU_WHPX_KERNEL_IRQCHIP set in modavd's own
	// environment is inherited as it is and adds nothing here. It is a classic qemu setting.
	var settingsEnv []string
	if k != engine.Next {
		settingsEnv = settings.EmulatorEnv(root.CurrentPlatform().Windows())
	}
	extra := ""
	if added := append(slices.Clone(regionalEnv), settingsEnv...); len(added) > 0 {
		extra = "，" + strings.Join(added, "，")
	}
	if k == engine.Next {
		// The new engine gets none of the classic sound/display switches
		// (it always runs without a window; the manager opens its own).
		audio := "带声卡"
		if !sound {
			audio = "不带声卡（-no-audio）"
		}
		m.Log.Infof("启动 ModAVD 实例 %d（新引擎，无头（-no-window），%d MB / %s 核，%s，ANDROID_EMU_VK_HIDE_REBAR=%s）: emulator %s",
			i, memoryMB, cpu, audio, hostlaunch.HideRebar, strings.Join(args, " "))
	} else {
		m.Log.Infof("启动 ModAVD 实例 %d（%s，%dp %d Hz，%d MB / %s 核，%s%s，ANDROID_EMU_VK_HIDE_REBAR=%s%s）: emulator %s",
			i, mode, inst.Resolution(), inst.FPS(), memoryMB, cpu, balloon, card, hostlaunch.HideRebar, extra, strings.Join(args, " "))
	}
	env := append(regionalEnv, settingsEnv...)
	return &launchPlan{engine: k, args: args, env: env, logPath: logPath, memoryMB: memoryMB, nextServices: nextServices}, nil
}

// Only the Play KernelSU module can load the guest driver. Even a
// pinned "on" cannot add a device the packaged QEMU does not support.
func (m *Manager) nextBalloonEnabled(settings instsettings.Settings, ramdisk string) bool {
	return ramdisk != "" && settings.NextBalloon == "on" && m.Root.NextBalloonSupported()
}

func insertLauncherArgs(args []string, extra ...string) []string {
	if at := slices.Index(args, "-qemu"); at >= 0 {
		return slices.Insert(args, at, extra...)
	}
	return append(args, extra...)
}

// qemuPassthroughArgs keeps the classic engine's synchronous-I/O globals
// and ACPI idle table out of Next's fixed device list. k comes from
// strictEngine, so an unknown engine never reaches the classic branch.
func (m *Manager) qemuPassthroughArgs(k engine.Kind, inst *avd.Instance, settings instsettings.Settings) []string {
	if k == engine.Next {
		return nil
	}
	return hostlaunch.SyncIOArgs(m.Root, m.Log, inst, settings.SyncIO)
}

// launchArgsFor is the per-engine dispatcher: the classic branch calls
// buildLaunchArgs unchanged, the new engine builds its list in launch_next.go.
// k comes from strictEngine; opsFor still keeps its nil check for the day a
// known engine has no ops yet.
func launchArgsFor(k engine.Kind, inst *avd.Instance, console, memoryMB int, o launchOptions, qemuExtra ...string) ([]string, error) {
	ops := opsFor(k)
	if ops == nil {
		return nil, errs.Newf(errs.Unsupported, "实例 %d 用的是未知引擎 %q，不能开机", inst.Index, k)
	}
	if k == engine.Next {
		o.nextPlay = inst.NextPlay()
	}
	return ops.LaunchArgs(inst.Name, console, memoryMB, o, qemuExtra...)
}

// startEmulator starts emulator.exe with StartOrphan (AUTO-MAS launch_emulator): never as our child, so whoever ends
// modavd's process tree (an MCP client disconnecting, a job object) cannot cut the guest's power. Output goes to
// plan.logPath, the working directory is the emulator's own.
func (m *Manager) startEmulator(ctx context.Context, i int, plan *launchPlan, newStop func() bool,
	spawn func(string, []string, host.StartOptions) (host.Process, error)) (host.Process, error) {
	cache := m.Root.ShaderCacheDir()
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return host.Process{}, errs.Wrap(errs.Internal, err, fmt.Sprintf("建着色器缓存目录 %s 失败: %v", cache, err))
	}
	if err := os.MkdirAll(filepath.Dir(plan.logPath), 0o755); err != nil {
		return host.Process{}, errs.Wrap(errs.Internal, err, fmt.Sprintf("建日志目录 %s 失败: %v",
			filepath.Dir(plan.logPath), err))
	}
	env := plan.env
	if root.CurrentPlatform().Windows() && !slices.Contains(plan.args, "-no-window") {
		// Keymap writes take this same lock and probe the running process.
		// Release it only after the launcher exists or its spawn has failed.
		lock, err := m.Root.LockInstanceConfig(i)
		if err != nil {
			return host.Process{}, err
		}
		defer lock.Unlock()
		if err := ctxErr(ctx); err != nil {
			return host.Process{}, err
		}
		target, err := m.Root.LaunchRuntime()
		if err != nil {
			return host.Process{}, err
		}
		m = m.withRuntime(target)
		attach, err := keymap.CheckLaunch(m.Root, i, m.Root.EmulatorExe())
		if err != nil {
			return host.Process{}, err
		}
		env = append(env, hostlaunch.KeymapEnv(m.Root, i, attach)...)
	}
	exe := launcherExe(m.Root, plan.engine)
	env, err := m.emulatorEnv(plan.engine, i, cache, env...)
	if err != nil {
		return host.Process{}, err
	}
	options := host.StartOptions{
		Dir:        filepath.Dir(exe),
		Env:        env,
		OutputPath: plan.logPath,
	}
	// Lock acquisition and reading the selected keymap can both take time.
	if newStop != nil && newStop() {
		return host.Process{}, errBootStopped
	}
	if err := ctxErr(ctx); err != nil {
		return host.Process{}, err
	}
	p, err := spawn(exe, plan.args, options)
	if err != nil {
		return host.Process{}, errs.Wrap(errs.LaunchFailed, err,
			fmt.Sprintf("ModAVD 实例 %d 启动失败（%s 没能运行）: %v", i, filepath.Base(exe), err))
	}
	return p, nil
}

func joinInts(v []int, sep string) string {
	s := make([]string, len(v))
	for k, n := range v {
		s[k] = strconv.Itoa(n)
	}
	return strings.Join(s, sep)
}

// outputLines splits like Python's str.splitlines for the separators adb output has (\r\n, \n, \r); no trailing
// empty element.
func outputLines(s string) []string {
	return contract.OutputLines(s)
}

func regularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// bootSettings binds the settings module to a Manager log and one instance.
func (m *Manager) bootSettings(inst *avd.Instance) instsettings.Settings {
	return instsettings.BootSettings(inst.Index, inst.Dir, inst.Engine, m.Log)
}

// Supply the selected root's existing ownership check and discovery layout.
func (m *Manager) otherRootInstance(plan root.PortPlan, i int) (host.Process, string, bool) {
	return runtimeproc.OtherRootInstance(plan, i, func(q host.Process) bool { return claimProcess(m.Root, i, q) }, func() string {
		kind, _ := instanceEngine(m.Root, i)
		return discoveryDirFor(m.Root, kind)
	})
}

func (m *Manager) emulatorEnv(k engine.Kind, i int, shaderCache string, extra ...string) ([]string, error) {
	return hostlaunch.Environment(m.Root, m.ADB.Env(), k, i, shaderCache, extra...)
}

// Tests supply a temporary Pictures directory without touching the real one.
var picturesDir = hostlaunch.PicturesDir

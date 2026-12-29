# Advanced settings and post-boot tuning

[简体中文](../zh/advanced.md) | **English** · [Back to README](../../README.en.md) · [Documentation](README.md)

This guide covers ADB port conventions, process and logging architecture, host scheduling optimizations, and manual `modavd.toml` switches for power users and developers. For everyday settings, see [Instance settings](instances.md).

## ADB and ports

These conventions match AUTO-MAS. Linux does not register instances with port `5037` by default (see the [Linux x64 guide](linux.md)).

### Servers and port allocation

| Purpose | `mas-avd.json` key | Default | Notes |
| --- | --- | --- | --- |
| Private ADB server | `adbServerPort` | `20050` | Used exclusively by `modavd` commands. |
| Script ADB server | `scriptAdbServerPort` | `20049` | Used by AUTO-MAS, MAA and scripts via `adb_address`. |
| Default ADB (`5037`) sharing | `shareDefaultAdbServer` | `true` (Win/macOS); `false` (Linux) | Only while a `5037` server is already running, the boot guardian registers online instances every 30 s as `emulator-<console port>` (never starts `5037`). |
| Instance port base | `portBase` | `20000` | For instance `i` (`0–9`, excluding `5`): console `base + 10×i`, ADB `+1`, gRPC `+2`. |

- **If the script ADB server is killed externally**: The boot guardian restarts it only if it was previously running and re-registers the instance as `emulator-<console port>`. Scripts should still ensure `modavd servers` is running and target devices explicitly with `-s <adb_address>`.
- **Isolating extra roots (`portBase`)**: Development or test roots can set a custom `portBase` (a multiple of `100` in `1100–49000`, excluding `5500`) together with custom `adbServerPort` and `scriptAdbServerPort` (neither `20049`/`20050` nor inside the `20000` instance range).
  - Shut down all instances before changing `portBase`. Do not register a root with a custom `portBase` in AUTO-MAS.
  - Legacy configurations using `5500` or `49100–65400` still allow status checks and shutdown, but block new starts (`invalid_argument`).

## Processes and logs

- **Detached process lifecycle**: The emulator, ADB servers and host logcat capture launch via an immediately exiting helper process. Stopping `modavd` (Ctrl+C or MCP disconnect) never terminates running emulators.
- **Vulkan overlay suppression (Windows)**: By default, launcher processes disable Vulkan capture/overlay layers from OBS, RTSS, Heybox, WeGame, Epic Online Services and Steam while keeping GPU selection intact.
  - Set `MODAVD_DISABLE_VULKAN_OVERLAYS=0` before launch to keep overlays for recording or debugging.
  - No switches are added if any of `ANDROID_EMU_RENDERDOC`, `VK_INSTANCE_LAYERS`, `VK_LOADER_LAYERS_ENABLE`, `VK_LOADER_LAYERS_ALLOW` or `VK_LOADER_LAYERS_DISABLE` is already set.
- **Host logcat capture**: A separate `modavd` process writes to `logs\logcat-mas_<i>-<time>.txt` and exits after qemu stops. Rotates on a newline every `256 MiB`; ordinary instances keep the newest 10 closed segments inside the root-wide `1 GiB` pool (see [Diagnostic mode](manager.md#diagnostic-mode) for extended limits).
- **Boot guardian**: Starts per booted instance outside the process tree and exits with qemu. Reapplies post-boot tuning and guest library patches if Android restarts internally, without launching a new emulator.
- **Concurrency locks**: Per-instance operations serialize via `<root>\avd\.mas_<i>.{start,boot,stop}.lock`; starts wait for prior starts/stops, while stop may interrupt a starting instance.

## Host scheduling and game optimizations

Unless noted otherwise, these optimizations target Windows.

| Mechanism | Platform | Behavior | Opt-out |
| --- | --- | --- | --- |
| Process priority | Windows | Sets qemu priority to Above Normal. | — |
| L3 cache pinning | Windows | Active only on asymmetric L3 CPUs (e.g. 7950X3D, Ryzen AI 300). Picks the CCD with the highest free share able to fit the instance's vCPUs (counting all running qemu processes host-wide). | — |
| Sync small-write I/O (`sync_io`) | Windows | Passes `-global virtio-blk-pci.ioeventfd=off` and a per-CPU-count ACPI idle table `modavd-cst.aml` (busy-waits up to 200 µs for disk I/O) without changing durability semantics. Falls back to `mas-idlepoll.sh` bounded by spare logical cores. | `sync_io = false` / `MODAVD_SYNC_IO=0` |
| Download disk (`download_disk`) | Windows | Mounts Arknights (official/Bilibili, latter untested) and Arknights: Endfield download folders onto `/data/local/tmp/modavd-dldisk/<short>/dl.img` (16 GB max sparse image), committing every 3 s so fsync-heavy downloads jump from ~`8–11 MiB/s` to ~`73–95 MiB/s` (up to ~6 GB peak overhead; skipped when <2 GB free). Crashes lose at most 3 s of download progress. | `download_disk = false` / `MODAVD_DL_DISK=0` |
| Resource watch (`resource_watch`) | Windows | Read-only watcher for `*.idx`, `hot_update_list.json` and `persistent_res_list.json` in Arknights' `Bundles`, logging changes and load errors to the guest log. | `resource_watch = false` / `MODAVD_RES_WATCH=0` |
| Launch prefetch (`launch_prefetch`) | Windows | Records up to 400 MiB of startup file ranges after 2 min of foreground play (stored in `/data/local/modavd-prefetch/`), replayed at low priority after boot (`start --launch` prefetches only the target app). On guests <3.5 GiB reserves 512 MiB and caps at 200 MiB; skips under high memory pressure or zram ≥ 90%. | `launch_prefetch = false` / `MODAVD_LAUNCH_PREFETCH=0` |
| Star Rail Vulkan preset | Windows | Pre-writes `vulkancaps.bin` and `customvulkancaps.bin` for Honkai: Star Rail (official/Bilibili, latter untested) when no display mode is chosen yet, preventing OpenGL ES startup crashes. Never modifies running games or user choices. | — |

## `modavd.toml`

Each instance folder contains `<root>\avd\mas_<i>.avd\modavd.toml` for advanced switches (mostly hand-edited; a few also have CLI/UI controls).

- **Defaults**: Omitting a key or setting `"auto"` follows the current release's recommendation; explicit `true`/`false`, `"on"`/`"off"`, or lists pin the setting. Copied on clone and removed on delete.
- **When read**: Once per start (changes apply next boot). Deleting the file resets everything to `auto`.
- **Precedence**: Valid non-`auto` environment variable > `modavd.toml` > built-in `auto` default.
- **Safety and privacy**: Syntax errors treat the whole file as `auto`; unknown keys or values ignore only that line with a warning and never block startup. Problem reports include only a sanitized effective-settings summary (the `captive_portal_https_url` URL is omitted from logs and summaries).

### Switch reference

| Section & key | Current `auto` | Environment variable | Scope & effect |
| --- | --- | --- | --- |
| `[emulator] whpx_kernel_irqchip` | Hand off to hypervisor (Win 10/11) | `ANDROID_EMU_WHPX_KERNEL_IRQCHIP` | Windows only. `auto`/`on` sets `2` (WHPX); `off` sets `0` (QEMU fallback). |
| `[emulator] sync_io` | `true` | `MODAVD_SYNC_IO` | Windows only. See [sync I/O](#host-scheduling-and-game-optimizations). |
| `[host] qos_boost` | `true` | `MODAVD_QOS_BOOST` | Windows only. Prevents Windows EcoQoS throttling of qemu. |
| `[host] data_prefetch` | `true` | `MODAVD_DATA_PREFETCH` | Windows only. Reads the first 2 GB of the data disk sequentially into host file cache at boot (skipped <4 GB free RAM). |
| `[guest] download_disk` | `true` | `MODAVD_DL_DISK` | Windows only. See [download disk](#host-scheduling-and-game-optimizations). |
| `[guest] resource_watch` | `true` | `MODAVD_RES_WATCH` | Windows only. See [resource watch](#host-scheduling-and-game-optimizations). |
| `[guest] launch_prefetch` | `true` | `MODAVD_LAUNCH_PREFETCH` | Windows only. See [launch prefetch](#host-scheduling-and-game-optimizations). |
| `[guest] bridge_games` | Onmyoji (7 channels), Ruyuan CN | `MODAVD_BRIDGE_GAMES` | Execution bridge package list; see below. |
| `[guest] ndk_fast_sigsegv` | Arknights (official, Bilibili) | `MODAVD_NDK_FAST_SIGSEGV` | Disables `accurate-sigsegv` for listed games; see below. |
| `[guest] ndk_direct_chain` | Arknights (official, Bilibili) | `MODAVD_NDK_DIRECT_CHAIN` | Enables direct block chaining for listed games; see below. |
| `[guest] gfx_watchdog_patch` | `true` | `MODAVD_GFX_WD_PATCH` | Classic x86_64. Patches `/vendor/lib64/libandroidemu.so` to drop gfxstream's watchdog thread (saves 1–5% of a core). |
| `[guest] ndk_table_patch` | `true` | `MODAVD_NDK_TABLE_PATCH` | x86_64. Shrinks ARM L2 translation tables to 1/4 (Classic: 128→32 MiB; Next API 37: 64→16 MiB, requires KernelSU). Disable if games jumping to unaligned addresses crash. |
| `[guest] bake_lib_patches` | `true` | `MODAVD_BAKE_LIB_PATCHES` | Classic x86_64 with bridge. Writes library patches into the instance overlay to skip mounting and zygote restart (~3 s faster boot). |
| `[guest] next_kernelsu` | `"on"` | — | Next Google Play only. Loads KernelSU at boot (`adb shell` root, no app root by default). Set `"off"` for stock boot. |
| `[guest] next_balloon` | `"on"` | — | Windows Next only (needs KernelSU and QEMU free-page reporting). Returns idle memory to host; `"off"` disables the balloon device. |
| `[guest] next_app_root` | `false` | — | Next only (needs KernelSU). Controls app root access (mirrors `modavd app-root`). |
| `[guest] captive_portal_https_url` | Leave guest setting alone | — | Custom Android HTTPS connectivity probe URL; see below. |

> [!NOTE]
> Boolean `MODAVD_*` env vars accept `1/0`, `on/off`, `true/false`, `yes/no` (case-insensitive) and `auto`. List env vars accept comma-separated package names, or `0` for an empty list.

### Game lists and guest library patches

A custom list **completely replaces** the recommended list—include defaults you still want active. Package names allow letters, digits, underscores and dots (at least two segments, each starting with a letter, max 127 bytes); one invalid entry ignores the whole line.

- **`bridge_games`**: Defaults to the 7 Onmyoji channel packages (`com.netease.onmyoji`, `com.netease.onmyoji.wyzymnqsd_cps`, `com.netease.onmyoji.bili`, `com.netease.onmyoji.huawei`, `com.netease.onmyoji.nearme.gamecenter`, `com.netease.onmyoji.vivo`, `com.tencent.tmgp.yys.zqb`) and Ruyuan CN (`com.lingxigames.yuan.cn`). **Removing them breaks startup for those games.** Delivered via `modavd.gate.on.<pkg>=1` and `modavd.gate.managed=1`.
- **`ndk_fast_sigsegv`**: Defaults to `com.hypergryph.arknights` and `com.hypergryph.arknights.bilibili` (latter untested separately). Speeds up NEON/FP-heavy code (~8% faster Arknights load and ~15% lower CPU), but hangs apps that recover from SIGSEGV. Delivered via `modavd.ndk.nosigsegv.<pkg>=1`.
- **`ndk_direct_chain`**: Defaults to `com.hypergryph.arknights` and `com.hypergryph.arknights.bilibili`. Rewrites exits in `ndk_translation 0.2.3` into direct jumps (~11–12% less CPU on Arknights home screen). Delivered via `modavd.chain=1`, `modavd.chain.stage=3` and `modavd.chain.target=<csv>` (91-byte property limit; master switch read at zygote start).

### HTTPS connectivity probe (`captive_portal_https_url`)

Only when Android reports limited connectivity and logs confirm the default HTTPS probe is unreachable, add a trusted public HTTPS endpoint returning HTTP `204` directly (no credentials, query or fragment) under `[guest]`:

```toml
[guest]
captive_portal_https_url = "https://probe.example.com/generate_204"
```

- HTTPS and certificate verification remain enabled; reconnect Android's network to apply. Image defaults may take precedence.
- Removing the line or setting `"auto"` does not clear a previously written value; run `settings delete global captive_portal_https_url` over ADB shell and reconnect.
- Manager logs and summaries redact the URL, though raw logcat/bugreports may contain it—inspect before sharing.

## Environment variables

Beyond the `modavd.toml` overrides above, common runtime environment variables include:

| Variable | Purpose |
| --- | --- |
| `MODAVD_ROOT` | Default ModAVD root folder (overridden by `--root`). |
| `MODAVD_LANG` | Overrides human-readable output language (`zh-CN` / `en`) for one process. |
| `MODAVD_UI_WINDOW` | On Windows, `edge` bypasses Wails and launches an Edge app window. |
| `MODAVD_DISABLE_VULKAN_OVERLAYS` | On Windows, `0` keeps OBS/RTSS/Steam Vulkan overlays enabled. |
| `MODAVD_PREVIEW_ENGINES` | Reserved toggle for engines marked `PreviewOnly` (none currently hidden). |
| `HTTPS_PROXY` / `HTTP_PROXY` / `ALL_PROXY` / `NO_PROXY` | Used by component downloads, updates and per-app proxy `auto` detection. |

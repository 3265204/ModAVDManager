# Linux x64 (experimental)

[简体中文](../zh/linux.md) | **English** · [Back to README](../../README.en.md) · [Documentation](README.md)

Linux x64 provides experimental support for managing **Classic engine** instances. The CLI (including the MCP server) and the desktop manager are separate binaries that can be built and run independently; the CLI has no GUI dependencies.

> [!NOTE]
> There is no official Linux x64 full package yet. The Next engine, execution bridge, guest library patches, cloning and offline disk tools are not supported yet.

## Requirements

| Purpose | Requirement |
| --- | --- |
| Building | Go `1.26.5` or later (see the `toolchain` line in `go.mod`) |
| GTK desktop manager (`gui` only) | C compiler, `pkg-config`, GTK 3 (`gtk+-3.0`) and WebKitGTK 4.1 (`webkit2gtk-4.1`) development files |
| Running instances | Readable `/proc`, KVM access (`/dev/kvm`) for the current user, and sufficient free disk space |
| Force termination | Kernel support for `pidfd_open` and `pidfd_send_signal` (Linux 5.3+ and permitted by system policy) |

> [!WARNING]
> If `pidfd_open` or `pidfd_send_signal` is unavailable, the manager refuses to force-terminate processes rather than signaling a bare numeric PID.

## Building

Use `build.sh` in the repository root. Outputs default to `out/linux-x64` (override with `OUT_DIR`):

```sh
./build.sh          # build both cli and gui
./build.sh cli      # CGO_ENABLED=0 -> out/linux-x64/modavd (no GUI deps)
./build.sh gui      # CGO_ENABLED=1 -tags gtk3 -> out/linux-x64/modavd-gui
./build.sh browser  # CGO_ENABLED=0 -> out/linux-x64/modavd-gui-browser
```

- **Desktop build (`modavd-gui`)**: Uses the `gtk3` build tag with Wails v3 and system window decorations, reusing the standard manager web UI.
- **Browser build (`modavd-gui-browser`)**: For hosts without GTK development libraries. Running `go build ./cmd/modavd-gui` directly also produces a browser-mode binary.
- **CLI (`modavd`)**: Pure Go (`CGO_ENABLED=0`) build that includes `modavd mcp`.

## Preparing the root folder and SDK

1. Create a **separate, existing, writable** root directory.
2. Place the following official components under `<root>/sdk/`, or point `sdkRoot` in `mas-avd.json` to an existing SDK directory:
   - Linux Emulator `37.3.10`
   - `platform-tools`
   - Android 34 (API 34) Google APIs `x86_64` system image

On Linux, `modavd components fetch` returns `unsupported` (exit code `4`); prepare the SDK manually.

## Command line and MCP

From the output directory (e.g. `out/linux-x64/`), run a host check and then manage Classic instances:

```sh
./modavd --root <directory> check
./modavd --root <directory> create
./modavd --root <directory> list
./modavd --root <directory> start 0 --headless
./modavd --root <directory> status 0
./modavd --root <directory> stop 0
```

- **ADB behavior**: Uses the root's private ADB server by default and does **not** register instances with port `5037` unless `mas-avd.json` explicitly sets `"shareDefaultAdbServer": true`.
- **Vulkan check**: `check` reports Vulkan as untested (non-blocking) on Linux rather than running the Windows `vulkan-1.dll` probe. Inspect the emulator log to confirm the active renderer.
- **MCP server**: Run `./modavd mcp --root <directory>`. See [MCP server](mcp.md) for client configuration.

See the [CLI reference](cli.md) for all commands and options.

## Desktop and browser

Launch the desktop manager:

```sh
./modavd-gui --root <directory>
```

| Mode / flag | Behavior |
| --- | --- |
| Default (with `DISPLAY` or `WAYLAND_DISPLAY`) | The GTK build opens a native desktop window via a dedicated `__ui-window` child process (neither the main manager nor the CLI runs a GTK event loop). Relaunching asks the child over a private pipe to focus the existing window. |
| Window child fails or exits abnormally | Falls back to a private local login file opened via `xdg-open` in the default browser. |
| `--browser` | Skips the GTK window and opens the local login file in the default browser. |
| `--no-window` | Suppresses opening any window or browser and prints the local login file URI. |
| Neither `DISPLAY` nor `WAYLAND_DISPLAY` set | Treated as headless: prints only the local login file URI, and starting an instance from the web page automatically selects headless mode. |

> [!CAUTION]
> Browser-mode state and the login file live under `${XDG_CACHE_HOME:-$HOME/.cache}/ModAVD`, which must be owned by the current user with mode `0700`. Do not share the login file; it contains the session token and is deleted on exit.

## Limitations

- The manager and emulator use separate windows.
- No official Linux x64 full package or online component fetching (`components fetch`) is available yet.
- The Next engine (Android 17), arm64 execution bridge, guest library patches, cloning (`clone`), disk tools (`disk info` / `compact` / `trim` / `reclaim`), `report-config` and `collect-info` are not supported yet.
- Linux Vulkan probing is not implemented; check the emulator log for renderer details.
- Most host scheduling and guest optimization switches target Windows; see [Advanced settings](advanced.md).

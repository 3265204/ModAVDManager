# Linux x64（实验性）

**简体中文** | [English](../en/linux.md) · [返回首页](../../README.md) · [文档目录](README.md)

Linux x64 当前支持以实验性方式管理**经典引擎**实例。命令行（含 MCP 服务）与桌面管理器是两个独立程序，可以分别构建和运行；命令行不依赖任何图形库。

> [!NOTE]
> Linux x64 目前没有官方整包分发，且尚未支持新引擎、执行桥、客体库补丁、克隆和离线磁盘工具。

## 环境依赖

| 用途 | 要求 |
| --- | --- |
| 通用构建 | Go `1.26.5` 或更新版本（见 `go.mod` 的 `toolchain`） |
| GTK 桌面管理器（仅 `gui`） | C 编译器、`pkg-config`、GTK 3（`gtk+-3.0`）和 WebKitGTK 4.1（`webkit2gtk-4.1`）开发文件 |
| 运行实例 | 可读的 `/proc`、当前用户可用的 KVM（`/dev/kvm`）、足够的磁盘空间 |
| 强制终止进程 | 内核支持 `pidfd_open` 和 `pidfd_send_signal`（Linux 5.3 起且未被系统策略禁止） |

> [!WARNING]
> 若系统不支持 `pidfd_open` / `pidfd_send_signal`，管理器会拒绝强制终止进程，而不会退回到向裸 PID 发送信号。

## 构建

仓库根目录提供 `build.sh`，默认输出目录为 `out/linux-x64`（可通过环境变量 `OUT_DIR` 覆盖）：

```sh
./build.sh          # 同时构建 cli 和 gui
./build.sh cli      # CGO_ENABLED=0 -> out/linux-x64/modavd（不含图形依赖）
./build.sh gui      # CGO_ENABLED=1 -tags gtk3 -> out/linux-x64/modavd-gui
./build.sh browser  # CGO_ENABLED=0 -> out/linux-x64/modavd-gui-browser
```

- **桌面版（`modavd-gui`）**：启用 `gtk3` 构建标签，使用 Wails v3 与系统窗口边框，复用管理器页面。
- **浏览器版（`modavd-gui-browser`）**：适用于没有 GTK 开发环境的主机。直接运行 `go build ./cmd/modavd-gui` 也会构建为浏览器模式。
- **命令行（`modavd`）**：静态无 cgo 构建，内含 `modavd mcp` 服务。

## 准备根目录和 SDK

1. 创建一个**已存在且可写**的独立根目录（不要混用生产根目录）。
2. 在 `<根目录>/sdk/` 下放置以下官方组件，或在 `mas-avd.json` 中通过 `sdkRoot` 指向已有 SDK 目录：
   - Linux Emulator `37.3.10`
   - `platform-tools`
   - Android 34（API 34）Google APIs `x86_64` 系统镜像

Linux 上 `modavd components fetch` 返回 `unsupported`（退出码 `4`），必须手动准备上述 SDK。

## 命令行与 MCP

进入构建输出目录（如 `out/linux-x64/`），先执行环境检查，再管理经典引擎实例：

```sh
./modavd --root <根目录> check
./modavd --root <根目录> create
./modavd --root <根目录> list
./modavd --root <根目录> start 0 --headless
./modavd --root <根目录> status 0
./modavd --root <根目录> stop 0
```

- **ADB 行为**：默认使用根目录私有 ADB 服务，**不会**主动向默认 `5037` 端口登记实例（除非在 `mas-avd.json` 中显式配置 `"shareDefaultAdbServer": true`）。
- **Vulkan 检查**：`check` 在 Linux 上将「显卡 Vulkan」标为未探测（非阻塞），不会调用 Windows 的 `vulkan-1.dll` 探测。实际渲染设备请查看模拟器日志。
- **MCP 服务**：直接运行 `./modavd mcp --root <根目录>`，配置方式见 [MCP 服务](mcp.md)。

完整命令与选项见[命令行参考](cli.md)。

## 桌面和浏览器

运行桌面管理器：

```sh
./modavd-gui --root <根目录>
```

| 场景 / 参数 | 行为 |
| --- | --- |
| 默认（有 `DISPLAY` 或 `WAYLAND_DISPLAY`） | GTK 构建启动原生桌面窗口（独立 `__ui-window` 子进程，主进程与 CLI 不运行 GTK 事件循环）。再次运行会通过管道请求唤回并聚焦同一窗口。 |
| 窗口子进程启动失败或异常退出 | 自动回退到私人本地登录文件，并调用 `xdg-open` 打开系统浏览器。 |
| `--browser` | 跳过 GTK 桌面窗口，直接使用系统浏览器打开本地登录文件。 |
| `--no-window` | 不打开窗口或浏览器，仅在输出中打印本地登录文件 URI。 |
| 无 `DISPLAY` 且无 `WAYLAND_DISPLAY` | 视作无头宿主机：管理器只打印本地登录文件 URI；从页面启动实例时也会自动采用无头模式。 |

> [!CAUTION]
> 浏览器模式的状态和登录文件保存在 `${XDG_CACHE_HOME:-$HOME/.cache}/ModAVD`，该目录必须归当前用户所有且权限为 `0700`。登录文件含本次启动令牌，请勿分享；管理器退出后会自动清理。

## 已知限制

- 管理器窗口与模拟器窗口相互独立。
- 暂无官方 Linux x64 整包及在线组件下载（`components fetch` 不支持）。
- 暂不支持新引擎（Android 17）、arm64 执行桥、客体库补丁、实例克隆（`clone`）、离线磁盘工具（`disk info` / `compact` / `trim` / `reclaim`）、`report-config` 及 `collect-info`。
- 尚未实现 Linux 上的 Vulkan 自动探测；诊断时请直接查阅模拟器日志。
- 宿主调度和客体优化开关（如下载盘、预读、Vulkan 叠加层禁用）以 Windows 为主，见[高级设置](advanced.md)。

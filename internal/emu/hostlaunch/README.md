# 宿主启动参数与环境

负责构造经典引擎和 Next 引擎的启动命令行、进程环境变量、显示/帧率/声音配置，以及拉起进程前的最后核对。

## 入口与文件

- [args.go](args.go)：`ClassicArgs` / `NextArgs` 构造两代引擎的启动参数（受黄金测试严格约束）。
- [environment.go](environment.go) / [gpuenv_darwin.go](gpuenv_darwin.go) / [gpuenv_other.go](gpuenv_other.go) / [keymap.go](keymap.go)：组合私有 ADB、引擎数据目录、宿主 GPU 环境及窗口键位回调环境变量（`KeymapEnv`）。
- [presentation.go](presentation.go)：根据启动方式写入显示、帧率和声卡配置，并生成一致的启动参数与日志。
- [spawn.go](spawn.go)：在配置锁内检查窗口键位、准备启动目录，并在真正拉起进程前做最后一次停止核对。
- [cst.go](cst.go) / [syncio_windows_args.go](syncio_windows_args.go)：WHPX 同步磁盘参数与 `_CST` 表配置。
- [screenshots.go](screenshots.go) / [savepath_windows.go](savepath_windows.go) / [savepath_other.go](savepath_other.go)：截图与日志保存路径选择与创建。

## 边界

- 不决定启动轮次、不持有实例锁；CPU 调度策略独立在 [hostsched](../hostsched/)，遗留共享内存诊断在 [diag](../diag/)。
- 实际拉起时机、实例锁与进程归属由根包 [launch.go](../launch.go) 和 [start.go](../start.go) 控制。

## Linux x64 经典引擎的图形实验选项

在启动管理器或命令行前设置环境变量，只对新启动的实例生效。两个选项可以单独启用，也可以组合。取消设置并重新启动管理器和实例即可恢复模拟器默认行为。其他值、其他平台和 Next 引擎不追加这些参数。

- `MODAVD_LINUX_HOST_QUEUES=1` 追加 `-feature -VulkanVirtualQueue`，关闭模拟器的虚拟图形队列，让应用查询宿主驱动提供的队列数量。数量可能增加或减少，应用自行决定如何使用。
- `MODAVD_LINUX_ASYNC_COMPOSE=1` 追加 `-feature AsyncComposeSupport`，允许支持此功能的硬件合成器异步合成和提交画面。

效果取决于模拟器版本、驱动和应用。队列数量无法说明实际的 GPU 并行程度。测试时可核对启动日志中的功能开关，在实例内执行 `cmd gpu vkjson` 查看队列族。

## 验证

```bash
go test ./internal/emu/hostlaunch
```

包含 Windows 专属测试（`*_windows_test.go`），其中两代引擎参数的黄金测试需在 Windows 运行。

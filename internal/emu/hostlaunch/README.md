# 宿主启动环境

**入口：** [cst.go](cst.go)。处理启动所需的 CST 表、GPU 环境和日志路径；分别修改 cst.go、gpuenv_*.go、savepath_*.go。

**边界：** 不决定启动轮次；CPU 调度策略独立在 hostsched。

**验证：** 本包测试从 [cst_test.go](cst_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/hostlaunch`；Windows 专属测试需在 Windows 运行。


进程环境见 environment.go：由私有 ADB 环境、引擎自身数据目录、宿主图形设置和每次启动的额外选项组合。KeymapEnv 负责把窗口回调绑定到实例，不决定是否应该启用按键映射。

截图目录的选择与创建见 screenshots.go；WHPX 同步磁盘参数和 _CST 表由 syncio_windows_args.go 决定。诊断上一次启动遗留的共享内存属于 diag。

ClassicArgs 和 NextArgs 构造各自引擎的命令行，接受明确的启动选项；黄金测试约束现有参数不变。进程能否归属某实例和何时启动仍由各自的入口处理。

[spawn.go](spawn.go) 负责配置锁内的窗口键位检查、启动目录和直接拉起进程前最后一次停止核对。实例锁、启动选项和当前私有 ADB 环境仍由调用方传入。独立测试用假的拉起函数，不启动模拟器。

[presentation.go](presentation.go) 根据启动方式写入显示、帧率和声卡配置，使用同一份结果生成参数与启动日志。仅真实显示配置错误阻止启动，帧率和声音写入保持原有的警告/回退规则，且不会接管引擎选择或特权参数。

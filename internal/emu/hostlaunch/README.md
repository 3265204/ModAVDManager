# 宿主启动环境

**入口：** [cst.go](cst.go)。处理启动所需的 CST 表、GPU 环境和日志路径；分别修改 cst.go、gpuenv_*.go、savepath_*.go。

**边界：** 不决定启动轮次；CPU 调度策略独立在 hostsched。

**验证：** 本包测试从 [cst_test.go](cst_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/hostlaunch`；Windows 专属测试需在 Windows 运行。

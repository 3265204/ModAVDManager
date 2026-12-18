# 关机执行顺序与时间预算

**入口：** [sequence.go](sequence.go)。Policy.Run 选择正常关机或回退；Policy.Graceful 检查客体是否已开始关机，RunLaunching 处理尚在启动的进程。预算和默认重试值在 policy.go。

**边界：** 不查找实例、不获取生命周期锁，不直接执行 ADB/终止进程：上一级 stop.go 选定目标，stop_backend.go 传入该目标的操作。

**验证：** 本包测试从 [guest_test.go](guest_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/shutdown`；Windows 专属测试需在 Windows 运行。

# 模块间共享的数据格式

**入口：** [progress.go](progress.go)。进度事件和 ETA 在 progress.go；启动身份在 boot.go；客体文本协议在 guesttext.go；根目录信息在 rootinfo.go。

**边界：** 只有多个包共同使用的格式放这里，不能放服务实例或调度逻辑。

**验证：** 本包测试从 [guesttext_test.go](guesttext_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/contract`；Windows 专属测试需在 Windows 运行。

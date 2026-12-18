# 启动覆盖窗口

**入口：** [overlay.go](overlay.go)。标记、所有权和恢复规则在 overlay.go，具体窗口及定位行为在 overlay_* 平台文件。

**边界：** 覆盖窗口不拥有模拟器启动锁；普通窗口排列走 windowctl。

**验证：** 本包测试从 [overlay_machine_test.go](overlay_machine_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/overlay`；Windows 专属测试需在 Windows 运行。

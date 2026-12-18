# 普通窗口排列与老板键

**入口：** [bosskey.go](bosskey.go)。老板键的目标与显示切换在 bosskey.go；排列逻辑在 arrange_*.go。

**边界：** 与开机覆盖窗口分开；后者由 overlay 管。

**验证：** 目前没有独立包测试。修改时同时运行上一级的集成测试。 在仓库根目录运行 `go test ./internal/emu/windowctl ./internal/emu`；Windows 专属测试需在 Windows 运行。

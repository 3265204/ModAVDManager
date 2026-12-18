# 客体空间回收

**入口：** [reclaim.go](reclaim.go)。Service.Run 与 Preflight 负责回收流程，reclaimprogress.go 管进度表达。

**边界：** 不负责决定新实例编号、克隆磁盘或设置宿主 CPU。

**验证：** 本包测试从 [reclaim_unit_test.go](reclaim_unit_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/reclaim`；Windows 专属测试需在 Windows 运行。

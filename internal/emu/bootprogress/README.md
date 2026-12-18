# 开机进度与耗时

**入口：** [store.go](store.go)。Store 读写开机进度，WaitDone 把等待时间换算为进度条。

**边界：** 进度不是可用性判定；是否已完成本轮调优由 bootready 判断。

**验证：** 本包测试从 [store_test.go](store_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/bootprogress`；Windows 专属测试需在 Windows 运行。

# 实例数据预读

**入口：** [dataprefetch.go](dataprefetch.go)。启动入口连接 StartDataPrefetch 和 SetupLaunchPrefetch。平台 I/O 在 dataprefetch_*.go。

**边界：** 不修改实例镜像，不负责磁盘回收。

**验证：** 本包测试从 [dataprefetch_test.go](dataprefetch_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/prefetch`；Windows 专属测试需在 Windows 运行。

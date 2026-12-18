# 实例守护与资源监视

**入口：** [bootwatch.go](bootwatch.go)。开机状态采样和启动守护从 StartBootWatch 进入；宿主指标在 hostwatch_*.go，压力判定在 bootwatch_pressure.go。

**边界：** watch 不拥有创建或启动事务；不向上引用 Manager。

**验证：** 本包测试从 [bootwatch_pressure_test.go](bootwatch_pressure_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/watch`；Windows 专属测试需在 Windows 运行。

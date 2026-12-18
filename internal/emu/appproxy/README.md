# 应用网络代理

**入口：** [appproxy.go](appproxy.go)。Service.Get、Set、Test、Apply 管理应用代理的配置、探测与应用。

**边界：** 不负责宿主端口分配或启动模拟器。

**验证：** 本包测试从 [appproxy_sh_test.go](appproxy_sh_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/appproxy`；Windows 专属测试需在 Windows 运行。

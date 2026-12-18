# Play 商店状态与配置

**入口：** [playstore.go](playstore.go)。状态、配置意图和脚本结果在 playstore.go，入口是 Service.Check/Run。

**边界：** 宿主进程管理留在 emu；地区设置在 regional。

**验证：** 本包测试从 [playstore_test.go](playstore_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/playstore`；Windows 专属测试需在 Windows 运行。

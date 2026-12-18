# 游戏导入

**入口：** [service.go](service.go)。从 Service.ImportGames 跟进入口；来源和实例验证看 game_import_instance*.go，传输看 game_import_transfer.go，预计耗时看 import_eta.go。

**边界：** 不负责通用 APK 安装或模拟器完整克隆。

**验证：** 本包测试从 [game_import_test.go](game_import_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/gameimport`；Windows 专属测试需在 Windows 运行。

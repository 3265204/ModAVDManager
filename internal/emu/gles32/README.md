# 客体图形能力设置

**入口：** [gles32.go](gles32.go)。设备需求判断、设置状态和脚本执行结果集中在 gles32.go。

**边界：** 与宿主 GPU 驱动启动环境区分；后者在 hostlaunch。

**验证：** 目前没有独立包测试。修改时同时运行上一级的集成测试。 在仓库根目录运行 `go test ./internal/emu/gles32 ./internal/emu`；Windows 专属测试需在 Windows 运行。

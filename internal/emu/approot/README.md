# 应用 root 设置

**入口：** [app_root.go](app_root.go)。应用级设置及其状态在 app_root.go；客体调用边界在 app_root_guest.go。

**边界：** 全局实例生命周期不归本包。

**验证：** 本包测试从 [app_root_guest_test.go](app_root_guest_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/approot`；Windows 专属测试需在 Windows 运行。

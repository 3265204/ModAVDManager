# 开机后客体设置

**入口：** [service.go](service.go)。Service 连接设置能力；应用保活、联网检测、通知与图形模式分在 app_keepalive.go、captive_portal.go、quietnotifs.go、vkmode.go。

**边界：** 本包不决定重启顺序和就绪时机。

**验证：** 本包测试从 [captive_portal_test.go](captive_portal_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/guesttune`；Windows 专属测试需在 Windows 运行。

# 开机后客体设置

**入口：** [service.go](service.go)。Service 连接设置能力；应用保活、联网检测、通知与图形模式分在 app_keepalive.go、captive_portal.go、quietnotifs.go、vkmode.go。客体回写、气球、网络和忙等预算见 runtime.go；方向和正在运行的画布见 orientation.go。用户在标题栏点过的方向由上层核对启动身份，在配置锁内传给本包。

**边界：** 本包不决定重启顺序和就绪时机。

**验证：** 本包测试从 [captive_portal_test.go](captive_portal_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/guesttune`；Windows 专属测试需在 Windows 运行。

GLES 检测、软件渲染提示及记录何时过期，统一由 renderer.go 决定。

两代引擎的预装应用清单、停用确认和版本状态由 preinstalled.go 保存；不修改原有清单或重试边界。

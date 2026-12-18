# 启动客体应用

**入口：** [launchapp.go](launchapp.go)。AppTarget 解析启动目标，Service.OpenApp/LaunchApp 执行并报告结果。

**边界：** 不负责启动模拟器本身；实例生命周期从 emu.Start 进入。

**验证：** 本包测试从 [launchapp_test.go](launchapp_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/launchapp`；Windows 专属测试需在 Windows 运行。

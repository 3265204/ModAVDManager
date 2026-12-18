# APK 安装

**入口：** [install.go](install.go)。Service.Install 校验本地 APK、选择安装通道并整理结果；修改路径检查或安装输出解析从这里开始。

**边界：** 实例能否运行由上层检查；本包不创建或删除实例。

**验证：** 本包测试从 [install_test.go](install_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/apkinstall`；Windows 专属测试需在 Windows 运行。

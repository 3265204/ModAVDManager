# 宿主与组件预检查

**入口：** [check.go](check.go)。Checker 汇总系统、磁盘和组件检查；types.go 定义结果，vkprobe*.go 和 check_*.go 处理平台差异。

**边界：** 报告问题但不发起实例启动。

**验证：** 本包测试从 [check_test.go](check_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/precheck`；Windows 专属测试需在 Windows 运行。

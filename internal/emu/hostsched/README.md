# 宿主 CPU 调度计划

**入口：** [plan.go](plan.go)。plan.go 根据宿主拓扑及其他模拟器计算计划、亲和性和提示。

**边界：** 应用计划的进程调用在上层；不要在计算逻辑中枚举或终止进程。

**验证：** 本包测试从 [plan_test.go](plan_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/hostsched`；Windows 专属测试需在 Windows 运行。

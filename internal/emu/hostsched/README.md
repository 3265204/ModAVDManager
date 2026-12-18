# 宿主 CPU 调度计划

**入口：** [plan.go](plan.go)。plan.go 根据宿主拓扑及其他模拟器计算计划、亲和性和提示。

**边界：** 应用计划的进程调用在上层；不要在计算逻辑中枚举或终止进程。

**验证：** 本包测试从 [plan_test.go](plan_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/hostsched`；Windows 专属测试需在 Windows 运行。


宿主实际调度看 apply.go：Apply 在跨根目录的绑核锁内先读负载再应用计划；OtherProcesses 只读取其他进程，用调用方已有的实例匹配规则核对实例，不改其亲和性。Readback 报告本实例进程的实际设置。客体内的忙等待仍属于 guesttune。

[boot.go](boot.go) 为已经选定的启动轮次应用宿主调度、在 Windows 回读实际值，并记诊断日志。找不到当前进程时只计算剩余核预算；其他进程只供负载估算，既不接管也不修改。

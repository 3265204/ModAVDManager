# 诊断与日志

**入口：** [boot_trace.go](boot_trace.go)。启动故障分类看 bootdiag.go、launch_failures.go；开关机时间线看 boot_trace.go、stop_trace.go；采集/保留策略看 capture_policy.go、retention.go。

**边界：** 只记录或解释事件；关机重试、强制退出等决定由 shutdown 负责。

**验证：** 本包测试从 [boot_trace_test.go](boot_trace_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/diag`；Windows 专属测试需在 Windows 运行。

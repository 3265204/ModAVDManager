# 创建事务与实例编号

**入口：** [state.go](state.go)。Attempt.State/Set 读写创建状态；cancel.go 的 Begin/Finish 与外部取消共享同一把 stop 锁。allocate.go 的 Allocator 选编号并检查资源；files.go 判定残留是否占号。

**边界：** 不运行客体初始化、执行桥或第一次开机。跨模块编排仍在上一级 crud.go、createinit.go。

**验证：** 本包测试从 [attempt_test.go](attempt_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/provision`；Windows 专属测试需在 Windows 运行。

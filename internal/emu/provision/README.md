# 创建事务与实例编号

**入口：** [state.go](state.go)。Attempt.State/Set 读写创建状态；cancel.go 的 Begin/Finish 与外部取消共享同一把 stop 锁。allocate.go 的 Allocator 选编号并检查资源；files.go 判定残留是否占号。

**边界：** 不运行客体初始化、执行桥或第一次开机。跨模块编排仍在上一级 crud.go、createinit.go。

**验证：** 本包测试从 [attempt_test.go](attempt_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/provision`；Windows 专属测试需在 Windows 运行。

## 新建进度和耗时

`Plan` 和 `NextPlan` 定义不同引擎的新建步骤；`NewProgress` 将开机、重启、关机事件换算成整次新建的进度。 `NewTiming` 按引擎及同名阶段的次数匹配旧测量，`ProgressStore` 把进度、预计完成时间发布给另一进程的状态页。改阶段、里程碑或倒计时看 `progress.go`、`timing.go`，改进度文件看 `progress_store.go`。启动和关机本身不在此处执行。

进度的阶段日志和耗时由 [progress_trace.go](progress_trace.go) 生成；心跳仍会持久化，不重复写日志。文件输出由调度者将同一轮的诊断轨迹写入选定日志。

[setup.go](setup.go) 负责一次初始化事务从可见占用到完成：观察跨进程取消，安排开机核验和单独的关机预算，确认完成才发布可用状态。Manager 在原有创建锁内绑定同一个实例的开机、核验和停机操作，不复刻事务顺序。对应测试用临时目录和模拟流程，不依赖真实安卓映像。

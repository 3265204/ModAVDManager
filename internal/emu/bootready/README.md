# 本轮启动是否就绪

**入口：** [store.go](store.go)。Store.State 校验进程身份、启动轮次、客体 boot_id、心跳和截止时间。写入顺序走 Store.Begin 和 tracker.go 的 Tracker；无法保存记录时释放心跳，不让状态永久卡在“启动中”。

**边界：** 不启动进程、不访问 ADB，也不持有启动锁。emu/bootready.go 提供已经校验的启动标记和读取 boot_id 的函数。

**验证：** 本包测试从 [store_test.go](store_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/bootready`；Windows 专属测试需在 Windows 运行。

# 实例状态展示

[projection.go](projection.go) 将一次实例观察转换为在线、开机中、正在新建等结果，统一就绪、桥接、事务锁和进度优先级。只读回调按既定顺序获取同一个实例的快照，不启动或关停进程，不改变 CLI 的 JSON。

修改状态覆盖规则看 Project，修改数据来源看根包 status.go。直接运行 `go test ./internal/emu/inststatus` 验证规则，不需要 ADB 或模拟器。

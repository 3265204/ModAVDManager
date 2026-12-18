# Next 引擎服务与执行桥列表

`nextbridge` 负责 Next 引擎的每实例服务配置与载荷、本轮服务回执、执行桥列表的编码/回读/发布与回退，以及服务启动脚本和核对。`Service` 只接收根目录、日志和少量持久化回调。

改服务配置、载荷与 Expect.Verify 看 services.go；改回执与进程核对看 boot_record.go；改列表编解码、探针和校验看 lists.go；改执行桥身份、支持判定、设置校验、失败回退脚本与 QEMU 核对错误看 control.go。何时写回执、切换列表和带参启动仍由根包 [start.go](../start.go)、[bridge_next_control.go](../bridge_next_control.go) 与门面 [facades.go](../facades.go) 绑定。纯规则测试随包，Manager 集成测试留在根包。

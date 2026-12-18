# 系统安装器部署与恢复

`installerx` 负责随包 InstallerX-Revived 的载荷校验、已安装版本探测、部署脚本、pending/parked 标记以及在线/离线恢复与原版系统恢复。`Service` 通过回调接收实例客体 I/O、锁、启动/停止、执行桥结果与恢复钩子，不导入 `modavd/internal/emu`。

改载荷/清单看 payload.go 与 service.go；改部署与尝试结果看 install.go；改状态标记与覆盖层归档看 state.go；改恢复流程看 recovery.go。何时允许操作、是否先停实例和如何重启仍由根包 [bridge.go](../bridge.go)、[start.go](../start.go)、[afterboot.go](../afterboot.go) 与门面 [facades.go](../facades.go) 决定。纯规则测试随包，Windows 集成测试留在根包。

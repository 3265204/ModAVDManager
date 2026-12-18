# 执行桥覆盖层后备镜像

`bridgebacking` 负责执行桥 system/vendor 覆盖层的后备镜像记录登记、SHA-256 校验、失效后备路径的检测与安全 rebase。`Service` 接收根目录、日志及 qemu-img 回调；不改启动锁和开机顺序。

改记录、校验与回写看 [proof.go](proof.go) 的 Proof/Disk.Verify/WriteProofs；改实例侧检查、修复与 rebase 看 [service.go](service.go) 的 Prepare/Inspect/Rebase。冷启动前调用时机由 [launch.go](../launch.go) 与门面 [facades.go](../facades.go) 绑定。

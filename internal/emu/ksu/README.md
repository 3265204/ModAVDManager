# KernelSU 启用与模块

`ksu` 负责 KernelSU 的启用、卸载、ramdisk 证明与回退，以及 Next 引擎的模块构建、库/桥接载荷和启动前准备。`Service` 接收根目录、日志、ADB、启动/停止、锁与客体钩子回调，不导入 `modavd/internal/emu`。

改 Classic 的安装/清除/ramdisk 证明看 kernelsu.go、kernelsu_proof.go；改 Next 模块与载荷看 kernelsu_next.go、kernelsu_next_bridge.go、kernelsu_next_libs.go 及 kernelsu_next_bridge.sh。何时取得桥锁、重启和恢复仍由根包 [start.go](../start.go)、[afterboot_next.go](../afterboot_next.go) 与门面 [facades.go](../facades.go) 绑定。根包保留的 KernelSU 测试通过门面篡改钩子，验证 Manager 接线兼容性。

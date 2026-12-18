# 关机执行顺序与时间预算

**入口：** [sequence.go](sequence.go)。Policy.Run 选择正常关机或回退；Policy.Graceful 检查客体是否已开始关机，RunLaunching 处理尚在启动的进程。预算和默认重试值在 policy.go。

**边界：** 不查找实例目录、不获取生命周期锁，不直接执行 ADB/终止进程：上一级 stop.go 选定目标，stop_backend.go 传入该目标的操作。

**验证：** 本包测试从 [guest_test.go](guest_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/shutdown`；Windows 专属测试需在 Windows 运行。

开机与关机交叠时，等待进程登记和区分刚启动、已运行的规则在 [launch.go](launch.go)，同目录测试跨平台。实例目标、启动锁和进程来源仍由根包提供。

入口 [transaction.go](transaction.go) 在调用方已持有关机/重启锁后，等待并固定目标进程、执行既有身份条件、发布停机回执并收尾。已无法核实的目标不执行关机命令。操作回调只绑定该实例，测试不用启动模拟器，也不结束真实进程。

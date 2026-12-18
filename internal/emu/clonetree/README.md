# 实例文件树克隆

**入口：** [plan.go](plan.go)。Copier.Plan 遍历源目录，决定保留、改写或拍平磁盘后备链，并计算空间。copy.go 的 Copier.Copy 执行这个计划；稀疏文件的按平台实现是 sparse_*.go。

**边界：** 不分配实例编号，不发布元数据。实例锁和失败回滚在上一级 clone.go；原始单文件持久化复制复用 disk.CopyFileSync。

**验证：** 本包测试从 [copy_test.go](copy_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/clonetree`；Windows 专属测试需在 Windows 运行。

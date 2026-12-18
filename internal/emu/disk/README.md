# 实例磁盘维护

**入口：** [disk.go](disk.go)。disk.go 封装镜像工具；datagrow*.go 管扩容，autotrim.go 管回收策略，compact_policy.go 管整理条件。filecopy.go 提供独占新建并刷盘的文件复制。

**边界：** 整台实例的克隆计划由 clonetree 负责，发布新实例不属于本包。

**验证：** 本包测试从 [disk_test.go](disk_test.go) 开始。 在仓库根目录运行 `go test ./internal/emu/disk`；Windows 专属测试需在 Windows 运行。

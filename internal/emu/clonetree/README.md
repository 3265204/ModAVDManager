# 实例文件树克隆

负责计算实例目录的克隆计划（保留、改写或拍平磁盘后备链，估算所需空间）并执行文件树复制。

## 入口与文件

- [plan.go](plan.go)：普通复制在遍历前核对源盘和共享标记。写入层丢失或与标记不符时停止复制。随后由 `Copier.Plan` 估算空间并决定各个后备链的处理方式。
- [copy.go](copy.go)：`Copier.Copy` 按计划执行复制。稀疏复制退回到普通复制时，先检查可用空间是否足够写入整个文件及后续文件，并保留 2 GiB。普通文件持久化复用 `disk.CopyFileSync`。
- [sparse_windows.go](sparse_windows.go) / [sparse_unix.go](sparse_unix.go) / [sparse_other.go](sparse_other.go)：按平台处理稀疏文件复制。Windows 在查询已分配区间前先将源文件刷盘，避免漏掉刚写入的数据。刷盘失败时停止复制。
- 共享复制时，[Linux](reflink_linux.go) 和 [macOS](reflink_darwin.go) 会尝试用文件系统的写时复制加速种子盘和私有镜像的复制。各实例始终有独立文件。文件系统不支持时回到稀疏复制或普通复制。[Windows](reflink_other.go) 直接保留稀疏区间。进度按独立文件占用估算，不扣除宿主文件系统共享的区间。

## 边界

- 共享复制只带走私有写入层。普通复制遇到共享源时会生成独立盘。引用与缺盘保护标记由 [sharedisk](../sharedisk/) 核对和发布。

- 不分配新实例编号，也不写入实例元数据；实例锁、注册和失败回滚由根包 [clone.go](../clone.go) 负责。

## 验证

```bash
go test ./internal/emu/clonetree
```

跨平台可直接运行。

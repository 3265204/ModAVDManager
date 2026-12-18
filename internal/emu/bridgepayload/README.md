# 执行桥文件清单与版本识别

[manifest.go](manifest.go) 同时定义发布包文件与客体位置。HostHashes 读取本地摘要，GuestID 只解析现成输出，ID 依据清单顺序得到同一版本标识。缺文件和输出不完整是两种结果。

此包不连接设备、不安装文件、不恢复镜像；这些操作仍由上级事务持锁处理。[manifest_test.go](manifest_test.go) 在临时目录验证匹配、缺失和截断，执行 `go test ./internal/emu/bridgepayload`。

# linker64 符号名别名

`guestlinker` 为 API 37 x86_64 客体制作并挂载 linker64 符号名别名，复用宿主缓存与客体副本的哈希记录，减少重复拉取和修补。只接收选定的客体连接与路径；不决定何时调用或等待客体启动。

改记录读写与状态探测解析看 [record.go](record.go) 的 ReadRecord/WriteRecord/ParseProbe/ParseState；改 Service 绑定与入口看 [service.go](service.go) 的 Ensure/Applies；改挂载和副本生成看 [mount.go](mount.go) 的 Mount/Make/Build。规则测试在 [guestlinker_test.go](guestlinker_test.go)。启动时机与持有锁仍由根包 [afterboot.go](../afterboot.go) 与门面 [facades.go](../facades.go) 负责。

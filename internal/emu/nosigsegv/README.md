# 每游戏准确 SIGSEGV 开关

`nosigsegv` 按 modavd.toml 的应用清单设置客体每包 accurate-sigsegv 属性，并回读确认与生成报告。`Service` 接收日志与客体 shell/su 回调。

改脚本看 Script；改状态解析看 ReadState/GetpropLine；改设置与回读看 Setup/Report。执行时机仍由根包 [afterboot.go](../afterboot.go) 与门面 [facades.go](../facades.go) 绑定。

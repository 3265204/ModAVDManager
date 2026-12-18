# 转译层直接链接

`directchain` 保存每游戏直接链接的客体属性设置、探针解析、脚本生成与结果报告。`Service` 只接收日志与客体 shell/su 回调。

改属性与脚本看 ReadState/Script；改目标筛选看 Targets；改写入与回读报告看 Set/ReportBack/Report。重启 zygote 或烘焙开机脚本的时机仍分别由根包 [guestfix.go](../guestfix.go)、[guestbake.go](../guestbake.go) 决定。

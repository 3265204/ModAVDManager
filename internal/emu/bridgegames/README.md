# 执行桥游戏名单

`bridgegames` 负责执行桥按包名判定游戏进程的 `modavd.gate.*` 属性：解析 `getprop` 状态、生成首次切换脚本、在开关已打开时按 off/on 两步改写并回读确认，以及生成结果报告。`Service` 只接收日志、客体 shell/su 回调与执行桥属性名。

改状态解析与脚本生成看 [state.go](state.go) 的 ReadState/Script/Off/On/Report；改完整写入与两步切换看 [service.go](service.go) 的 Setup/Switch。开机步骤顺序由 [afterboot.go](../afterboot.go) 与门面 [facades.go](../facades.go) 绑定。

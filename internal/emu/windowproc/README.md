# 新引擎窗口进程

\`Service.Start\` 启动或复用实例窗口，\`Check\` 核验记录与真实进程，\`Closing\` 判断用户关闭或窗口崩溃，\`Settle\` 在引擎退出后只清理该轮已核验的窗口。布局和统一记录格式由 \`root.WindowProgramLayout\`、\`windowrec\` 提供。

改窗口启动、环境变量、记录或退出，在 \`service.go\`；窗口归属于哪个引擎进程由管理层从当前开机标记取出，普通窗口的显示、老板键等仍归 \`windowctl\`。包测试不启动模拟器；测试跨引擎生命周期时走 \`emu\`。

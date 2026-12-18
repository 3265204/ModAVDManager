# 根包文件怎么找

这里列出 emu 根包的所有生产 Go 文件。功能已分出后，不要在这里重新实现一遍；上层主要负责对外 API、当前实例和事务锁、以及跨包编排。每个功能目录的说明从 [README](README.md) 进入。

### 入口与共同接线

Manager、对外 API 数据和跨功能锁放在原入口包，CLI/UI/MCP 的接口不因内部拆分而变。

[manager.go](manager.go)、[types.go](types.go)、[platform.go](platform.go)、[disk_lock.go](disk_lock.go)。

### 启动、收养与可用状态

start.go 持有一轮启动的所有权；进程核验、取消信号与下一阶段使用同一轮的数据。纯轮询在 bootwait，标记在 bootsetup，就绪记录在 bootready。

[start.go](start.go)、[start_closing_other.go](start_closing_other.go)、[start_closing_windows.go](start_closing_windows.go)、[start_progress.go](start_progress.go)、[launcher_wait.go](launcher_wait.go)、[boot_wait.go](boot_wait.go)、[boot_marker.go](boot_marker.go)、[bootprogress.go](bootprogress.go)、[bootready.go](bootready.go)、[status.go](status.go)。

### 引擎启动、窗口与宿主能力

记录及进程生命周期在 windowproc；窗口回调要核实当前启动轮次并使用配置锁。引擎分支和启动前置条件留在上层。

[engine.go](engine.go)、[launch.go](launch.go)、[launch_next.go](launch_next.go)、[launch_orientation.go](launch_orientation.go)、[window.go](window.go)、[window_next.go](window_next.go)、[savepath.go](savepath.go)、[shmstale.go](shmstale.go)、[syncio.go](syncio.go)。

### 创建、克隆和实例修改

provision 处理编号、状态、取消与进度；clonetree 处理复制。只有操作整体成功才能注册或清状态，跨锁、文件和进程的事务入口因此留在这里。

[crud.go](crud.go)、[createinit.go](createinit.go)、[clone.go](clone.go)、[instance_delete.go](instance_delete.go)、[instance_update.go](instance_update.go)、[next_create_adb.go](next_create_adb.go)。

### 关机

shutdown 决定顺序和超时；这些文件把策略接到当前进程、实例锁和实际后端。不会为了拆包给同一实例加一套独立锁。

[stop.go](stop.go)、[stop_instance.go](stop_instance.go)、[stop_policy.go](stop_policy.go)、[stop_backend.go](stop_backend.go)。

### 执行桥与重启恢复

bridgeboot 管重启互斥与进度；bridgepayload 管内容核对。修改镜像和回滚目前共享已绑定的进程身份、备份锁和下一轮启动，不能从几个独立入口并发操作。

[bridge.go](bridge.go)、[bridge_backing.go](bridge_backing.go)、[bridge_next.go](bridge_next.go)、[bridge_next_control.go](bridge_next_control.go)、[bridge_next_lists.go](bridge_next_lists.go)、[bridge_payload.go](bridge_payload.go)、[bridge_recovery.go](bridge_recovery.go)、[bridge_update.go](bridge_update.go)、[bridgeboot.go](bridgeboot.go)、[bridgegames.go](bridgegames.go)。

### 客体初始化与维护

afterboot 和 firstboot 编排互斥或并行的步骤；guesttune、guestime 负责各自的具体操作。镜像底层、权限和完整性相关处理的行为不变，仍使用现有引擎和启动轮次核验。

[afterboot.go](afterboot.go)、[afterboot_next.go](afterboot_next.go)、[firstboot.go](firstboot.go)、[ime.go](ime.go)、[installerx.go](installerx.go)、[directchain.go](directchain.go)、[guestbake.go](guestbake.go)、[guestfix.go](guestfix.go)、[guestlinker.go](guestlinker.go)、[kernelsu.go](kernelsu.go)、[kernelsu_next.go](kernelsu_next.go)、[kernelsu_next_bridge.go](kernelsu_next_bridge.go)、[kernelsu_next_libs.go](kernelsu_next_libs.go)、[kernelsu_proof.go](kernelsu_proof.go)、[next_service_boot.go](next_service_boot.go)、[next_services.go](next_services.go)、[nosigsegv.go](nosigsegv.go)、[pixellauncher.go](pixellauncher.go)。

### ADB、错误与诊断入口

复用 adb 和 diag；这里保留当前 Manager 所选根目录和实例的外部入口及错误上下文。

[adbcmd.go](adbcmd.go)、[servers.go](servers.go)、[error_details.go](error_details.go)。

### 对外方法与功能包接线

带 _facade 的文件负责入口兼容、持锁或依赖映射；实际规则优先到各自的功能目录找。

[apkinstall_facade.go](apkinstall_facade.go)、[appproxy_facade.go](appproxy_facade.go)、[approot_facade.go](approot_facade.go)、[diag_facade.go](diag_facade.go)、[disk_facade.go](disk_facade.go)、[gameimport_facade.go](gameimport_facade.go)、[gles32_facade.go](gles32_facade.go)、[guesttune_facade.go](guesttune_facade.go)、[launchapp_facade.go](launchapp_facade.go)、[overlay_facade.go](overlay_facade.go)、[overlay_facade_windows.go](overlay_facade_windows.go)、[playstore_facade.go](playstore_facade.go)、[precheck_facade.go](precheck_facade.go)、[prefetch_facade.go](prefetch_facade.go)、[provision_facade.go](provision_facade.go)、[reclaim_facade.go](reclaim_facade.go)、[regional_facade.go](regional_facade.go)、[trace_facade.go](trace_facade.go)、[watch_facade.go](watch_facade.go)、[watch_facade_windows.go](watch_facade_windows.go)、[windowctl_facade.go](windowctl_facade.go)。

## 哪些测试仍在根包

只验证一个领域内的模型、进度、选项或错误处理，应该与该领域同目录。本轮把创建进度、开机标记、输入法、进程归属等领域测试移到实现旁边；一些原 Windows 测试只用假数据，迁出后可以在 macOS 或 Linux 直接运行。

测试整个 Manager 的夹具在根包：它们替换真实启动或关机、核验某轮启动的锁，或检查多个功能包的接线。 [create_report_windows_test.go](create_report_windows_test.go) 虽然是外部测试包，却依靠 [create_report_fixture_windows_test.go](create_report_fixture_windows_test.go) 注入模拟进程；不能为了摆放测试而把夹具暴露为生产 API。

## 再拆时要先明确哪些边界

- **启动的 start.go**：仍管理 start/boot 锁、收养过程、当前可取消上下文和启动轮次。先把它们收束到一次启动会话，再迁移启动后的编排；不要把全套 Manager 方法塞进接口。
- **createinit.go**：编号、状态、进度已归 provision。必须初始化完成且确认关机后才标为 ready；再拆时要把取消、失败记录和关机结果作为一次事务的输出。
- **bridge_recovery.go 与 bridge.go**：备份、重启、重新核验、回滚都必须围绕同一实例和同一目标进程。若再抽取，让上层传入已核实的目标和事务锁，不能让安装与恢复分别启动或抢锁。
- **afterboot.go 与 afterboot_next.go**：已把客体设置、输入法、宿主调度和开机就绪状态交给功能包；上层继续决定何时并行、何时完成和标记就绪，以保持首次开机、接管和重启的顺序。

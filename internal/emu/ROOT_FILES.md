# 根包文件索引

这里列出根包的所有生产 Go 文件，按职责找入口，不按文件名猜。可独立运行的实现和测试优先放在 [各功能包](README.md#功能包索引)；根包负责跨包事务、系统边界和公开接口。

| 要改的职责 | 根包入口 | 先看这里 |
| --- | --- | --- |
| Manager 和返回结构 | [manager.go](manager.go)、[types.go](types.go)、[engine.go](engine.go) | 入口、ADB 绑定、引擎能力、公开数据结构；修改引擎的参数不进这里 |
| 操作锁和错误状态 | [operation_locks.go](operation_locks.go)、[error_details.go](error_details.go) | 启动、关机、磁盘整理和桥接共享实例锁；错误携带观察到的状态，不替代操作结果 |
| 启动与运行状态 | [start.go](start.go)、[boot_state.go](boot_state.go)、[boot_wait.go](boot_wait.go)、[start_progress.go](start_progress.go)、[process_lifecycle.go](process_lifecycle.go)、[status.go](status.go) | 单轮进度、接管、进程登记和就绪观察；独立规则在 [bootsetup](bootsetup/)、[bootready](bootready/)、[bootwait](bootwait/)、[runtimeproc](runtimeproc/)、[inststatus](inststatus/) |
| 宿主启动与窗口 | [launch.go](launch.go)、[window.go](window.go)、[window_orientation.go](window_orientation.go)、[window_closing_windows.go](window_closing_windows.go)、[window_closing_other.go](window_closing_other.go)、[windowctl_facade.go](windowctl_facade.go)、[overlay_facade.go](overlay_facade.go)、[overlay_facade_windows.go](overlay_facade_windows.go) | 两代引擎参数和拉起前的停止检查在 [hostlaunch](hostlaunch/)；窗口接线在 window.go，旋转是独立回调入口，关窗由两平台文件实现；窗口记录和进程校验在 [windowproc](windowproc/) |
| 创建、复制、删除与改设置 | [crud.go](crud.go)、[createinit.go](createinit.go)、[provision_facade.go](provision_facade.go)、[clone.go](clone.go)、[instance_delete.go](instance_delete.go)、[instance_update.go](instance_update.go) | 创建编号、取消、启停事务和进度在 [provision](provision/)；复制规则在 [clonetree](clonetree/)；删除文件范围与配置读写在各自入口 |
| 关机 | [stop.go](stop.go)、[stop_instance.go](stop_instance.go)、[stop_backend.go](stop_backend.go) | 保留持锁资格核对与 ADB 绑定；进程选定、回执和回退由 [shutdown](shutdown/) 执行 |
| 执行桥及恢复 | [bridge.go](bridge.go)、[bridge_backing.go](bridge_backing.go)、[bridge_recovery.go](bridge_recovery.go)、[bridge_update.go](bridge_update.go)、[bridgeboot.go](bridgeboot.go)、[bridge_next_control.go](bridge_next_control.go)、[bridge_next_lists.go](bridge_next_lists.go)、[bridgegames.go](bridgegames.go) | 多轮重启在 [bridgeboot](bridgeboot/)，文件清单与校验在 [bridgepayload](bridgepayload/)，恢复回执在 [bridgejournal](bridgejournal/)，离线备份和写回在 [bridgebackup](bridgebackup/)；Next 清单构建和回读统一在 bridge_next_lists.go |
| 客体设置与维护 | [afterboot.go](afterboot.go)、[afterboot_next.go](afterboot_next.go)、[ime.go](ime.go)、[guestsetup.go](guestsetup.go)、[regional_facade.go](regional_facade.go)、[guestbake.go](guestbake.go)、[guestfix.go](guestfix.go)、[guestlinker.go](guestlinker.go) | 上层绑定本轮操作；首启顺序、并行和就绪由 [bootsetup](bootsetup/) 执行；客体调优、桌面与输入法分别在 [guesttune](guesttune/)、[guesthome](guesthome/)、[guestime](guestime/) |
| 客体专用入口、服务与授权配置 | [installerx.go](installerx.go)、[directchain.go](directchain.go)、[nosigsegv.go](nosigsegv.go)、[next_services.go](next_services.go)、[next_service_boot.go](next_service_boot.go)、[kernelsu.go](kernelsu.go)、[kernelsu_next.go](kernelsu_next.go)、[kernelsu_next_bridge.go](kernelsu_next_bridge.go)、[kernelsu_next_libs.go](kernelsu_next_libs.go)、[kernelsu_proof.go](kernelsu_proof.go)、[approot_facade.go](approot_facade.go)、[gles32_facade.go](gles32_facade.go)、[playstore_facade.go](playstore_facade.go)、[appproxy_facade.go](appproxy_facade.go) | 各文件所属的操作不同。Next 服务的配置/载荷与本轮回执是两步；内核服务的现有授权、进程检查和写入顺序保持不变 |
| 私有 ADB、应用与文件 | [adbcmd.go](adbcmd.go)、[apps.go](apps.go)、[gameimport_facade.go](gameimport_facade.go)、[disk_facade.go](disk_facade.go)、[reclaim_facade.go](reclaim_facade.go)、[prefetch_facade.go](prefetch_facade.go) | ADB 客户端在 [internal/adb](../adb/)，安装和启动分别在 [apkinstall](apkinstall/)、[launchapp](launchapp/)；底层读写去对应功能包 |
| 日志、预检与守护 | [diag_facade.go](diag_facade.go)、[trace_facade.go](trace_facade.go)、[precheck_facade.go](precheck_facade.go)、[watch_facade.go](watch_facade.go)、[watch_facade_windows.go](watch_facade_windows.go) | 日志格式、选取和保留统一在 [diag](diag/)，监视和资源回收计划在 [watch](watch/) |

## 哪些测试留在根包

单包可复现的测试跟实现走，例如两代引擎参数的黄金输出、APK 路径和回读、进程判定、创建轨迹。根层测试主要检验 Manager 的持锁、跨包调用顺序和平台接线。例：[stop_create_test.go](stop_create_test.go) 检验锁与目标切换，[bootready_test.go](bootready_test.go) 检验就绪结果接线，[create_report_windows_test.go](create_report_windows_test.go) 依赖 [同包夹具](create_report_fixture_windows_test.go) 模拟调用；这些夹具不应为了迁目录成为生产 API。跨平台共用测试不与依赖特定系统的测试拼在一起。

## 留在根包的实际依赖

- **启动与调优**：start.go 仍持 Start/Stop 对应的锁，选择现存 QEMU 或新启动，持有同一轮标识、镜像设置、停止和取消状态。接管标记、重试、首启步骤、就绪复核已经下沉。afterboot.go 仍把具体的宿主、ADB 和客体操作按本轮模式绑定；不能把这些入口复制到多个包分别启动或接管。
- **创建和快照**：provision 负责占用到可用的事务；createinit.go 绑定实际 Verify 和 Stop 后端，status.go 选同一实例和进程的真实数据，交给 inststatus 统一判定。CLI 的返回结构仍在原包。
- **桥接与镜像**：bridge_recovery.go 继续取得原有锁、核对当前实例、调用真实恢复启动及进程观察，离线文件和载荷确认的规则独立。bridge.go/bridge_update.go 的入口把权限、客体脚本、镜像生命周期和跨重启互斥连在一起，不借整理复制或放宽这些入口。
- **平台和集成接线**：Windows 专属窗口/进程后端和各平台桩保留同名行为、不同编译条件；使用私有状态的集成夹具没有为了迁目录而暴露成生产 API。

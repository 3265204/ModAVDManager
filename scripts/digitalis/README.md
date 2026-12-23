# ARM64 到 x86-64 的 JIT 优化

[English](README.en.md)

ARM64 到 x86-64 的转译优化由 [Digitalis PR #20](https://github.com/DigitalisX64/platform_frameworks_libs_binary_translation/pull/20) 提供。Linux x86-64 上可以构建两种产物。Bionic 版用于兼容的 Android 17 AOSP 产品，glibc 版用于独立的 Linux 测试。[管理器 PR #551](https://github.com/ModAVD/ModAVDManager/pull/551) 默认的 Google Play 镜像自带另一套转译器。只编译管理器不会启用这些优化，脚本不改变管理器默认值和 Windows 路径。

[revisions.sh](revisions.sh) 固定了两种构建共用的原版和优化版提交。原版已包含上游的寄存器重命名与地址计算优化。优化版直接取自 Digitalis 的 PR 提交，不跟随分支变动。两级 JIT 减少了链表和状态机循环里的地址掩码、寄存器拷贝和标志读写，也优化了 NEON 与单精度融合乘加。

## 构建 Android 17 原生桥

在 Linux x86-64 上从管理器仓库根目录执行。需要 Git、Bash、Python 3、GNU coreutils、debugfs、fsck.erofs 及常规 AOSP 编译工具。为精简的 AOSP 源码、两份构建目录和镜像下载预留磁盘空间。路径不能包含空白字符。上游下载命令需要数 GB 流量，后续可以复用未修改的源码目录和两份依赖库目录。

```sh
set -eu
d="$PWD/scripts/digitalis"
. "$d/revisions.sh"
work=$(mktemp -d "$HOME/digitalis.XXXXXX")
tools="$work/digitalis_prebuilts"
git clone https://github.com/DigitalisX64/digitalis_prebuilts.git "$tools"
git -C "$tools" checkout --detach 631dc9b3fae1a55bff2aa9f67bc546a09c3365fc
python3 "$tools/scripts/fetch_source.py" --android android17 --jobs 4 \
    --top "$work/src" --bt-ref "$digitalis_base"
python3 "$tools/scripts/fetch_aosp_libs.py" --android android17 \
    --framework-out "$work/framework" --guest-out "$work/guest"
"$d/build-android.sh" --baseline "$tools" "$work/src" "$work/framework" "$work/guest" "$work"
"$d/build-android.sh" "$tools" "$work/src" "$work/framework" "$work/guest" "$work"
base=$(echo "$work"/digitalis-baseline.*)
candidate=$(echo "$work"/digitalis-candidate.*)
"$d/workloads/build-android.sh" "$base/aosp" "$work/cpu"
```

两次构建复用同一份精简 AOSP 源码。优化版通过上游下载工具单独拉取固定版本的转译器，只替换工作目录中的副本。每次构建都执行上游宿主测试，然后将 74 项产物打包到 `bundle/` 并校验。包内的 `SOURCES.json` 记录了转译器提交号、打包工具版本和输入库的哈希。脚本不会刷机或改写现有镜像。

分别把两个构建目录中 `bundle/digitalis-prebuilts/` 的内容放到对应 AOSP 产品源码的 `vendor/digitalis/prebuilts/`。按照 [Digitalis 集成说明](https://github.com/DigitalisX64/digitalis_prebuilts/tree/631dc9b3fae1a55bff2aa9f67bc546a09c3365fc#integrating-into-an-x86_64-aosp-product) 在 `BoardConfig.mk` 里声明客体 ABI。

```makefile
TARGET_NATIVE_BRIDGE_ARCH := arm64
TARGET_NATIVE_BRIDGE_ARCH_VARIANT := armv8-a
TARGET_NATIVE_BRIDGE_CPU_VARIANT := generic
TARGET_NATIVE_BRIDGE_ABI := arm64-v8a
```

在产品的 makefile 中，继承 `runtime_libart.mk` 之后加入 `$(call inherit-product, vendor/digitalis/prebuilts/digitalis-prebuilts.mk)`。按产品原有流程构建并签名。两个版本保持相同的基础镜像、CPU、内存、显示、GPU 和转译选项。

## 在 Linux 管理器中使用独立镜像

准备一个专用的 ModAVD 根目录，在其 `sdk/` 下安装官方 Linux Emulator 37.3.10 和 platform-tools。还需将 Preview 37.1.11（`emulators;17204250`）包内 `emulator/` 的全部内容放到 `sdk/emulator/engine-next/`，保留执行权限。把已集成 Digitalis 的 AOSP x86_64 产品导出为模拟器 SDK 镜像，将完整目录放到 `sdk/system-images/android-37.0/digitalis/x86_64/`。前面构建的 `bundle/` 是产品构建的输入，还需由产品的构建流程生成系统分区、内核、ramdisk 和启动验证数据。

目录中应有同一版本的 `system.img`、`vendor.img`、`ramdisk.img`、`kernel-ranchu`、`encryptionkey.img`、`source.properties`、`build.prop` 和产品所需的其他文件。管理器核对 API 37、x86_64、AOSP 的 `default` 标签、`libberberis_arm64.so`、ARM64 到 x86_64 的指令集映射和 ABI 列表。属性文件必须反映实际产品。开机后，测量脚本还会核对实例里转译库的 SHA-256。

在仓库根目录执行以下命令，`MODAVD_TEST_ROOT` 指向专用目录。

```sh
./build.sh cli
cli=out/linux-x64/modavd
"$cli" --root "$MODAVD_TEST_ROOT" check
"$cli" --root "$MODAVD_TEST_ROOT" create --index 0 --engine next \
    --memory 4G --cpu 4 --data-gb 16 --resolution 720 --dpi 240 --fps 60
"$cli" --root "$MODAVD_TEST_ROOT" start 0 --headless
"$cli" --root "$MODAVD_TEST_ROOT" status 0
```

先确认 `check` 报告 Digitalis 镜像可用。创建实例时，若同一 SDK 的 `system-images/android-37.0/google_apis_playstore/` 已存在，管理器仍选 Google Play，包括该目录安装不完整时。重启已有实例会检查它原来的路径，缺失时不会改用另一个镜像。不要覆盖正在使用的系统镜像。

## 测量 Android 上的 CPU 性能

使用隔离的 x86-64 API 37 测试实例。把 `PRIVATE_ADB_PORT` 设为专用 ADB 服务端口，`BASE_SERIAL` 和 `CANDIDATE_SERIAL` 分别设为两台测试模拟器的序列号。脚本核验转译库和测试程序的哈希，在临时目录中交替运行两种架构，结束后删除测试程序。复测时使用新的输出文件，跨冷启动轮换版本顺序。

```sh
bridge=bundle/digitalis-prebuilts/system/lib64/libberberis_arm64.so
python3 -I "$d/workloads/android.py" --bin-dir "$work/cpu" --processes 7 \
    -P "$PRIVATE_ADB_PORT" -s "$BASE_SERIAL" --bridge "$base/$bridge" \
    --output "$work/base.json"
python3 -I "$d/workloads/android.py" --bin-dir "$work/cpu" --processes 7 \
    -P "$PRIVATE_ADB_PORT" -s "$CANDIDATE_SERIAL" --bridge "$candidate/$bridge" \
    --baseline "$work/base.json" --output "$work/candidate.json"
python3 -B -I "$d/workloads/test_android.py"
```

五项单线程负载为 AOSP zlib 压缩和解压、Bionic 文件名匹配、无符号变长整数解码和网格寻路。两个架构使用相同的数据、Clang 版本和优化级别。每进程跑 10 次，包含两次预热在内的全部输出都必须一致。每项对预热后的耗时取算术平均，再对五项吞吐比取几何平均。`ARM gain` 表示相对原版的转译吞吐变化，`ARM/x64` 表示转译吞吐占同镜像原生 x86-64 的比例，`x64 gain` 显示原生对照的波动。实际游戏的平均帧率需要另测。

多轮冷启动时，按原版和候选版交替运行上面的命令。每次分别用 `base-1.json`、`candidate-1.json` 等独立文件名保存，并让 `--baseline` 指向对应的原版结果。以下命令从每轮原始耗时重新计算均值，保留全部计时样本。同组若混入其他转译库或程序，或两架构输出不一致，合并会失败。为避免重复计数，`--merge` 只接受每次独立运行的文件，拒绝已经合并的结果和同一文件的多个链接。

```sh
python3 -I "$d/workloads/android.py" --merge "$work"/base-[0-9]*.json \
    --output "$work/base-all.json"
python3 -I "$d/workloads/android.py" --merge "$work"/candidate-[0-9]*.json \
    --baseline "$work/base-all.json" --output "$work/candidate-all.json"
```

## 核对融合乘加的精度

在 Linux 上安装静态的 AArch64 用户态 QEMU 和 adb。接着使用同一台候选版测试实例。脚本对 65,536 组输入比较整个目标向量寄存器和 FPSR。测试覆盖标量、向量、按元素乘加、源与目标重叠、四种舍入方向、非规格化数刷新和默认 NaN 模式。

```sh
QEMU_AARCH64=qemu-aarch64-static ADB=adb \
    "$d/workloads/check-fma.sh" "$candidate/aosp" "$candidate/$bridge" \
    "$PRIVATE_ADB_PORT" "$CANDIDATE_SERIAL"
```

## 复测 Linux 版本

使用独立的 [Droiduin](https://github.com/allenguarnes/droiduin/tree/0c0841ffd1cdd9133c1eb4e3ae12023be3491f6b/bridge) 检出目录。需要 Git、curl、GNU Make、patch、Python 3、Clang、llvm-ar、静态 libc++ 和 libc++abi。验证时使用 Clang 23.1.7 和 Zig 0.13.0。工具链放入 PATH，LIBCXX 指向含 `include/c++/v1` 及 `lib/libc++.a`、`lib/libc++abi.a` 的前缀。路径不能含空格。

在管理器仓库根目录执行。首次运行会按 Droiduin 的固定版本下载依赖。脚本只共享下载缓存，为两版分别导出源文件和构建目录。

```sh
tmp=$(mktemp -d)
git clone https://github.com/allenguarnes/droiduin.git "$tmp/droiduin"
git -C "$tmp/droiduin" checkout --detach 0c0841ffd1cdd9133c1eb4e3ae12023be3491f6b
d=scripts/digitalis
LIBCXX=/path/to/libcxx "$d/build.sh" "$tmp/droiduin"
work=$(echo "$tmp"/droiduin/target/bridge/compare.*)
ulimit -c 0
"$d/workloads/build.sh" "$work"
python3 -B "$d/workloads/run.py" "$work" --runs 11
```

脚本先选择 Digitalis 提交，再由 Droiduin 应用 glibc 兼容改动。构建时自动运行两级 JIT 的宿主测试，优化版还会运行寄存器溢出、拷贝和局部优化器测试。两版的输入和输出中间表示会逐字节比较。可用 `"$d/measure.sh" "$work"` 单独重测。合成块含 193 条指令，访问 8 个客体槽位。每个进程先预热 100 个块，再对 1,000 个新块单独计时局部访问消除阶段，取七对交替进程均值的中位数。该时间只覆盖一个编译阶段。

程序测试使用同一份 [C 源码](workloads/cpu.c)，ARM64 采用基准指令集，原生 x64 使用 `-mcpu=native`。原生、基线和优化版轮换执行，每个进程运行 30 轮，全部校验结果，去掉前 10 轮后取中位数，再取各进程的中位数。吞吐占比等于原生耗时除以转译耗时。数据和二进制哈希写入 `$work/comparison.json`。这些 CPU 负载不含 Android 图形栈，不能推算游戏帧率。

全量宿主测试可分别运行 `baseline/bin/berberis_arm64_host_tests` 和 `candidate/bin/berberis_arm64_host_tests`。验证环境中两个版本都在 `GuestThreadManager.GlibcHostStaticTlsIsPerThreadTid` 失败，返回 0 而测试预期为线程 ID。

## 混合整数负载

[CoreMark](https://github.com/eembc/coremark#run-rules) 在同一个程序里测试链表、矩阵、状态机和校验。接续前面的构建步骤，使用 Zig 0.13.0 生成两个架构的二进制。下面各执行一次性能和验证种子。确认每次输出 `Correct operation validated` 且耗时至少 10 秒。正式比较时，将性能种子的执行顺序轮换三次，按 `Iterations/Sec` 取中位数。默认构建的基线为未打补丁的 Digitalis。要单独测量 0004 的贡献，使用应用前三份补丁的构建产物作为对照。

```sh
git clone https://github.com/eembc/coremark.git "$tmp/coremark"
git -C "$tmp/coremark" checkout --detach 96a71e474305e2ba177bcc5427a46f5429582bc8
(
  set -eu
  cd "$tmp/coremark"
  md5sum -c coremark.md5
  for arch in aarch64 x86_64; do
    opts="-target $arch-linux-musl -O3 -static -fno-pie -no-pie"
    if [ "$arch" = x86_64 ]; then opts="$opts -mcpu=native"; fi
    zig cc $opts -Ilinux -Iposix -I. -DITERATIONS=0 -DPERFORMANCE_RUN=1 \
      "-DFLAGS_STR=\"$opts\"" core_list_join.c core_main.c core_matrix.c core_state.c \
      core_util.c posix/core_portme.c -o "$work/coremark-$arch"
  done
)
for seed in 0 0x3415; do
  "$work/coremark-x86_64" "$seed" "$seed" 0x66 600000 7 1 2000
  for variant in baseline candidate; do
    LD_LIBRARY_PATH="$work/$variant/lib" "$work/$variant/bin/berberis_program_runner_arm64" \
      "$work/coremark-aarch64" "$seed" "$seed" 0x66 240000 7 1 2000
  done
done
```

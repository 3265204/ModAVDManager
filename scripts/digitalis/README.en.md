# ARM64 to x86-64 JIT optimizations

[简体中文](README.md)

The patch [series](series) targets [Digitalis for Android 17](https://github.com/DigitalisX64/platform_frameworks_libs_binary_translation/tree/8d41ecf7d6f07191da6430ad86317fcb5b61d4be). It builds on x86-64 Linux for two environments. Use the Bionic bundle in a compatible AOSP product. The glibc runner is for standalone Linux tests. The Google Play image used by [manager PR #551](https://github.com/ModAVD/ModAVDManager/pull/551) ships a different translator. Building the manager alone does not enable these changes. The scripts leave Windows and the manager defaults untouched.

- [0001-neon.patch](0001-neon.patch) shortens NEON variable shifts in both JIT tiers, optimizes XTN narrowing, clears upper scalar bits and simplifies pointer untagging and NaN checks. The AVX2, SSSE3 and BMI2 paths check host capabilities.
- [0002-context.patch](0002-context.patch) scans only populated guest register mappings and forwards full-width copies with a single read inside a basic block. A final layout pass moves cold blocks out of the normal path while preserving fault locations and recovery edges.
- [0003-integer.patch](0003-integer.patch) uses conditional moves for common integer selects in both JIT tiers. The heavy optimizer reuses comparison flags, tests ARM flags at their stored 16-bit width, and removes redundant 32-bit register copies and unused flag captures.
- [0004-loops.patch](0004-loops.patch) reuses untagged addresses, forwards short-lived spills, and removes duplicate zero tests in pointer and state-machine loops. Integer subtraction on a proven equality edge yields a constant NZCV value. The optimizer preserves direct entries and memory recovery points. The lite tier can strip pointer tags with BZHI on BMI2 hosts.
- [0005-android-jit.patch](0005-android-jit.patch) shares address masking on hosts without BMI2, reuses a common base for paired accesses and reduces temporary register traffic for shifts and region exits. Each memory instruction keeps its own recovery point.
- [0006-fma.patch](0006-fma.patch) keeps common scalar and vector single-precision fused multiply-adds in the Lite JIT on x86-64 CPUs without hardware FMA. It forms exact products in binary64 and handles rounding midpoints, tiny results and special inputs separately to preserve single rounding and floating-point exceptions.
- [0007-fp-reuse.patch](0007-fp-reuse.patch) forwards committed results between adjacent floating-point instructions. The slow path reloads results on demand. Division and square root still handle default NaNs.
- [0008-integer-branches.patch](0008-integer-branches.patch) improves unsigned bounds checks, integer conditional selects and short-lived spills. The optimizer retains the original paths for direct branch entries, uncertain operand signs and unrecognized memory operands.
- [0009-fp-lanes.patch](0009-fp-lanes.patch) preserves floating-point status when the interpreter executes indexed vector multiply-adds. For two-lane single-precision operations, both JIT tiers keep inactive lanes from raising spurious exceptions.
- [0010-copy-width.patch](0010-copy-width.patch) preserves the zero extension of a 32-bit write when a subsequent copy can use the full 64-bit register. The copy may be classified as a 32-bit operation even when it emits a 64-bit move.

## Build the Android 17 Native Bridge

Run from the manager repository root on Linux x86-64. Use Git, Bash, Python 3, GNU patch and coreutils, debugfs, fsck.erofs and the usual AOSP host build tools. Use a filesystem with space for the reduced AOSP source, two builds and the image downloads. Paths must have no whitespace. The upstream fetch commands download several gigabytes. Reuse the unmodified source tree and the two library directories in subsequent runs.

```sh
set -eu
d="$PWD/scripts/digitalis"
work=$(mktemp -d "$HOME/digitalis.XXXXXX")
tools="$work/digitalis_prebuilts"
git clone https://github.com/DigitalisX64/digitalis_prebuilts.git "$tools"
git -C "$tools" checkout --detach 631dc9b3fae1a55bff2aa9f67bc546a09c3365fc
python3 "$tools/scripts/fetch_source.py" --android android17 --jobs 4 \
    --top "$work/src" --bt-ref 8d41ecf7d6f07191da6430ad86317fcb5b61d4be
python3 "$tools/scripts/fetch_aosp_libs.py" --android android17 \
    --framework-out "$work/framework" --guest-out "$work/guest"
"$d/build-android.sh" --baseline "$tools" "$work/src" "$work/framework" "$work/guest" "$work"
"$d/build-android.sh" "$tools" "$work/src" "$work/framework" "$work/guest" "$work"
base=$(echo "$work"/digitalis-baseline.*)
candidate=$(echo "$work"/digitalis-candidate.*)
"$d/workloads/build-android.sh" "$base/aosp" "$work/cpu"
```

Each invocation builds in a fresh directory, runs the upstream host tests, then packages and verifies the 74 artifacts under `bundle/`. The bundle includes `SOURCES.json` with hashes for the input libraries and applied patches. The scripts neither flash a device nor replace files in an existing image.

For each image, put the contents of `bundle/digitalis-prebuilts/` in `vendor/digitalis/prebuilts/` in a separate, matching AOSP product tree. Follow the [Digitalis integration instructions](https://github.com/DigitalisX64/digitalis_prebuilts/tree/631dc9b3fae1a55bff2aa9f67bc546a09c3365fc#integrating-into-an-x86_64-aosp-product). Declare the guest ABI in `BoardConfig.mk`.

```makefile
TARGET_NATIVE_BRIDGE_ARCH := arm64
TARGET_NATIVE_BRIDGE_ARCH_VARIANT := armv8-a
TARGET_NATIVE_BRIDGE_CPU_VARIANT := generic
TARGET_NATIVE_BRIDGE_ABI := arm64-v8a
```

After `runtime_libart.mk`, inherit `$(call inherit-product, vendor/digitalis/prebuilts/digitalis-prebuilts.mk)` in the product makefile. Build and sign the product using its normal process. Keep the base image, CPU, memory, display, GPU and translator options identical between the two builds.

## Use a separate image with the Linux manager

Install the official Linux Emulator 37.3.10 and platform-tools under `sdk/` in a dedicated ModAVD root. Export your AOSP x86_64 product with Digitalis as an emulator SDK image and place the complete directory at `sdk/system-images/android-37.0/digitalis/x86_64/`. The `bundle/` built above is an input to the product build, which produces the system partitions, kernel, ramdisk and verified boot data.

Keep `system.img`, `vendor.img`, `ramdisk.img`, `kernel-ranchu`, `source.properties`, `build.prop` and any other required product files together from the same build. The manager checks API 37, x86_64, the AOSP `default` tag, `libberberis_arm64.so`, the ARM64 to x86_64 instruction set mapping and the ABI list. The property files must describe the actual product. After boot, the measurement script also checks the SHA-256 digest of the translator inside the emulator.

Set `MODAVD_TEST_ROOT` to the dedicated directory and run these commands from the repository root.

```sh
./build.sh cli
cli=out/linux-x64/modavd
"$cli" --root "$MODAVD_TEST_ROOT" check
"$cli" --root "$MODAVD_TEST_ROOT" create --index 0 --engine next \
    --memory 4G --cpu 4 --data-gb 16 --resolution 720 --dpi 240 --fps 60
"$cli" --root "$MODAVD_TEST_ROOT" start 0 --headless
"$cli" --root "$MODAVD_TEST_ROOT" status 0
```

Verify that `check` reports Digitalis as installed before creating an instance. An existing `system-images/android-37.0/google_apis_playstore/` directory in the same SDK retains priority for new instances, even during a partial installation. Existing instances always check their original paths and cannot switch to a different image if the original is missing. Keep images in use intact.

## Measure Android CPU performance

Use isolated x86-64 API 37 emulators. Set `PRIVATE_ADB_PORT` to their private ADB server port and `BASE_SERIAL` and `CANDIDATE_SERIAL` to the respective emulator serials. The runner checks the bridge and executable hashes, runs both architectures alternately in a temporary directory, then removes the test binaries. Use a new output path on each run. Alternate the order across cold boots.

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

The five single-threaded tasks use AOSP zlib compression and decompression, Bionic filename matching, unsigned varint decoding and grid search. Both ABIs use the same input, Clang version and optimization level. Each process runs ten trials. All outputs must agree, including the two warmups. The script averages the remaining durations for each task and takes the geometric mean of the five throughput ratios. `ARM gain` compares translated throughput with the baseline. `ARM/x64` compares it with native x86-64 in the same image. `x64 gain` shows drift in the native control. These ratios do not predict a game's average FPS.

For multiple cold starts, alternate baseline and candidate runs. Save each measurement under a new name such as `base-1.json` or `candidate-1.json` and point `--baseline` at the matching baseline. These commands recompute the means from all timed samples. Merging rejects different bridges or binaries within a group and any output mismatch across architectures. To avoid double counting, `--merge` expects individual runs. It rejects previously pooled inputs and multiple links to the same file.

```sh
python3 -I "$d/workloads/android.py" --merge "$work"/base-[0-9]*.json \
    --output "$work/base-all.json"
python3 -I "$d/workloads/android.py" --merge "$work"/candidate-[0-9]*.json \
    --baseline "$work/base-all.json" --output "$work/candidate-all.json"
```

## Check fused multiply-add accuracy

Install a static AArch64 user-mode QEMU and adb on Linux. Use the same candidate instance. The script compares the entire destination vector register and FPSR for 65,536 inputs. It covers scalar, vector and indexed operations, overlapping operands, all four rounding directions, flush-to-zero and default NaN modes.

```sh
QEMU_AARCH64=qemu-aarch64-static ADB=adb \
    "$d/workloads/check-fma.sh" "$candidate/aosp" "$candidate/$bridge" \
    "$PRIVATE_ADB_PORT" "$CANDIDATE_SERIAL"
```

## Reproduce on Linux

Use a dedicated [Droiduin](https://github.com/allenguarnes/droiduin/tree/0c0841ffd1cdd9133c1eb4e3ae12023be3491f6b/bridge) checkout. Install Git, curl, GNU Make, patch, Python 3, Clang, llvm-ar, static libc++ and libc++abi. Validation used Clang 23.1.7 and Zig 0.13.0. Put the toolchain on PATH and set LIBCXX to the prefix containing `include/c++/v1`, `lib/libc++.a` and `lib/libc++abi.a`. Use paths without spaces.

Run from the manager repository root. The initial build downloads Droiduin's pinned inputs. The variants share a download cache and have separate source and build directories.

```sh
tmp=$(mktemp -d)
git clone https://github.com/allenguarnes/droiduin.git "$tmp/droiduin"
git -C "$tmp/droiduin" checkout --detach 0c0841ffd1cdd9133c1eb4e3ae12023be3491f6b
d=scripts/digitalis
LIBCXX=/path/to/libcxx "$d/build.sh" "$tmp/droiduin"
work=$(echo "$tmp"/droiduin/target/bridge/compare.*)
ulimit -c 0
"$work/candidate/bin/berberis_arm64_host_tests" --gtest_filter='*Heavy*:*Lite*'
"$d/workloads/build.sh" "$work"
python3 -B "$d/workloads/run.py" "$work" --runs 11
```

The build runs the local optimizer and copy tests and compares input and output IR. Rerun this part with `"$d/measure.sh" "$work"`. Each synthetic block contains 193 instructions and accesses eight guest slots. Each process warms up on 100 blocks and times only local guest access elimination on 1,000 fresh blocks. The result is the median of process means across seven alternating pairs. This isolates a single compiler pass.

The program benchmark builds the same [C source](workloads/cpu.c) for baseline ARM64 and native x64 with `-mcpu=native`. It rotates native, baseline and candidate runs and checks all 30 iterations per process. After discarding 10 warmup iterations it takes the median per process, then the median across processes. Relative throughput equals native time divided by translated time. Raw data and binary hashes go to `$work/comparison.json`. These CPU workloads exclude the Android graphics stack and cannot predict game frame rates.

For full host tests run `baseline/bin/berberis_arm64_host_tests` and `candidate/bin/berberis_arm64_host_tests` in the comparison directory. In the validation environment both variants failed `GuestThreadManager.GlibcHostStaticTlsIsPerThreadTid` with zero where the test expected a thread ID.

## Mixed integer workload

[CoreMark](https://github.com/eembc/coremark#run-rules) combines list traversal, matrices, state transitions and checksums. After the build above, use Zig 0.13.0 to compile for both architectures. The example runs the performance and validation seeds once each. Check each run for `Correct operation validated` and a duration of at least 10 seconds. For a comparison, rotate the order over three performance runs and take the median of `Iterations/Sec`. The default baseline is unmodified Digitalis. To isolate 0004, compare against a build with the first three patches applied.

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

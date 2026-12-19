#!/usr/bin/env bash
# Linux x86_64, Clang and static libc++. Use a dedicated Droiduin checkout.
set -euo pipefail
ulimit -c 0
export PYTHONDONTWRITEBYTECODE=1
if (( $# != 1 )); then
    echo "usage: LIBCXX=/prefix $0 DROIDUIN_CHECKOUT" >&2
    exit 2
fi
here=$(cd -- "$(dirname -- "$0")" && pwd -P)
repo=$(cd -- "$1" && pwd -P)
bridge="$repo/target/bridge"
LIBCXX=${LIBCXX:-$bridge/libcxx/usr}
if [[ ! -d "$LIBCXX/include/c++/v1" || ! -f "$LIBCXX/lib/libc++.a" || ! -f "$LIBCXX/lib/libc++abi.a" ]]; then
    echo "Set LIBCXX to the prefix containing include/c++/v1, lib/libc++.a and lib/libc++abi.a" >&2
    exit 2
fi
LIBCXX=$(cd -- "$LIBCXX" && pwd -P)
# Droiduin generates unquoted paths in make recipes.
if [[ ! -f "$repo/bridge/tools/bp.py" || "$repo$LIBCXX" =~ [[:space:]] ]]; then
    echo "Provide a Droiduin checkout and toolchain paths without whitespace" >&2
    exit 2
fi
mkdir -p "$bridge/dl"
work=$(mktemp -d "$bridge/compare.XXXXXX")
echo "Working directory: $work"

# Fresh export, even if an existing Droiduin build has local modifications.
# Only downloaded inputs are shared. No original sources or objects are patched.
ln -s "$bridge/dl" "$work/dl"
DROIDUIN_BRIDGE_DIR="$work" sh "$repo/bridge/build.sh" src
bt=frameworks/libs/binary_translation
cp -a "$work/src" "$work/src-candidate"
while IFS= read -r change; do
    patch --batch --forward --fuzz=0 -d "$work/src-candidate/$bt" -p1 < "$here/$change"
    if [[ "$change" == 0002-context.patch ]]; then
        # Share the corrected SIMD pressure test without requiring the baseline
        # to implement the store forwarding introduced by 0008.
        test_src="$bt/cpu_emulation/backend/x86_64/local_guest_context_optimizer_test.cc"
        cp "$work/src-candidate/$test_src" "$work/src/$test_src"
    fi
done < "$here/series"

# Keep the host ABI and initialization semantics used by bridge/build.sh.
flags="-O2 -g1 -fPIC -DANDROID -DNDEBUG -UDEBUG -fno-exceptions -fno-strict-aliasing"
flags+=" -ffp-contract=off -ftrivial-auto-var-init=zero -fno-omit-frame-pointer -Wno-everything"
build_variant() {
    local src=$1 out=$2
    cat "$here/pass.bp" >> "$src/Android.bp"
    cp "$here/latency.cc" "$src/"
    mkdir -p "$out"
    "${CXX:-clang++}" --version > "$out/toolchain.flags"
    python3 -I "$repo/bridge/tools/bp.py" "$src" "$out" libberberis_arm64 \
        berberis_program_runner_arm64 berberis_arm64_host_tests context_latency context_tests > "$out/build.mk"
    make -s -j"${JOBS:-6}" -f "$out/build.mk" CC="${CC:-clang}" CXX="${CXX:-clang++}" AR="${AR:-llvm-ar}" \
        CFLAGS="$flags" ASFLAGS="-fPIC" CXXFLAGS="$flags -nostdinc++ -isystem $LIBCXX/include/c++/v1" \
        LDFLAGS="-Wl,-z,noexecstack -nostdlib++ -L$LIBCXX/lib -Wl,-Bstatic -lc++ -lc++abi -Wl,-Bdynamic -lpthread -ldl -lrt -lm"
    # The full upstream test binary resolves these relative to its own directory.
    (cd "$src/$bt" && cp --parents cpu_emulation/decoder/arm64_test/arm64_decoder_{encodings,undefined_baseline}.txt \
        cpu_emulation/heavy_optimizer/arm64/arm64_tier_coverage.txt "$out/bin")
}
build_variant "$work/src" "$work/baseline"
build_variant "$work/src-candidate" "$work/candidate"
"$here/measure.sh" "$work"

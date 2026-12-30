#!/usr/bin/env bash
# Cross-build the vendored TinyASR Rust runtime for HarmonyOS and iOS:
#   modules/tinyasr/build.sh ohos [output.so]
#   modules/tinyasr/build.sh ios  [output-dir]
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
manifest="$root/modules/tinyasr/rust/Cargo.toml"
target_dir="$root/build/tinyasr/cargo"

build_ohos() {
  local ndk="${DEVECO_SDK_HOME:?Set DEVECO_SDK_HOME to the SDK directory}/default/openharmony/native"
  local cc="$ndk/llvm/bin/aarch64-unknown-linux-ohos-clang"
  local dest="${1:-$root/build/tinyasr/ohos/arm64-v8a/libtinyasr.so}"
  mkdir -p "$(dirname "$dest")"
  CARGO_TARGET_AARCH64_UNKNOWN_LINUX_OHOS_LINKER="$cc" \
  CARGO_TARGET_AARCH64_UNKNOWN_LINUX_OHOS_RUSTFLAGS="-C link-arg=-Wl,-soname,libtinyasr.so" \
    cargo build --manifest-path "$manifest" --release --locked --offline \
      --target aarch64-unknown-linux-ohos --target-dir "$target_dir"
  local lib="$target_dir/aarch64-unknown-linux-ohos/release/libtinyasr.so"
  if "$ndk/llvm/bin/llvm-readelf" -r "$lib" | grep -q TPREL; then
    echo 'HarmonyOS cannot load libtinyasr.so: it has initial-exec TLS' >&2
    exit 1
  fi
  cp "$lib" "$dest"
  chmod 755 "$dest"
  echo "$dest"
}

build_ios() {
  local min=18.0
  local out="${1:-$root/build/tinyasr/ios}"
  local headers="$out/headers"
  rm -rf "$out/TinyASR.xcframework" "$headers"
  mkdir -p "$out/iphoneos" "$out/iphonesimulator" "$headers"
  cp "$root/modules/tinyasr/rust/include/tinyasr.h" "$root/modules/tinyasr/rust/include/tinylid.h" "$headers/"
  cat >"$headers/actaviva_vad.h" <<'EOF'
#ifndef ACTAVIVA_VAD_H
#define ACTAVIVA_VAD_H
#include <stddef.h>
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif
int32_t actaviva_vad(const uint8_t *data, size_t len, const float *audio, size_t n, float *out, size_t capacity);
#ifdef __cplusplus
}
#endif
#endif
EOF
  cat >"$headers/module.modulemap" <<'EOF'
module TinyASR {
  header "tinyasr.h"
  header "tinylid.h"
  header "actaviva_vad.h"
  export *
}
EOF
  local pair triple sdk lib
  for pair in "aarch64-apple-ios:iphoneos" "aarch64-apple-ios-sim:iphonesimulator"; do
    triple="${pair%%:*}"
    sdk="${pair#*:}"
    IPHONEOS_DEPLOYMENT_TARGET="$min" \
      cargo rustc --manifest-path "$manifest" --release --locked --offline \
        --target "$triple" --target-dir "$target_dir" --lib --crate-type staticlib
    lib="$target_dir/$triple/release/libtinyasr.a"
    cp "$lib" "$out/$sdk/libtinyasr.a"
  done
  xcodebuild -create-xcframework \
    -library "$out/iphoneos/libtinyasr.a" -headers "$headers" \
    -library "$out/iphonesimulator/libtinyasr.a" -headers "$headers" \
    -output "$out/TinyASR.xcframework" >/dev/null
  echo "$out/TinyASR.xcframework"
}

case "${1:-}" in
  ohos) build_ohos "${2:-}" ;;
  ios)  build_ios "${2:-}" ;;
  *)
    echo "Usage: $0 <ohos [output.so] | ios [output-dir]>" >&2
    exit 2
    ;;
esac

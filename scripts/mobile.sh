#!/usr/bin/env bash
# Build the shared library for the native clients into build/mobile:
#   scripts/mobile.sh ios       ActaVivaCore.xcframework, device and simulator
#   scripts/mobile.sh android   arm64-v8a/libactaviva_core.so
#   scripts/mobile.sh harmony   arm64-v8a/libactaviva_core.so
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
out="$root/build/mobile"
tags='mobile sqlite_fts5 sqlite_omit_load_extension'
flags='-s -w'
if [[ -n "${ACTAVIVA_RELEASE_TAG:-}" ]]; then
  flags+=" $(bun scripts/version.ts release "$ACTAVIVA_RELEASE_TAG")"
fi

ios() {
  local min=18.0 args=()
  rm -rf "$out/ios"
  bash modules/tinyasr/build.sh ios "$out/tinyasr/ios" >/dev/null
  for sdk in iphoneos iphonesimulator; do
    local dir="$out/ios/$sdk" target="arm64-apple-ios$min"
    [[ $sdk == iphonesimulator ]] && target+=-simulator
    mkdir -p "$dir/headers"
    local c; c="-isysroot $(xcrun --sdk $sdk --show-sdk-path) -target $target"
    # SQLite only warns that iOS has no gethostuuid, which it does without.
    GOOS=ios GOARCH=arm64 CGO_ENABLED=1 CC="$(xcrun --sdk $sdk --find clang)" CGO_CFLAGS="$c -O2 -Wno-#warnings" CGO_LDFLAGS="$c" \
      go build -trimpath -tags "$tags" -ldflags "$flags" -buildmode=c-archive -o "$dir/libActaVivaCoreGo.a" ./cmd/mobile
    libtool -no_warning_for_no_symbols -static -o "$dir/libActaVivaCore.a" \
      "$dir/libActaVivaCoreGo.a" "$out/tinyasr/ios/$sdk/libtinyasr.a"
    rm -f "$dir/libActaVivaCoreGo.a"
    mv "$dir/libActaVivaCoreGo.h" "$dir/headers/ActaVivaCore.h"
    printf 'module ActaVivaCore {\n  header "ActaVivaCore.h"\n  link framework "CoreFoundation"\n  link framework "Security"\n  link "resolv"\n  export *\n}\n' > "$dir/headers/module.modulemap"
    args+=(-library "$dir/libActaVivaCore.a" -headers "$dir/headers")
  done
  xcodebuild -create-xcframework "${args[@]}" -output "$out/ios/ActaVivaCore.xcframework" >/dev/null
  bash ios/resources.sh
  bash ios/speech.sh
  echo "$out/ios/ActaVivaCore.xcframework"
}

# Android 15 and later may have 16 KB pages.
android() {
  local ndk="${ANDROID_NDK_HOME:?Set ANDROID_NDK_HOME to the NDK}" bin
  bin=$(echo "$ndk"/toolchains/llvm/prebuilt/*/bin)
  mkdir -p "$out/android/arm64-v8a"
  bun scripts/strings.ts --android
  bun android/resources.ts
  local target=aarch64-linux-android lib="$out/android/arm64-v8a"
  CARGO_TARGET_DIR="$out/tinyasr" CARGO_TARGET_AARCH64_LINUX_ANDROID_LINKER="$bin/aarch64-linux-android29-clang" \
    RUSTFLAGS="-C link-arg=-Wl,-z,max-page-size=16384,-soname,libtinyasr.so" \
    cargo build --manifest-path modules/tinyasr/rust/Cargo.toml --locked --offline --release --target "$target"
  cp "$out/tinyasr/$target/release/libtinyasr.so" "$lib/"
  CGO_LDFLAGS="-L$lib" \
  GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC="$bin/aarch64-linux-android29-clang" \
    go build -trimpath -tags "$tags" -ldflags "$flags -extldflags=-Wl,-z,max-page-size=16384,-soname,libactaviva_core.so" \
    -buildmode=c-shared -o "$out/android/arm64-v8a/libactaviva_core.so" ./cmd/mobile
  echo "$out/android/arm64-v8a/libactaviva_core.so"
}

harmony() {
  local ndk="${DEVECO_SDK_HOME:?Set DEVECO_SDK_HOME to the SDK directory}/default/openharmony/native" overlay lib
  lib="$out/harmony/arm64-v8a/libactaviva_core.so"
  mkdir -p "$out/harmony/arm64-v8a"
  overlay=$(python3 -I harmony/native/go/overlay.py "$(go env GOROOT)" "$out/harmony/overlay")
  GOOS=linux GOARCH=arm64 CGO_ENABLED=1 CC="$ndk/llvm/bin/aarch64-unknown-linux-ohos-clang" \
    go build -overlay "$overlay" -trimpath -tags "$tags ohos" -ldflags "$flags -extldflags=-Wl,-soname,libactaviva_core.so" \
    -buildmode=c-shared -o "$lib" ./cmd/mobile
  # The system refuses to load a library with a fixed thread slot.
  if "$ndk/llvm/bin/llvm-readelf" -r "$lib" | grep -q TPREL; then
    echo 'HarmonyOS cannot load this library: it still has initial-exec TLS' >&2
    exit 1
  fi
  echo "$lib"
}

for platform in "${@:?Name ios, android or harmony}"; do
  case "$platform" in
    ios | android | harmony) "$platform" ;;
    *) echo "Unknown platform: $platform" >&2; exit 1 ;;
  esac
done

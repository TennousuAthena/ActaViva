#!/usr/bin/env bash
# Build TinyASR for iOS device and simulator, verify device static linking,
# and run the minimal verification app in the specified iOS Simulator.
# Usage: modules/tinyasr/verify/ios/run.sh <simulator-udid> <packs-dir> <audio-dir>
set -euo pipefail

root=$(cd "$(dirname "$0")/../../../.." && pwd)
cd "$root"

device=${1:?Provide simulator UDID or name}
packs=${2:?Provide TinyASR packs directory}
audio=${3:?Provide synthetic audio directory}

min=18.0
out="$root/build/tinyasr/verify-ios"
rm -rf "$out"
mkdir -p "$out"

bash modules/tinyasr/build.sh ios "$root/build/tinyasr/ios"

for sdk in iphoneos iphonesimulator; do
  dir="$out/$sdk"
  target="arm64-apple-ios$min"
  [[ $sdk == iphonesimulator ]] && target+=-simulator
  mkdir -p "$dir/headers"
  cflags="-isysroot $(xcrun --sdk "$sdk" --show-sdk-path) -target $target"
  GOOS=ios GOARCH=arm64 CGO_ENABLED=1 CC="$(xcrun --sdk "$sdk" --find clang)" \
    CGO_CFLAGS="$cflags -O2 -Wno-#warnings" CGO_LDFLAGS="$cflags" \
    go build -trimpath -tags 'harmony sqlite_fts5 sqlite_omit_load_extension' \
      -ldflags '-s -w' -buildmode=c-archive \
      -o "$dir/libTinyASRVerifyGo.a" ./modules/tinyasr/verify/ios
  libtool -no_warning_for_no_symbols -static -o "$dir/libTinyASRVerify.a" \
    "$dir/libTinyASRVerifyGo.a" "$root/build/tinyasr/ios/$sdk/libtinyasr.a"
  mv "$dir/libTinyASRVerifyGo.h" "$dir/headers/TinyASRVerify.h"
  printf 'module TinyASRVerifyCore {\n  header "TinyASRVerify.h"\n  link framework "CoreFoundation"\n  link framework "Security"\n  link "resolv"\n  export *\n}\n' \
    >"$dir/headers/module.modulemap"
done

# Verify device slice links cleanly against the iphoneos SDK (no real device needed).
xcrun --sdk iphoneos swiftc -parse-as-library -swift-version 6 -target "arm64-apple-ios$min" \
  -I "$out/iphoneos/headers" modules/tinyasr/verify/ios/VerifyApp.swift \
  "$out/iphoneos/libTinyASRVerify.a" -Xlinker -dead_strip -o "$out/VerifyDevice"

# Package and run the simulator app.
app="$out/TinyASRVerify.app"
id="moe.kiwi.actaviva.tinyasr-verify"
mkdir -p "$app/packs" "$app/audio"
xcrun --sdk iphonesimulator swiftc -parse-as-library -swift-version 6 -target "arm64-apple-ios$min-simulator" \
  -I "$out/iphonesimulator/headers" modules/tinyasr/verify/ios/VerifyApp.swift \
  "$out/iphonesimulator/libTinyASRVerify.a" -Xlinker -dead_strip -o "$app/TinyASRVerify"

for f in silero_vad.onnx.gz tinylid.bin.gz zh.tzf.gz ja.tzf.gz; do
  cp "$packs/$f" "$app/packs/$f"
done
cp "$audio/zh_normal.wav" "$audio/ja_normal.wav" "$app/audio/"

plutil -create xml1 "$app/Info.plist"
for pair in CFBundleIdentifier=$id CFBundleExecutable=TinyASRVerify CFBundleName=TinyASRVerify CFBundlePackageType=APPL CFBundleVersion=1 CFBundleShortVersionString=1.0 MinimumOSVersion=$min; do
  plutil -insert "${pair%%=*}" -string "${pair#*=}" "$app/Info.plist"
done
plutil -insert UILaunchScreen -dictionary "$app/Info.plist"
plutil -insert UIApplicationSceneManifest -json '{"UIApplicationSupportsMultipleScenes":false}' "$app/Info.plist"
codesign -s - "$app"

xcrun simctl bootstatus "$device" -b >/dev/null
trap 'xcrun simctl uninstall "$device" "$id" >/dev/null 2>&1 || true' EXIT
xcrun simctl install "$device" "$app"
xcrun simctl launch --console-pty "$device" "$id" | grep '^TINYASR_VERIFY ' | sed 's/^TINYASR_VERIFY //'

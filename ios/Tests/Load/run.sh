#!/usr/bin/env bash
# Usage: ios/Tests/Load/run.sh <simulator name or UDID>, after scripts/mobile.sh ios
set -euo pipefail
cd "$(dirname "$0")/../../.."
device=${1:?Name a simulator}
app=build/mobile/ios/Load.app id=moe.kiwi.actaviva.load
slice=$(echo build/mobile/ios/ActaVivaCore.xcframework/ios-arm64-simulator)
rm -rf "$app"; mkdir -p "$app"
xcrun --sdk iphonesimulator swiftc -parse-as-library -swift-version 6 -target arm64-apple-ios18.0-simulator -I "$slice/Headers" \
  ios/Core/Library.swift ios/Tests/Load/Load.swift "$slice/libActaVivaCore.a" -o "$app/Load"
plutil -create xml1 "$app/Info.plist"
for pair in CFBundleIdentifier=$id CFBundleExecutable=Load CFBundleName=Load CFBundlePackageType=APPL CFBundleVersion=1 CFBundleShortVersionString=1.0 MinimumOSVersion=18.0; do
  plutil -insert "${pair%%=*}" -string "${pair#*=}" "$app/Info.plist"
done
plutil -insert UILaunchScreen -dictionary "$app/Info.plist"
plutil -insert UIApplicationSceneManifest -json '{"UIApplicationSupportsMultipleScenes":false}' "$app/Info.plist"
codesign -s - "$app"
xcrun simctl bootstatus "$device" -b >/dev/null
trap 'xcrun simctl uninstall "$device" $id' EXIT
xcrun simctl install "$device" "$app"
for run in first again; do echo "== $run"; xcrun simctl launch --console-pty "$device" $id | grep 'ActaViva LOAD'; done

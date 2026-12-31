#!/usr/bin/env bash
# Compile an iOS-only adapter with the desktop engine's exact, pinned packages.
# Build the two slices outside Xcode's app build (no developer identity).
set -euo pipefail
cd "$(dirname "$0")/.."
out="$PWD/build/mobile"
pkg="$out/Speech"
source=modules/speech/swift
mkdir -p "$pkg/Sources/ActaVivaSpeech" "$out/ios"
cp ios/Speech/Engine.swift "$pkg/Sources/ActaVivaSpeech/"
cp "$source"/Sources/Speech/Community1*.swift "$pkg/Sources/ActaVivaSpeech/"
cp "$source/Package.resolved" "$pkg/"
sed -e 's/"Speech"/"ActaVivaSpeech"/g' \
    -e 's/\.macOS("15.0")/.iOS("18.0")/' \
    -e '/\.testTarget(/d' \
    -e 's/^        \]),/        ], swiftSettings: [.enableExperimentalFeature("CheckImplementationOnly")]),/' \
    "$source/Package.swift" >"$pkg/Package.swift"
cd "$pkg"
swift package --disable-automatic-resolution --skip-update resolve
# The pinned MLX CUDA plugin is a no-op on Apple platforms. Do not change the
# user's trusted plugins. Verify this exact source before the local build.
plugin=.build/checkouts/mlx-swift/Plugins/CudaBuild/plugin.swift
echo "a4bc7bf7c4c68125b8ac83fb8a609a628a1d23398cb627542ce193f3c012da17  $plugin" | shasum -a 256 -c -
args=()
for sdk in iphoneos iphonesimulator; do
  destination='generic/platform=iOS'
  if [[ $sdk == iphonesimulator ]]; then destination+=' Simulator'; fi
  xcodebuild -scheme ActaVivaSpeech -destination "$destination" -configuration Release \
    -derivedDataPath "$pkg/Derived" -clonedSourcePackagesDirPath "$pkg/.build" \
    -skipPackagePluginValidation -skipPackageUpdates -disableAutomaticPackageResolution \
    -jobs 3 ARCHS=arm64 CODE_SIGNING_ALLOWED=NO build -quiet
  products="$pkg/Derived/Build/Products/Release-$sdk"
  framework="$products/PackageFrameworks/ActaVivaSpeech.framework"
  mkdir -p "$framework/Modules"
  ditto "$products/ActaVivaSpeech.swiftmodule" "$framework/Modules/ActaVivaSpeech.swiftmodule"
  args+=(-framework "$framework")
done
rm -rf "$out/ios/ActaVivaSpeech.xcframework"
xcodebuild -create-xcframework -allow-internal-distribution "${args[@]}" -output "$out/ios/ActaVivaSpeech.xcframework"

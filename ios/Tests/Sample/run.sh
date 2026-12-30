#!/usr/bin/env bash
# Usage after scripts/mobile.sh ios: ios/Tests/Sample/run.sh [phone|pad] [output]
# Only the simulator-only Sample target reads the disposable Go library.
set -euo pipefail
cd "$(dirname "$0")/../../.."
mode=${1:-phone}; shots=${2:-build/mobile/shots/ios}
case "$mode" in
  phone) model=iPhone-18-Pro ;;
  pad) model=iPad-Pro-13-inch-M5-12GB ;;
  *) echo 'Choose phone or pad' >&2; exit 2 ;;
esac
if xcrun simctl list devices booted | grep -q '(Booted)'; then
  echo 'Shut down other iOS simulators before capturing screens' >&2
  exit 1
fi
work=$(mktemp -d)
device=$(xcrun simctl create "ActaViva $model" "com.apple.CoreSimulator.SimDeviceType.$model" com.apple.CoreSimulator.SimRuntime.iOS-27-0)
trap 'if [[ -n ${server:-} ]]; then kill "$server" || true; wait "$server" 2>/dev/null || true; fi; xcrun simctl shutdown "$device" || true; xcrun simctl delete "$device"; rm -rf "$work"' EXIT
id=moe.kiwi.actaviva.sample
derived=build/mobile/DerivedData
app=$derived/Build/Products/Debug-iphonesimulator/Sample.app
mkdir -p "$shots"
ACTAVIVA_HOME="$work/home" ACTAVIVA_VOICEPRINTS="$work/voices" ACTAVIVA_SAMPLE_DIR="$work" \
  go test -count=1 -tags 'mobile sqlite_fts5 sqlite_omit_load_extension' ./ios/Tests/Sample
xcrun simctl bootstatus "$device" -b >/dev/null
build=(xcodebuild -project ios/ActaViva.xcodeproj -scheme Sample -destination "platform=iOS Simulator,id=$device" -derivedDataPath "$derived" -parallel-testing-enabled NO)
"${build[@]}" build-for-testing
xcrun simctl install "$device" "$app"
data=$(xcrun simctl get_app_container "$device" "$id" data)
mkdir -p "$data/Library/Application Support"
cp -R "$work/Fixture" "$data/Library/Application Support/Fixture"
cp -R "$work/Fixture" "$data/Library/Application Support/Actions"
cp -R "$work/Long" "$data/Library/Application Support/Long"
cp -R "$work/Fixture" "$data/Library/Application Support/Capture"
cp -R "$work/Fixture" "$data/Library/Application Support/Controls"
cp -R "$work/Features" "$data/Library/Application Support/Features"
cp -R "$work/Voices" "$data/Library/Application Support/Voices"
cp -R "$work/Fixture" "$data/Library/Application Support/Chat"
python3 -I ios/Tests/Sample/service.py "$data/Documents/port" &
server=$!
xcrun simctl status_bar "$device" override --time 9:41 --batteryState charged --batteryLevel 100

home() {
  local name=$1 language=$2 locale=$3; shift 3
  local launch ready
  launch=$(xcrun simctl launch --terminate-running-process "$device" "$id" -AppleLanguages "($language)" -AppleLocale "$locale" -screenshot "$@")
  ready="$data/tmp/ready-${launch##*: }"
  for _ in {1..100}; do
    [[ -f $ready ]] && break
    sleep 0.2
  done
  if [[ ! -f $ready ]]; then echo "Sample did not finish opening $name" >&2; exit 1; fi
  xcrun simctl io "$device" screenshot "$shots/iphone-home-$name.png"
}
if [[ $mode == phone ]]; then
  xcrun simctl ui "$device" appearance light
  home light zh-Hans zh_CN
  home recording zh-Hans zh_CN -recording
  home empty zh-Hans zh_CN -empty
  home english en en_US
  home traditional zh-Hant zh_TW
  xcrun simctl ui "$device" content_size accessibility-extra-extra-extra-large
  home largest-type zh-Hans zh_CN
  xcrun simctl ui "$device" content_size large
  xcrun simctl spawn "$device" defaults write com.apple.Accessibility EnhancedBackgroundContrastEnabled -bool true
  home reduced-transparency zh-Hans zh_CN
  test -f "$data/tmp/reduced" # verified by UIKit in the launched app
  xcrun simctl spawn "$device" defaults delete com.apple.Accessibility EnhancedBackgroundContrastEnabled
  xcrun simctl ui "$device" appearance dark
  home dark zh-Hans zh_CN
  xcrun simctl ui "$device" appearance light
fi
code=0
"${build[@]}" test-without-building -resultBundlePath "$work/screens.xcresult" || code=$?
xcrun xcresulttool export attachments --path "$work/screens.xcresult" --output-path "$work/attachments"
python3 -I - "$work/attachments" "$shots" <<'PY'
import json, pathlib, shutil, sys
folder, output = map(pathlib.Path, sys.argv[1:])
for case in json.loads((folder / "manifest.json").read_text()):
    for item in case["attachments"]:
        name = item["suggestedHumanReadableName"].split("_")[0]
        if name.startswith(("iphone-", "ipad-")):
            shutil.copyfile(folder / item["exportedFileName"], output / (name + ".png"))
PY
exit "$code"

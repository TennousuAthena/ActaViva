#!/usr/bin/env bash
# Pass a disposable simulator. No microphone entitlement or permission request.
set -euo pipefail
cd "$(dirname "$0")/../../.."
device=${1:?Name a simulator}
id=moe.kiwi.actaviva.audio-tests
out=build/mobile/AudioTests
app=$out/Audio.app
slice=build/mobile/ios/ActaVivaCore.xcframework/ios-arm64-simulator
media=modules/media/swift/Sources/Media
speech=build/mobile/ios/ActaVivaSpeech.xcframework/ios-arm64-simulator
mkdir -p "$app"
swiftc -parse-as-library -swift-version 6 ios/Core/{Catalog,ModelStorage}.swift ios/Tests/Audio/Downloads.swift -o "$out/Downloads"
"$out/Downloads"
# swiftc needs the simulator identity section Xcode normally adds for Keychain.
plutil -create xml1 "$out/entitlements.plist"
plutil -insert application-identifier -string "Simulator.$id" "$out/entitlements.plist"
xcrun --sdk iphonesimulator swiftc -O -parse-as-library -swift-version 6 -target arm64-apple-ios18.0-simulator -I "$slice/Headers" \
    -F "$speech" -framework ActaVivaSpeech -Xlinker -rpath -Xlinker @executable_path/Frameworks \
    -Xlinker -sectcreate -Xlinker __TEXT -Xlinker __entitlements -Xlinker "$out/entitlements.plist" \
    ios/Core/*.swift ios/App/*.swift ios/Live/*.swift "$media/Media.swift" "$media/Dictation.swift" ios/Tests/Audio/Audio.swift "$slice/libActaVivaCore.a" -o "$app/Audio"
swiftc -parse-as-library -O "$media"/*.swift ios/Tests/Audio/Desktop.swift -o "$out/Desktop"
plutil -create xml1 "$app/Info.plist"
for pair in CFBundleIdentifier=$id CFBundleExecutable=Audio CFBundleName=Audio CFBundlePackageType=APPL CFBundleVersion=1 CFBundleShortVersionString=1.0 MinimumOSVersion=18.0; do
  plutil -insert "${pair%%=*}" -string "${pair#*=}" "$app/Info.plist"
done
plutil -insert UILaunchScreen -dictionary "$app/Info.plist"
plutil -insert UIApplicationSceneManifest -json '{"UIApplicationSupportsMultipleScenes":false}' "$app/Info.plist"
ditto "$speech/ActaVivaSpeech.framework" "$app/Frameworks/ActaVivaSpeech.framework"
codesign -f -s - "$app/Frameworks/ActaVivaSpeech.framework"
codesign -f -s - "$app"
xcrun simctl bootstatus "$device" -b >/dev/null
trap 'xcrun simctl uninstall "$device" "$id"' EXIT
xcrun simctl install "$device" "$app"
data=$(xcrun simctl get_app_container "$device" "$id" data)
if [[ -n "${ACTAVIVA_TEST_MODEL_CACHE:-}" ]]; then
  "$out/Downloads" "$ACTAVIVA_TEST_MODEL_CACHE" "$data/Library/Application Support/LocalModels"
fi
if [[ -n "${ACTAVIVA_TINY_PACKS:-}" ]]; then
  mkdir -p "$data/Documents/tiny-packs"
  for f in silero_vad.onnx.gz tinylid.bin.gz zh.tzf.gz en-ru-uk.tzf.gz ja.tzf.gz; do
    if [[ -f "$ACTAVIVA_TINY_PACKS/$f" ]]; then
      cp "$ACTAVIVA_TINY_PACKS/$f" "$data/Documents/tiny-packs/$f"
    fi
  done
fi
cp internal/core/testdata/library-0.9.0.actaviva "$data/Documents/incoming.actaviva"
if [[ -n "${ACTAVIVA_COMPAT_FIXTURES:-}" ]]; then
  for rev in e231d2e 0cc040d; do
    cp -R "$ACTAVIVA_COMPAT_FIXTURES/compat-$rev" "$data/Documents/compat-$rev"
  done
fi
python3 - "$data/Documents/tone.wav" <<'PY'
import math, struct, sys, wave
with wave.open(sys.argv[1], 'wb') as w:
    w.setparams((1, 2, 16000, 0, 'NONE', ''))
    w.writeframes(b''.join(struct.pack('<h', int(9000 * math.sin(i * .2))) for i in range(48000)))
PY
say -v 'Samantha (English (US))' -o "$out/test.aiff" 'We open the library at nine. The library opens at nine.'
afconvert -f WAVE -d LEI16@16000 -c 1 "$out/test.aiff" "$data/Documents/sentence.wav"
rm "$out/test.aiff"
if [[ -n "${ACTAVIVA_TEST_MODEL_CACHE:-}" || -n "${ACTAVIVA_TINY_PACKS:-}" ]]; then
  say -v "Kyoko (Japanese (Japan))" -o "$out/test.aiff" "図書館は朝九時に開きます。今日は図書館で本を読みます。"
  afconvert -f WAVE -d LEI16@16000 -c 1 "$out/test.aiff" "$data/Documents/Japanese.wav"
  rm "$out/test.aiff"
  say -v "Tingting (Chinese (China mainland))" -o "$out/test.aiff" "图书馆早上九点开门。今天我们去图书馆看书。"
  afconvert -f WAVE -d LEI16@16000 -c 1 "$out/test.aiff" "$data/Documents/Chinese.wav"
  rm "$out/test.aiff"
fi
"$out/Desktop" "$data/Documents"
xcrun simctl launch --console-pty "$device" "$id" -kill | tee "$out/kill.log" || true
grep -q 'Audio PASS Keychain saved, SIGKILL' "$out/kill.log"
# The simulator's CPU+ANE backend can return a zero WeSpeaker vector for
# every input. Exercise real weights on the CPU, without changing the app.
SIMCTL_CHILD_SPEECH_COREML_COMPUTE_UNITS=cpuOnly xcrun simctl launch --console-pty "$device" "$id" -AppleLanguages "(zh-Hans)" -AppleLocale zh_CN | tee "$out/reopen.log"
grep -q 'Audio PASS DONE' "$out/reopen.log"
if [[ -n "${ACTAVIVA_TINY_PACKS:-}" ]]; then
  xcrun simctl launch --console-pty "$device" "$id" -tiny-rss -AppleLanguages "(zh-Hans)" -AppleLocale zh_CN | tee "$out/tiny-rss.log"
  grep -q 'Audio PASS TINY_RSS_DONE' "$out/tiny-rss.log"
fi
if LC_ALL=C grep -arl 'synthetic-test-' "$data"; then echo 'Key in container' >&2; exit 1; fi
echo 'Audio PASS no key in container'

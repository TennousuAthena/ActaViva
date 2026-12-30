#!/usr/bin/env bash
# Creates one disposable API 36 AVD. No existing AVD, USB device or shared adb
# server is used. Run after scripts/mobile.sh android, with ANDROID_HOME set.
set -euo pipefail
cd "$(dirname "$0")/../.."
mode=${1:?phone or tablet}
case $mode in phone) model=pixel_9 ;; tablet) model=pixel_tablet ;; *) exit 2 ;; esac
export PATH="$ANDROID_HOME/platform-tools:$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/emulator:$PATH"
out=${ACTAVIVA_ANDROID_OUT:-$PWD/build/mobile/shots/android}
mkdir -p "$out"
work=$(mktemp -d)
export ADB_MDNS_AUTO_CONNECT=0 ADB_USB=0 ADB_MDNS=0
export ANDROID_AVD_HOME=$work/avd ANDROID_ADB_SERVER_PORT=5139
export ACTAVIVA_HOME=$work/home ACTAVIVA_VOICEPRINTS=$work/voices ACTAVIVA_ANDROID_FIXTURE=$work
mkdir -p "$ANDROID_AVD_HOME"
serial=emulator-5576
client=(adb -P "$ANDROID_ADB_SERVER_PORT" -s "$serial")
cleanup() {
  if [[ -n ${pid:-} ]]; then
    if kill -0 "$pid" 2>/dev/null; then kill -TERM "$pid" || true; fi
    wait "$pid" || true
  fi
  if [[ -n ${owned:-} ]]; then adb -P "$ANDROID_ADB_SERVER_PORT" kill-server || true; fi
  rm -rf "$work"
}
trap cleanup EXIT
# Keep the exact permission-checked APK even if a device build runs during AVD boot.
gradle -p android --project-cache-dir "$PWD/build/mobile/gradle/simulation-cache" --max-workers=4 -Psimulator :app:assembleDebug :load:assembleDebug -q
apk=$work/simulation.apk
cp build/mobile/gradle/simulation/outputs/apk/debug/app-debug.apk "$apk"
cp build/mobile/gradle/load/outputs/apk/debug/load-debug.apk "$work/playback.apk"
metadata=$("$ANDROID_HOME/build-tools/36.0.0/aapt" dump badging "$apk")
[[ $metadata == *"name='moe.kiwi.actaviva.simulation'"* && $metadata != *"android.permission.RECORD_AUDIO"* && $metadata == *"android.permission.INTERNET"* ]]
go test -count=1 -tags 'mobile sqlite_fts5 sqlite_omit_load_extension' ./android/tests
COPYFILE_DISABLE=1 tar -cf "$work/library.tar" -C "$work" library
if lsof -nP -iTCP:5139 -iTCP:5576 -iTCP:5577 -sTCP:LISTEN >/dev/null; then echo 'Test ports in use'; exit 1; fi
adb -P "$ANDROID_ADB_SERVER_PORT" --one-device actaviva-no-usb start-server
owned=1
echo no | avdmanager create avd -n ActaVivaTest -k 'system-images;android-36;default;arm64-v8a' --device "$model"
python3 -I - "$ANDROID_AVD_HOME/ActaVivaTest.avd/config.ini" <<'PY'
import sys,pathlib
p=pathlib.Path(sys.argv[1]); s=p.read_text()
for setting in ['hw.audioInput','hw.audioOutput']:
    s=s.replace(setting+'=yes',setting+'=no')
p.write_text(s)
PY
emulator -avd ActaVivaTest -port 5576 -no-window -no-audio -no-snapshot -no-boot-anim -gpu software -memory 2304 > "$work/boot.log" 2>&1 &
pid=$!
for _ in {1..160}; do
  if ! kill -0 "$pid"; then tail -18 "$work/boot.log"; exit 1; fi
  if [[ $("${client[@]}" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r') == 1 ]]; then break; fi
  sleep 1
done
[[ $("${client[@]}" shell getprop ro.kernel.qemu | tr -d '\r') == 1 ]]
"${client[@]}" shell input keyevent KEYCODE_WAKEUP
"${client[@]}" shell wm dismiss-keyguard
"${client[@]}" install "$work/playback.apk"
"${client[@]}" install "$apk"
python3 -I android/tests/screens.py "$mode" "$work" "$out"

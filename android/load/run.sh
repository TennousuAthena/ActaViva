#!/usr/bin/env bash
# Usage: android/load/run.sh <adb serial>, after scripts/mobile.sh android
set -euo pipefail
cd "$(dirname "$0")/.."
serial=${1:?Name a device} id=moe.kiwi.actaviva.load
gradle -q :load:assembleDebug
trap 'adb -s "$serial" uninstall $id >/dev/null' EXIT
adb -s "$serial" install -r ../build/mobile/gradle/load/outputs/apk/debug/load-debug.apk
for run in first again; do
  echo "== $run"
  adb -s "$serial" shell am force-stop $id
  adb -s "$serial" logcat -c
  adb -s "$serial" shell am start -W -n $id/.LoadActivity >/dev/null
  for _ in $(seq 40); do sleep 1; adb -s "$serial" logcat -d -s ActaViva:I | grep -qE 'LOAD (DONE|FAIL)' && break; done
  adb -s "$serial" logcat -d -s ActaViva:I AndroidRuntime:E DEBUG:F | sed -n 's/.*\(LOAD .*\)/\1/p; /E AndroidRuntime\|F DEBUG/p'
done

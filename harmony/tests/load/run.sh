#!/usr/bin/env bash
# Runs the shared library in a real app on a phone or tablet, twice, to see
# that what the first run wrote is still there. It uses the app's own name, so
# it refuses a device that already has ActaViva.
# Usage: ACTAVIVA_SIGNING=… harmony/tests/load/run.sh <hdc target>, after scripts/mobile.sh harmony
set -euo pipefail
umask 077
cd "$(dirname "$0")/../../.."
target=${1:?Name an hdc target} id=dev.actaviva.app
ndk="${DEVECO_SDK_HOME:?Set DEVECO_SDK_HOME to the SDK directory}/default/openharmony/native"
lib=build/mobile/harmony/arm64-v8a
project="$PWD/build/mobile/harmony/load"
if hdc -t "$target" shell "bm dump -n $id" </dev/null | grep -q '"name"'; then
  echo "$target already has ActaViva. Use a device without it." >&2
  exit 1
fi
rm -rf "$project"; mkdir -p "$project"
cp -R harmony/{entry,AppScope,hvigor,build-profile.json5,hvigorfile.ts,oh-package.json5} "$project/"
main="$project/entry/src/main"
rm -r "$main/ets"
mkdir -p "$main/ets/pages" "$main/ets/entryability" "$project/entry/libs/arm64-v8a" "$project/AppScope/resources/base/media" "$main/resources/base/media" "$main/cpp/types/libactaviva_session"
cp harmony/tests/load/Index.ets "$main/ets/pages/"; cp harmony/tests/load/Session.ets "$main/ets/"
cp harmony/native/session.d.ts "$main/cpp/types/libactaviva_session/index.d.ts"
for media in "$project/AppScope/resources/base/media" "$main/resources/base/media"; do cp resources/icon.png "$media/app_icon.png"; done
cp "$lib/libactaviva_core.so" "$project/entry/libs/arm64-v8a/"
"$ndk/llvm/bin/aarch64-unknown-linux-ohos-clang" -O2 -Wall -Werror -fPIC -shared -I"$lib" harmony/native/session.c -L"$lib" -lactaviva_core -lace_napi.z \
  -o "$project/entry/libs/arm64-v8a/libactaviva_session.so"
printf "import { UIAbility } from '@kit.AbilityKit'\nimport { window } from '@kit.ArkUI'\nexport default class EntryAbility extends UIAbility {\n  onWindowStageCreate(stage: window.WindowStage): void { stage.loadContent('pages/Index') }\n}\n" > "$main/ets/entryability/EntryAbility.ets"
python3 -I - "$project" "${ACTAVIVA_SIGNING:?Set ACTAVIVA_SIGNING to the signing file}" <<'PY'
import json, pathlib, sys
project = pathlib.Path(sys.argv[1])
def edit(path, change):
    data = json.loads(path.read_text())
    change(data)
    path.write_text(json.dumps(data, indent=1))
def module(d):
    m = d["module"]
    m["deviceTypes"] = ["phone", "tablet", "2in1"]
    m.pop("executableBinaryPaths", None)
    m["requestPermissions"] = [{"name": "ohos.permission.INTERNET"}]
    for name in ("minWindowWidth", "minWindowHeight", "metadata"):
        m["abilities"][0].pop(name, None)
edit(project / "entry/src/main/module.json5", module)
edit(project / "build-profile.json5", lambda d: d["app"].update(signingConfigs=json.loads(pathlib.Path(sys.argv[2]).read_text())))
name = "libactaviva_session.so"
types = project / "entry/src/main/cpp/types/libactaviva_session"
version = json.loads((project / "entry/oh-package.json5").read_text())["version"]
(types / "oh-package.json5").write_text(json.dumps({"name": name, "types": "./index.d.ts", "version": version}))
edit(project / "entry/oh-package.json5", lambda d: d.update(dependencies={name: "file:./src/main/cpp/types/libactaviva_session"}))
PY
(cd "$project" && ohpm install --all && hvigorw assembleHap --mode module -p product=default -p module=entry@default -p buildMode=debug --no-daemon) > "$project/build.log" 2>&1 || { grep -A6 ERROR "$project/build.log" >&2; exit 1; }
shell() { hdc -t "$target" shell "$1" </dev/null; }
trap 'hdc -t "$target" uninstall $id >/dev/null' EXIT
hdc -t "$target" install "$project/entry/build/default/outputs/default/entry-default-signed.hap" | grep -i msg
for run in first again; do
  echo "== $run"
  shell "aa force-stop $id; hilog -r; power-shell wakeup; aa start -a EntryAbility -b $id" >/dev/null
  for _ in $(seq 30); do sleep 1; shell 'hilog -x' | grep -qE 'ActaViva LOAD (DONE|FAIL)' && break; done
  shell 'hilog -x' | sed -n 's/.*\(ActaViva LOAD .*\)/\1/p'
done

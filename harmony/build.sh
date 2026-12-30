#!/usr/bin/env bash
# Build only in the ignored output tree. Never put signing data in the source project.
set -euo pipefail
umask 077
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
ndk="${DEVECO_SDK_HOME:?Set DEVECO_SDK_HOME to the SDK directory}/default/openharmony/native"
mode=debug
ldflags='-s -w'
if [[ -n "${ACTAVIVA_RELEASE_TAG:-}" ]]; then
  [[ -z "${ACTAVIVA_TEST_PCM:-}" ]] || { echo 'Cannot release a test fixture' >&2; exit 1; }
  release_flags=$(bun scripts/version.ts release "$ACTAVIVA_RELEASE_TAG")
  ldflags+=" $release_flags"
  mode=release
fi
out="$root/build/harmony-pc"
project="$out/project"
mkdir -p "$project" "$out/native"
for dir in entry AppScope hvigor; do
  if [[ -d "$project/$dir/src" ]]; then rm -r "$project/$dir/src"; fi
  cp -R "harmony/$dir" "$project/"
done
cp harmony/{build-profile.json5,hvigorfile.ts,oh-package.json5} "$project/"
mkdir -p "$project/entry/libs/arm64-v8a" "$project/AppScope/resources/base/media" "$project/entry/src/main/resources/rawfile"
res="$project/entry/src/main/resources"
python3 harmony/icons.py "$res"
bun build harmony/portrait.ts --target=browser --format=esm --outfile="$project/entry/src/main/ets/portrait.js"
mkdir -p "$res/zh/element" "$res/zh_Hant/element"
cp "$res/base/element/string.json" "$res/zh/element/"
cp "$res/zh_TW/element/string.json" "$res/zh_Hant/element/"
cp resources/icon.png "$project/AppScope/resources/base/media/app_icon.png"
cp node_modules/geist/dist/fonts/geist-sans/Geist-Variable.ttf "$project/entry/src/main/resources/rawfile/Geist.ttf"
cp resources/licenses.txt LICENSE THIRD_PARTY_NOTICES.md docs/privacy*.md "$res/rawfile/"
if [[ -n "${ACTAVIVA_TEST_PCM:-}" ]]; then
  cp harmony/tests/Index.ets "$project/entry/src/main/ets/pages/Index.ets"
  cp "$ACTAVIVA_TEST_PCM" "$res/rawfile/test.pcm"
  for ext in wav m4a mp3 mp4 aac; do
    ffmpeg -loglevel error -y -f s16le -ar 16000 -ac 1 -i "$ACTAVIVA_TEST_PCM" -ar 44100 -ac 2 "$res/rawfile/test.$ext"
  done
fi
cc="$ndk/llvm/bin/aarch64-unknown-linux-ohos-clang"
GOOS=linux GOARCH=arm64 CGO_ENABLED=1 CC="$cc" go build -trimpath \
  -tags 'harmony ohos sqlite_fts5 sqlite_omit_load_extension' -buildmode=pie -ldflags "$ldflags" \
  -o "$project/entry/libs/arm64-v8a/library.bin" ./cmd/harmony
printf '%s' '{"requestPermissions":[{"name":"ohos.permission.INHERIT_PARENT_PERMISSION"},{"name":"ohos.permission.INTERNET"}]}' > "$out/native/permission.json"
"${LLVM_OBJCOPY:-$ndk/llvm/bin/llvm-objcopy}" --add-section=.permission="$out/native/permission.json" "$project/entry/libs/arm64-v8a/library.bin"
chmod 755 "$project/entry/libs/arm64-v8a/library.bin"
"$cc" -O2 -Wall -fPIC -shared harmony/native/{bridge,decode}.c -lace_napi.z \
  -lnative_media_avsource -lnative_media_avdemuxer -lnative_media_acodec -lnative_media_codecbase -lnative_media_core \
  -o "$project/entry/libs/arm64-v8a/libactaviva.so"
cd "$project"
kind=unsigned
if [[ -n "${ACTAVIVA_SIGNING:-}" ]]; then
  trap 'cp "$root/harmony/build-profile.json5" "$project/build-profile.json5"' EXIT
  python3 - "$ACTAVIVA_SIGNING" <<'PY'
import json,sys,pathlib
p=pathlib.Path('build-profile.json5')
d=json.loads(p.read_text())
d['app']['signingConfigs']=json.loads(pathlib.Path(sys.argv[1]).read_text())
p.write_text(json.dumps(d,indent=2))
PY
  kind=signed
fi
ohpm install --all
hvigorw assembleHap --mode module -p product=default -p module=entry@default -p buildMode="$mode" --no-daemon
hap="entry/build/default/outputs/default/entry-default-$kind.hap"
unzip -p "$hap" libs/arm64-v8a/library.bin >/dev/null
if [[ -n "${ACTAVIVA_TEST_PCM:-}" ]]; then
  kind="test-$kind"
elif unzip -Z1 "$hap" | grep 'test.pcm'; then
  echo 'Unexpected test fixture' >&2; exit 1
fi
cp "$hap" "$out/ActaViva-$kind.hap"
echo "$out/ActaViva-$kind.hap"

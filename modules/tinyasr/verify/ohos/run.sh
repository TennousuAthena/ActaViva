#!/usr/bin/env bash
# Build TinyASR and the minimal Go verifier for HarmonyOS arm64 and run it
# on the specified HDC target (HarmonyOS PC emulator).
# Usage: modules/tinyasr/verify/ohos/run.sh <hdc-target> <packs-dir> <audio-dir>
set -euo pipefail

root=$(cd "$(dirname "$0")/../../../.." && pwd)
cd "$root"

target=${1:?Provide HDC target (e.g. 127.0.0.1:5555)}
packs=${2:?Provide TinyASR packs directory}
audio=${3:?Provide synthetic audio directory}

ndk="${DEVECO_SDK_HOME:?Set DEVECO_SDK_HOME to the SDK directory}/default/openharmony/native"
cc="$ndk/llvm/bin/aarch64-unknown-linux-ohos-clang"
out="$root/build/tinyasr/verify-ohos"
rm -rf "$out"
mkdir -p "$out"

bash modules/tinyasr/build.sh ohos "$out/libtinyasr.so"
GOOS=linux GOARCH=arm64 CGO_ENABLED=1 CC="$cc" go build -trimpath \
  -tags 'harmony ohos sqlite_fts5 sqlite_omit_load_extension' -buildmode=pie -ldflags '-s -w' \
  -o "$out/tinyasr-verify" ./modules/tinyasr/verify/cmd

remote="/data/local/tmp/actaviva-tinyasr-verify"
cleanup() {
  hdc -t "$target" shell "rm -rf '$remote'" >/dev/null 2>&1 || true
}
trap cleanup EXIT

hdc -t "$target" shell "rm -rf '$remote' && mkdir -p '$remote/packs' '$remote/audio'"
hdc -t "$target" file send "$out/tinyasr-verify" "$remote/tinyasr-verify" >/dev/null
hdc -t "$target" file send "$out/libtinyasr.so" "$remote/libtinyasr.so" >/dev/null
for f in silero_vad.onnx.gz tinylid.bin.gz zh.tzf.gz ja.tzf.gz; do
  hdc -t "$target" file send "$packs/$f" "$remote/packs/$f" >/dev/null
done
hdc -t "$target" file send "$audio/zh_normal.wav" "$remote/audio/zh_normal.wav" >/dev/null
hdc -t "$target" file send "$audio/ja_normal.wav" "$remote/audio/ja_normal.wav" >/dev/null

hdc -t "$target" shell "chmod 755 '$remote/tinyasr-verify' '$remote/libtinyasr.so' && '$remote/tinyasr-verify' '$remote/packs' '$remote/audio/zh_normal.wav' '$remote/audio/ja_normal.wav'"

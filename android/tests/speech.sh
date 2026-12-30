#!/usr/bin/env bash
# Generate disposable test speech files without playing audio.
set -euo pipefail
cd "$(dirname "$0")/../.."
out="$PWD/build/mobile/droid/fixtures"
mkdir -p "$out"
voice() {
  say -v "$2" -o "$out/$1.aiff" "$3"
  afconvert -f WAVE -d LEI16@16000 -c 1 "$out/$1.aiff" "$out/$1.wav"
}
voice zh Tingting '图书馆明天上午九点开放。请在下午五点之前归还所有的图书。'
voice en Samantha 'The library opens tomorrow morning at nine. Please return all the books before five in the afternoon.'
voice ja Kyoko 'おはようございます。図書館は明日の朝九時に開きます。午後五時までに本を返してください。'
afconvert -f m4af -d aac "$out/en.aiff" "$out/Spring.m4a"
lame --silent "$out/zh.wav" "$out/Summer.mp3"

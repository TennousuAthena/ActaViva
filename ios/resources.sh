#!/usr/bin/env bash
# Run after building the Go slices. All generated files stay under build/.
set -euo pipefail
cd "$(dirname "$0")/.."
out=build/mobile/ios
catalog=$out/Assets.xcassets
bun scripts/strings.ts --ios
bun -e 'import { versionSources } from "./scripts/version"; console.log("MARKETING_VERSION = " + versionSources()[0].version)' > "$out/Version.xcconfig"
python3 -I ios/assets.py "$catalog"
bun ios/avatars.ts "$catalog"
for font in geist-sans/Geist-{Regular,Medium,SemiBold,Bold} geist-mono/GeistMono-Regular; do
  cp "node_modules/geist/dist/fonts/$font.ttf" "$out/"
done

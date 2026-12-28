# Developing ActaViva

[Overview](../README.md) · [Design](../DESIGN.md) · [Engineering notes](../AGENTS.md) · [HarmonyOS PC](../harmony/README.md)

## Start from a clean checkout

Install Go 1.27.3 or later, Bun 1.3 or later, Git and FFmpeg. The HarmonyOS backend tests compile SQLite with FTS5 on the host and require a C compiler with cgo enabled. On Apple silicon, install Xcode 26 or later and its Metal toolchain with `xcodebuild -downloadComponent MetalToolchain`.

```sh
bun install --frozen-lockfile
bun run check
```

The checks run Go vet, desktop tests, the HarmonyOS backend tests, TypeScript, translations, platform version checks, documentation links and model notices. Run `bun run test:harmony` to test just the HarmonyOS backend and shared library. GitHub Actions also checks Go formatting, mixes synthetic audio on macOS and opens the packaged Linux CLI with an empty library.

## Source layout

| Directory | Responsibility |
| --- | --- |
| [cmd/actaviva](../cmd/actaviva/) | MyGo desktop app, CLI, MCP server and the Go service exposed to the web view |
| [src](../src/) | Preact interface, live meeting, recording editor and settings |
| [internal/core](../internal/core/) | Recording library, queue, speech processing, model routing, live maps, citations and search |
| [internal/sqlite](../internal/sqlite/) | SQLite drivers for desktop and HarmonyOS |
| [internal/i18n](../internal/i18n/) | Shared Go and desktop messages in three languages |
| [modules](../modules/) | Swift modules for macOS recording, media conversion and speech recognition |
| [harmony](../harmony/README.md) and [cmd/harmony](../cmd/harmony/) | ArkUI interface and Go backend communicating through a private socket pair |
| [scripts](../scripts/) | Versioning, translations, notices and repository checks |

## Desktop workflow

Run commands from the repository root. Use a temporary library and a separate voiceprint directory for testing. On macOS or Linux, the following starts a development session with live reload.

```sh
work=$(mktemp -d)
export ACTAVIVA_HOME="$work/library" ACTAVIVA_VOICEPRINTS="$work/voices"
bun run dev
```

After changing an exported Go method, run `bun run generate` to regenerate `src/mygo.ts`. Check the bindings and test the macOS recording mixer with the commands below.

```sh
./node_modules/.bin/mygo vet ./cmd/actaviva
swift test --package-path modules/recorder/swift
```

For direct native tests on macOS, build the host modules first. See the [speech module notes](../modules/speech/AGENTS.md) for its model cache and offline tests.

```sh
for module in media recorder speech; do
  ./node_modules/.bin/mygo native build -target host "./modules/$module"
done
```

## Packages and versions

```sh
bun run build -- -platform darwin/arm64 -skip-dmg
bun run build -- -platform windows/amd64,windows/arm64
bun run build -- -platform linux/amd64,linux/arm64
```

Find packages in `build/`. Build macOS on a Mac. Omit `-skip-dmg` to create a disk image. Install NSIS to package Windows installers. The [HarmonyOS build](../harmony/README.md#build) uses the DevEco SDK separately. Keep signing credentials outside the checkout.

ActaViva uses Pride Versioning. Run `bun run bump` once per new version to advance the last segment across platforms. Rebuilding the same version keeps the number. **Settings → About** displays the short Git revision. Click the version to copy the build identifier. An orange label marks development builds. Only a verified stable release built from its matching clean tag receives a release identifier. Update checks are manual and use GitHub Releases.

## Before submitting a change

- Test with synthetic speech and a disposable library. Keep recordings, personal transcripts, voiceprints, logs, credentials and signing files out of Git. Capture documentation images with sample data.
- Exercise light and dark appearance, the three languages and the smallest supported window after UI changes. The default appearance follows the system.
- Run `bun run licenses` after dependency changes in a checkout with the Swift packages resolved. Review [third-party notices](../THIRD_PARTY_NOTICES.md) and the offline license text.
- Run `bun run check` and `git diff --check`. Review staged files and generated bindings before committing.

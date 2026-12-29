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
| [website](../website/) | Public product site with sample meeting screenshots |
| [internal/core](../internal/core/) | Recording library, queue, speech processing, model routing, live maps, citations and search |
| [internal/sqlite](../internal/sqlite/) | SQLite drivers for desktop and HarmonyOS |
| [internal/i18n](../internal/i18n/) | Shared Go and desktop messages in three languages |
| [modules](../modules/) | Swift modules for macOS recording, media conversion and speech recognition |
| [harmony](../harmony/README.md) and [cmd/harmony](../cmd/harmony/) | ArkUI interface and Go backend communicating through a private socket pair |
| [scripts](../scripts/) | Versioning, translations, notices and repository checks |

## Product website

Run `bun run preview:site` from the repository root to build the site and start the preview at [127.0.0.1:4173](http://127.0.0.1:4173/). Rebuild after edits with `bun run build:site`. The preview serves only `website/dist/`. The desktop app uses a separate build in `dist/`.

Deploy the static site with Cloudflare CLI 1.x from the account that manages `kiwi.moe`. Run `bun run build:site` at the root, then `cd website/deploy` and `cf deploy ../dist --dry-run`. Check that only public site files are included. Run `cf deploy ../dist` to publish to [actaviva.kiwi.moe](https://actaviva.kiwi.moe/). The Worker name and custom domain are in [cloudflare.config.ts](../website/deploy/cloudflare.config.ts).

The download button reads the public GitHub Releases API at `/releases/latest`. Only a published stable release with a numeric `vX.Y.Z` tag can supply links. Upload individual installers under the filenames produced by the packagers, including `ActaViva-X.Y.Z-unsigned.hap` for HarmonyOS. Check [the package list](../website/release.ts) and run `bun test scripts/website.test.ts` when the naming scheme changes. Keep rehearsals marked as pre-releases. The site has no path to Actions artifacts.

For a published store listing, include its official HTTPS link on its own line in the stable release notes. Use the Markdown link label `Mac App Store`, `Microsoft Store` or `AppGallery` and the product's permanent URL without tracking parameters. The matching store takes precedence over a package. Other installers remain available in the platform picker.

[The social preview](../website/public/og.png) is shared with GitHub. When replacing it, upload the same PNG in the repository's social preview settings and update the two image URLs in [the static page](../website/index.html) to the new public repository image URL.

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

## Library recovery and desktop regression checks

Use an isolated library for the following checks. Closing the last window on Windows or Linux quits the app and releases the queue. On macOS use **Quit**. Run `actaviva process` against the same library to resume unfinished jobs.

- `actaviva history ID` prints the snapshots saved when a new transcript replaced the previous one. Each snapshot includes the old lines, notes and to-dos with their original evidence. Deleting the recording also deletes this history.
- `actaviva restore-settings` restores `settings.json.bak` only when the current configuration is damaged. A private copy of the damaged file is kept. These files contain credentials. Keep them out of logs and source control.
- Automatic Markdown export records a content digest. After a manual edit, ActaViva preserves the edited file, writes the new export separately and reports the conflict. Check both files before retrying from the recording page.
- `actaviva import talk.mkv --track 2` selects the second audio stream for both playback and recognition on FFmpeg systems. Track numbers start at one. The desktop track menu can import another stream as a separate recording.
- `actaviva search project --json --offset 60` skips 60 matching recordings. Use `--rec ID --line-offset 40` to continue within one recording. The MCP search tool accepts `offset` and `line_offset`.

`go test ./cmd/actaviva -run TestConcurrentCLIImport -count=3` starts twelve independent processes per run and checks that one source produces one recording while every settings update survives. Run [the Linux close test](../scripts/linux-close.sh) in an isolated X11 session with Openbox and xdotool. On Windows, [the smoke test](../scripts/windows-smoke.ps1) uses the installed offline English recognizer and synthetic speech with a pause, then checks queue ownership before and after closing the desktop window.

## Packages and versions

```sh
bun run build -- -platform darwin/arm64 -skip-dmg
bun run build -- -platform windows/amd64,windows/arm64
bun run build -- -platform linux/amd64,linux/arm64
```

Find packages in `build/`. To install the Linux archive for the current user, put the matching `install.sh` and `.tar.gz` from the same architecture directory together and run `sh install.sh`. Build macOS on a Mac. Omit `-skip-dmg` to create a disk image. Install NSIS to package Windows installers. The [HarmonyOS build](../harmony/README.md#build) uses the DevEco SDK separately. Keep signing credentials outside the checkout.

ActaViva uses Pride Versioning. Run `bun run bump` once per new version to advance the last segment across platforms. Rebuilding the same version keeps the number. **Settings → About** displays the short Git revision. Click the version to copy the build identifier. An orange label marks development builds. Only a verified stable release built from its matching clean tag receives a release identifier. The desktop and HarmonyOS clients use GitHub's latest stable release. Automatic checks require an explicit choice in setup or About. The CLI and MCP server never check. Users of 0.8.3 and earlier must install a build with the new updater manually.

### Publishing signed desktop updates

The public key in `mygo.config.ts` is pinned in every desktop build. Keep its Ed25519 private key backed up outside the checkout. For official builds only, supply the matching key contents as `MYGO_UPDATER_PRIVATE_KEY` in the release environment. The workflow exposes the repository secret of that name to the verified stable tag build step only. For an offline signing setup, run `bun scripts/version.ts release vX.Y.Z` in the clean tagged checkout, set `MYGO_LDFLAGS` to its output and provide the key only to the corresponding local `bun run build` command. Do not sign test builds with the release key.

MyGo writes `update-<platform>-<arch>.json` and `actaviva-X.Y.Z-<platform>-<arch>.tar.gz` beside each installer. Include the manifest and archive for darwin-arm64, windows-amd64, windows-arm64, linux-amd64 and linux-arm64 in the same stable draft and its checksums. Linux uses its normal archive. Check each manifest's version, size, signature2 and exact archive URL under `releases/download/vX.Y.Z/` before publishing. Without the signing key the build still accepts future updates but produces no signed manifest. A missing manifest, a mismatched version or a read-only installation leaves the user with the manual release link. MyGo verifies the signed archive for the app, platform and version before replacement and keeps a previous version for recovery if first launch fails.

For a stable release, push the version tag at the tested main commit. Run `gh workflow run build.yml --ref vX.Y.Z -f stable=true` against that tag. Ordinary pushes, including a tag push, keep their development identifiers. Wait for all jobs to pass and verify the packaged revision. Build the unsigned HAP from the same clean tag with `ACTAVIVA_RELEASE_TAG=vX.Y.Z harmony/build.sh` and no signing profile or test fixture. Upload the individual packages, Linux install script and SHA-256 manifest to a draft, verify their digests and then publish the draft as the latest stable release.

## Before submitting a change

- Test with synthetic speech and a disposable library. Keep recordings, personal transcripts, voiceprints, logs, credentials and signing files out of Git. Capture documentation images with sample data.
- Exercise light and dark appearance, the three languages and the smallest supported window after UI changes. The default appearance follows the system.
- Run `bun run licenses` after dependency changes in a checkout with the Swift packages resolved. Review [third-party notices](../THIRD_PARTY_NOTICES.md) and the offline license text.
- Run `bun run check` and `git diff --check`. Review staged files and generated bindings before committing.

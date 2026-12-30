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

## HarmonyOS PC library transfer

The 0.9.0 HAP keeps `dev.actaviva.app` so existing installations can export before the identifier changes in 1.0.0. Only HarmonyOS PC exposes [Export library](../harmony/README.md#export-your-library-before-100). The import function is for testing the restore path. Do not uninstall the old app before verifying a restore.

- **Writing.** [ExportLibrary](../internal/core/library_archive.go) takes a library lock shared with recording startup and rejects live or unfinished sessions. It writes a consistent snapshot of logical rows in a single SQLite transaction, releases the transaction, then streams media in 256 KiB chunks directly to the file chosen in the system picker. A recording added later needs another export. Changes detected while copying a file abort the operation. Progress counts media and supporting files after the inventory. No second copy of the audio is kept in the sandbox.
- **Format.** A `.actaviva` file contains a stored ZIP with ZIP64 support followed by the 32-byte SHA-256 of the ZIP. The final ZIP entry is `manifest.json` with format version 1, SQLite schema version 6, ArkUI language and appearance preferences and a SHA-256 for each payload. `database.jsonl` contains table names and values. Recording and historical source paths are relative. Transcript sidecars omit original source paths and extraneous import metadata. Settings omit keys, tokens, service approvals, URL credentials and query strings, and machine-specific folders. The network listener stays off. Credentials and external files outside the sandbox do not transfer. The archive is unencrypted. Checksums detect damage and cannot establish who created a file.
- **Skipped items.** The optional `skipped` array records kind, reason and, where applicable, the safe relative filename, recording ID, title, date and history ID. Only declared omissions can clear missing media or photo references. A source read failure after bytes have been written to a non-seekable destination leaves a checksummed fragment marked `incomplete`. Verify its hash and discard it without installing it. Invalid transcript sidecars and individual malformed history entries are skipped. The database transcript remains authoritative. Validate inputs and live voice data before writing. If settings are corrupt, emit safe defaults with a warning. On restore, validate capabilities and secrets in recognized fields, ignore unknown fields and fill missing fields from local defaults.
- **Compatibility.** Keep the [0.9.0 fixture](../internal/core/testdata/library-0.9.0.actaviva) unchanged. It includes a 20 ms silent WAV, invented text, one missing audio file and a previous transcript. Every future reader must pass `TestLibraryArchiveReads090` on both SQLite drivers, including after schema or settings changes.
- **Restoring.** [ImportLibrary](../internal/core/library_restore.go) checks the digest and versions, stages allowed regular files once under the destination, and verifies each checksum before publishing. Only local schema identifiers are used for SQL. A transaction rebuilds search indexes and publishes files with non-replacing hard links. The destination must support hard links. Errors and cancellation roll back the transaction and remove newly installed files. ArkUI preferences are returned separately for the future importer.
- **Merging.** Restore to a fresh library to transfer all settings and insights. Existing recording IDs keep their entire local version. New IDs retain associated data, with new numerical IDs for dependent rows when the destination already has recordings. In that case library-wide insights are skipped. Local folders, vocabulary entries, people, voices, samples and existing non-recording files (including settings and voiceprint features) win conflicts. A file collision for a new recording aborts the import.
- **Testing.** Run `CGO_ENABLED=0 go test ./internal/core -run TestLibraryArchive` and `bun run test:harmony`. Use a disposable app sandbox for picker tests. Verify a saved archive on a new library, including audio playback, search, history, voiceprints, settings and completion state. Check cancellation and reject malformed paths, incompatible versions, modified and truncated input without changing the target.

## Packages and versions

```sh
bun run build -- -platform darwin/arm64 -skip-dmg
bun run build -- -platform windows/amd64,windows/arm64
bun run build -- -platform linux/amd64,linux/arm64
```

Find packages in `build/`. To install the Linux archive for the current user, put the matching `install.sh` and `.tar.gz` from the same architecture directory together and run `sh install.sh`. Build macOS on a Mac. Omit `-skip-dmg` to create a disk image. Install NSIS to package Windows installers. The [HarmonyOS build](../harmony/README.md#build) uses the DevEco SDK separately. Keep signing credentials outside the checkout.

Linux builds require `dpkg-deb` from dpkg (including when cross-compiling). Use `bun run build` so the [build script](../scripts/build.ts) adds Debian maintainer scripts after MyGo packages the app. The signed update archive stays unchanged.

[WebKitGTK 6.0 requires a web process sandbox](https://webkitgtk.org/reference/webkitgtk/stable/migrating-to-webkitgtk-6.0.html). [Ubuntu 24.04 restricts capabilities in unprivileged user namespaces](https://discourse.ubuntu.com/t/ubuntu-24-04-lts-noble-numbat-release-notes/39890). Without an exception, bubblewrap can fail while setting up the UID map. The DEB registers a [profile](../scripts/debian/actaviva-webkit) allowing `userns` for the root-owned `/opt/actaviva/actaviva` and its inherited execution context. It skips hosts without the restriction, AppArmor 4 or the parser, and systems with a dedicated bubblewrap profile. Removal and replacement detach the package's link and request policy removal. If a container denies policy loading, the installer removes only a link it just created and warns that the window may not open. An unload failure warns about the remaining policy. Neither failure stops package management. RPM and user archives rely on the host allowing bubblewrap. Never grant a profile to a user-writable path.

ActaViva uses Pride Versioning. Run `bun run bump` once per new version to advance the last segment across platforms. Rebuilding the same version keeps the number. **Settings → About** displays the short Git revision. Click the version to copy the build identifier. An orange label marks development builds. Only a verified stable release built from its matching clean tag receives a release identifier. The desktop and HarmonyOS clients use GitHub's latest stable release. Automatic checks require an explicit choice in setup or About. The CLI and MCP server never check.

### Desktop identifier change

Desktop releases through 0.8.4 used `dev.actaviva.app`. Desktop 0.9.0 uses `moe.kiwi.actaviva`. Quit the old app first and replace it in place once. The updater signs the app identifier, platform, version and archive digest. A signature for the new identifier is invalid for the old one. Never relax that check. Subsequent updates use the new identifier and the same public key. Test with disposable keys and isolated directories. Never run upgrade fixtures against an installed app.

- **State and preferences.** MyGo 1.0.0-beta.15 uses `PathUserData` for window state, restoration, recent documents and the Windows and Linux language file. On GUI launch, missing files move from the old ID and then from `记得` under the user config directory. Existing files in the destination win. Conflicts, links and files that cannot be hard-linked remain in the source. Reopening completes interrupted moves. The CLI leaves old state alone. Before importing the window state, the macOS app checks for a supported AppleLanguages selection from the old domain. It keeps any choice already made in the new domain. Other macOS defaults stay with the old domain. Logs use the app name. Appearance, models and recordings stay in the existing library, including `~/Library/Application Support/ActaViva` on macOS.
- **Web storage.** Only the set of collapsed folders uses localStorage. WKWebView can start with a fresh store on macOS. Do not copy active WebKit databases. Windows retains `%LOCALAPPDATA%\ActaViva\WebView2`. Linux uses WebKitGTK's default network session and the same executable name.
- **Running instances.** MyGo uses the identifier and app name for its single-instance lock, so different versions can open separate windows. Both require the same library's `.pipeline.lock` before starting workers. Only the new GUI that owns the queue starts its recovery pass. Exit older versions before recording or editing. The development launcher uses `moe.kiwi.actaviva.dev` and a separate state directory. Set `ACTAVIVA_HOME` and `ACTAVIVA_VOICEPRINTS` for tests as the library location is independent of the identifier.
- **Login and notifications.** macOS manages login items, microphone, system audio and notification consent by app identity. Review them after replacement. Windows migrates the matching executable's Run value and StartupApproved setting on first GUI launch. Linux moves the XDG autostart file and retains disabled flags. Windows notifications use the tray and Linux sends the same app name over D-Bus. Existing delivered notifications do not transfer.
- **Links.** Keep `actaviva://` and `jide://`. The macOS bundle declares both. Replace the old copy in Finder because the macOS install script refuses a different bundle identifier and Launch Services may select either copy if both remain. NSIS rewrites the two Windows URL handlers. Linux keeps both MIME handlers in `actaviva.desktop`. ActaViva uses the packaged registrations, not MyGo's optional per-user URL handler.
- **Windows.** Use the EXE installer for this transition, especially for custom paths. MyGo's separate `install.ps1` only looks up the new ID. The [NSIS include](../scripts/installer.nsh) recognizes the old per-user uninstall entry and upgrades the installed folder. If the user selects another folder, OK continues in the original one. Silent setup exits with code 23 for a different target and 24 if the installation path cannot be registered. The EXE, uninstaller, Start menu and optional desktop shortcut names stay the same. Remove the old registration only after checking the new one. Retain old default file associations while removing duplicate Open With entries. Check the generated NSIS script and test default and custom directories, silent setup, disabled startup and uninstall on a disposable Windows account.
- **Linux.** Upgrade through the same packaging channel. DEB and RPM retain the package name `actaviva`, `/opt/actaviva`, `/usr/bin/actaviva`, `/usr/share/applications/actaviva.desktop` and the hicolor icons. The user installer keeps `~/.local/actaviva.app`, the command and the XDG desktop file. Mixing system and per-user installations can still create two copies.

On pushes, [Build](../.github/workflows/build.yml) tests the packaged upgrade from the public 0.8.4 release on disposable [Windows](../scripts/windows-upgrade.ps1), [Ubuntu](../scripts/linux-upgrade.sh) and [macOS](../scripts/macos-upgrade.sh) runners. Never run these scripts locally. Each test waits for the candidate process to report a rendered page. On Ubuntu the temporary profile for 0.8.4 is removed before installing the candidate. The test checks that its WebKit renderer runs in a separate PID namespace. On macOS both disk images are detached before their apps launch. The test checks the actual running bundle, visible window, migrated state, library probe and Launch Services handlers. Verify consent prompts and login items manually on a disposable Mac. On failure inspect the filtered diagnostics in the job artifacts.

When a desktop window opens, [the page](../src/main.ts) reports its first layout with visible content and a labelled control. A covered window can use a timer if animation frames are suspended. After 12 seconds without this signal, [the app](../cmd/actaviva/page.go) logs the navigation and renderer state and retries the page once. A second timeout opens a native alert. Neither action restarts the recording session. Look for `window: page` and the process ID in the application log. No page text or screenshots are logged.

### Publishing signed desktop updates

**0.9.0 exception.** Because the desktop app identifier changed, publish only manual installers (including the Linux tarballs) and omit all `update-*.json` manifests and the macOS and Windows update archives.

The public key in `mygo.config.ts` is pinned in every desktop build. Keep its Ed25519 private key backed up outside the checkout. For official builds only, supply the matching key contents as `MYGO_UPDATER_PRIVATE_KEY` in the release environment. The workflow exposes the repository secret of that name to the verified stable tag build step only. For an offline signing setup, run `bun scripts/version.ts release vX.Y.Z` in the clean tagged checkout, set `MYGO_LDFLAGS` to its output and provide the key only to the corresponding local `bun run build` command. Do not sign test builds with the release key.

MyGo writes `update-<platform>-<arch>.json` and `actaviva-X.Y.Z-<platform>-<arch>.tar.gz` beside each installer. Include the manifest and archive for darwin-arm64, windows-amd64, windows-arm64, linux-amd64 and linux-arm64 in the same stable draft and its checksums. Linux uses its normal archive. Check each manifest's version, size, signature2 and exact archive URL under `releases/download/vX.Y.Z/` before publishing. Without the signing key the build still accepts future updates but produces no signed manifest. A missing manifest, a mismatched version or a read-only installation leaves the user with the manual release link. MyGo verifies the signed archive for the app, platform and version before replacement and keeps a previous version for recovery if first launch fails.

For a stable release, push the version tag at the tested main commit. Run `gh workflow run build.yml --ref vX.Y.Z -f stable=true` against that tag. Ordinary pushes, including a tag push, keep their development identifiers. Wait for all jobs to pass and verify the packaged revision. Build the unsigned HAP from the same clean tag with `ACTAVIVA_RELEASE_TAG=vX.Y.Z harmony/build.sh` and no signing profile or test fixture. Upload the individual packages, Linux install script and SHA-256 manifest to a draft, verify their digests and then publish the draft as the latest stable release.

## Before submitting a change

- Test with synthetic speech and a disposable library. Keep recordings, personal transcripts, voiceprints, logs, credentials and signing files out of Git. Capture documentation images with sample data.
- Exercise light and dark appearance, the three languages and the smallest supported window after UI changes. The default appearance follows the system.
- Run `bun run licenses` after dependency changes in a checkout with the Swift packages resolved. Review [third-party notices](../THIRD_PARTY_NOTICES.md) and the offline license text.
- Run `bun run check` and `git diff --check`. Review staged files and generated bindings before committing.

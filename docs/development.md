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
| [internal/mobile](../internal/mobile/) and [cmd/mobile](../cmd/mobile/) | Requests of the native clients. A long-lived session with a C interface runs them in the app’s process on phones and tablets |
| [ios](../ios/) and [android](../android/) | Swift and Kotlin interfaces to that session, and their load tests |
| [scripts](../scripts/) | Versioning, translations, notices and repository checks |

## Product website

Run `bun run preview:site` from the repository root to build the site and start the preview at [127.0.0.1:4173](http://127.0.0.1:4173/). Rebuild after edits with `bun run build:site`. The preview serves only `website/dist/`. The desktop app uses a separate build in `dist/`.

Cloudflare Workers Builds deploys [actaviva.kiwi.moe](https://actaviva.kiwi.moe/) from `main` only. Keep root `/`, build command `bun run build:site` and watches `website/*` (includes `website/deploy/`), `src/icons*`, `docs/images/*`, `resources/icon.svg`, `package.json`, `bun.lock`, `tsconfig.json`. The [Worker configuration](../website/deploy/cloudflare.config.ts) prioritizes the script for `/api/*` and `/download/*`. Other matching files go directly to static assets. [Vite](../website/deploy/vite.config.ts) copies only the built site into the Worker assets.

Before the first push with the script, enable [R2](https://developers.cloudflare.com/r2/get-started/) on this account and create a private Standard bucket named `actaviva-installers`. Keep public access off. Check that the build can deploy Workers, use SQLite Durable Objects and bind that bucket. The CLI manages the `ReleaseCatalog` class from the Worker exports. No KV namespace or external Durable Object Worker is needed. Then set the **deploy command** below in Workers Builds before pushing. It still handles the previous assets-only revision. The [cf directory argument](https://developers.cloudflare.com/cf/projects/) is only valid without an entrypoint.

```sh
cd website/deploy && if [ -f worker.ts ]; then bun install --frozen-lockfile && ../../node_modules/.bin/tsc -p . && npx cf@1.4.0 deploy; else npx cf@1.4.0 deploy ../dist; fi
```

For local checks after `bun run build:site`, run `cd website/deploy && bun install --frozen-lockfile && ../../node_modules/.bin/tsc -p . && npx cf@1.4.0 deploy --dry-run`. Check the asset count against `website/dist/` and inspect `.cloudflare/output/v1/workers/default/worker.config.json` for the R2 binding, routing and SQLite export. Run `bun test scripts/website.test.ts scripts/release-worker.test.ts` at the root. On rollout, check the homepage, `GET /api/releases/latest` and a full and ranged download. If necessary, roll back to the previous working Worker version, keeping the bucket and Durable Object data.

The download picker asks the same-origin API first. One named SQLite [Durable Object](https://developers.cloudflare.com/durable-objects/) coordinates refreshes across regions, keeps the last good result and limits GitHub lookups to once per five minutes even on errors. A new instance can serve the [verified v0.9.1 manifest](../website/deploy/v0.9.1.json) if GitHub is unavailable. An optional Worker secret `GITHUB_TOKEN` applies only to release metadata. Never set it in site assets or Vite variables. The browser checks GitHub directly if the site API fails and then keeps GitHub links. In-app update checks still use GitHub directly.

`GET` and `HEAD /download/<tag>/<filename>` accept only exact installers and `SHA256SUMS.txt` from the seed or previously observed stable manifests. This keeps older tabs usable. On the first GET, the Worker follows at most one redirect to `release-assets.githubusercontent.com` and streams the entire file into R2 with the size and SHA-256 supplied by GitHub. Even a first byte range waits for this check. Subsequent reads stream from R2 and support single byte ranges. Failures before serving bytes redirect to the validated GitHub URL. For offline resilience, fetch each new package and checksum list once through the Worker and verify the checksums. Budget storage for old releases or use an R2 lifecycle rule if older files can be fetched again. Use [R2 Standard](https://developers.cloudflare.com/r2/pricing/) for file storage and delivery under the [Cloudflare service terms](https://www.cloudflare.com/service-specific-terms-application-services/). Do not use the general CDN cache as a mirror of external large files.

Only a published stable release with a numeric `vX.Y.Z` tag can supply links. Upload individual installers under the unified `ActaViva-<version>-<os>-<arch>[-<type>].<ext>` naming (`macos`, `windows`, `linux`, `harmonyos`; `x64` or `arm64`). For 0.9.1 only, HarmonyOS keeps `ActaViva-0.9.1-unsigned.hap` so 0.8.4’s About download link keeps working; 0.9.1 opens the release page instead so future releases can use `ActaViva-<version>-harmonyos-arm64-unsigned.hap`. Check [the package list](../website/release.ts) and run `bun test scripts/website.test.ts` when the naming scheme changes. Keep rehearsals marked as pre-releases. The site has no path to Actions artifacts.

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

## Phones and tablets

The iPhone, iPad, Android and HarmonyOS phone clients are in development. They share `cmd/mobile`, built with the `mobile` tag. An app opens the library once, sends requests by name and gets replies, progress and changes through one callback. The library asks the app for what only the system can do: sound files, speech models, offline recognition and safekeeping of keys. See `internal/mobile/session.go` for the messages and `host.go` for the questions.

```sh
bun run test:mobile                  # requests, queue, cancellation and recovery with a stand-in app
scripts/mobile.sh ios                # needs Xcode
scripts/mobile.sh android            # needs ANDROID_NDK_HOME
scripts/mobile.sh harmony            # needs DEVECO_SDK_HOME
ios/Tests/Load/run.sh "iPhone 18 Pro"
android/load/run.sh emulator-5554
ACTAVIVA_SIGNING=… harmony/tests/load/run.sh 127.0.0.1:5555
```

The load tests open the library in a real app twice, with overlapping and cancelled calls and a synthetic key. The iOS test stays offline. Run the HarmonyOS one after every Go update: HarmonyOS refuses Go’s ordinary shared libraries, so `harmony/native/go/overlay.py` replaces how the runtime finds its thread slot. It stops when the installed Go no longer matches.

The phone and tablet app identifier is `moe.kiwi.actaviva`. The iOS recording extension adds `.recording`. The simulator targets use `.sample`, `.screens`, `.load` and `.audio-tests`. Android uses `moe.kiwi.actaviva.core` and `moe.kiwi.actaviva.load` for the library and load test.

### Android phones and tablets

The Compose app targets Android 10 or later on arm64. After `bun install --frozen-lockfile`, use JDK 21, Gradle 9.9.4, SDK 36, Build Tools 36.0.0, CMake 3.22.1 and NDK 28.2.13676358. Install stable Rust with the `aarch64-linux-android` target. Set `ANDROID_HOME` to the SDK and `ANDROID_NDK_HOME` to the NDK. From the repository root run

```sh
scripts/mobile.sh android
gradle -p android :app:assembleDebug :app:assembleRelease
python3 -I android/tests/apk.py
```

The first command cross-compiles the pinned offline [TinyASR runtime](../modules/tinyasr/README.md) and Go, then generates Android resources from the shared translations, icons, fonts and licenses. Repeat it after changing those inputs or adding Kotlin text. The APK check reads the debug and unsigned release packages in `build/mobile/gradle/app/outputs/apk` and checks permissions, JNI symbols, signatures and 16 KiB alignment.

The microphone foreground service writes mono 16 kHz PCM16 into the active recording directory. A silenced microphone records a gap and stops the sample clock. The app keeps draining the same AudioRecord until the system lifts the mute. Manual pause closes that input. Other apps can play audio without suspending capture. A restart finishes pending recordings through the same core request as Stop. The first transcription reads the original mono WAV. When all languages are transcribed, the index job encodes AAC, decodes the whole archive to count frames, compares its SHA-256 after renaming and commits the new playback path before removing the WAV. Until then, including when a pack or service is missing, the original remains playable. A later transcription can decode the hash-checked M4A locally. The library and encrypted credentials live under `noBackupFilesDir`. Device builds require a hardware-backed Android Keystore key for AES-GCM.

For the offline UI checks on an arm64 host, install the SDK emulator, platform tools, command-line tools and the API 36 default arm64 image. Run one at a time with ports 5139, 5576 and 5577 free.

```sh
android/tests/run.sh phone
android/tests/run.sh tablet
```

Android sends only user-selected files through the system document picker. MediaExtractor and MediaCodec convert one audio track to PCM16. The Go library checks the original file for duplicates. Without an approved service, existing audio stays playable and requires an explicit action before later transcription. The same Go queue processes saved and imported recordings. Android 14+ uses a [user-initiated transfer](https://developer.android.com/develop/background-work/background-tasks/uidt) only when a visible activity explicitly requests an upload of ten minutes or more. This includes a silent progress notification and a network estimate. Automatic uploads and API 29–33 use ordinary [resumable jobs](https://developer.android.com/develop/background-work/background-tasks/data-transfer-options) with connectivity constraints. Local inference uses ordinary jobs without a network constraint. Android can [defer or stop jobs](https://developer.android.com/topic/performance/power/power-details). The microphone foreground service covers capture only. Neither computation nor deferred uploads justify claiming a real-time recording or [media conversion service](https://developer.android.com/develop/background-work/services/fgs/service-types).

Each JobService grant covers one recording and one stage in the shared SQLite queue. On a stop, finish the current segment if the process can still run, save its answer atomically and wait for another grant. Reopen resumes unfinished stages. An unanswered POST may already have been accepted. Check with the provider before manually retrying. Automatic recovery never sends an uncertain segment again. Changes to the destination require confirmation. A user force-stop may kill the app without a callback.

The manifest blocks cleartext network traffic. Go sockets independently require HTTPS, except for explicitly chosen custom HTTP addresses on loopback or a private network. The transport checks the address of the actual connection, bypasses proxies for this exception and rejects cross-origin redirects. The service editor shows a warning for unencrypted connections. The simulator build restricts service calls to loopback. The tests use an isolated adb reverse tunnel to a temporary fake HTTP server on this Mac.

On a new Android library, Lightweight is recommended and requires an explicit language pack download. Only the app's no-backup directory receives the hash-checked files. Captions follow the growing PCM file on a separate worker. A lag of 15 seconds stops captions. The saved file still receives a full pass, with local checkpoints after each 110–120 second window. Missing languages are shown beside the transcript. Notes retain their own text consent and connectivity requirement.

For the offline speech tests, generate synthetic WAV, M4A and MP3 fixtures on macOS with LAME installed using `bash android/tests/speech.sh`. Set `ACTAVIVA_TINY_PACKS` to a private directory containing the five compressed files for zh, en-ru-uk, ja, Silero VAD and TinyLID from the pinned revision. The test server serves these files over loopback. Without this variable the speech tests are skipped. Never commit these inputs.

Each run creates and removes its own AVD, uses a separate adb server and addresses only `emulator-5576`. The debug-only `-Psimulator` build uses `moe.kiwi.actaviva.simulation`. It has no microphone permission, injects synthetic PCM and microphone mute events, mutes playback and uses a short foreground service. It uses Android Keystore but accepts software backing. Screenshots go to `build/mobile/shots/android`. Real audio routing, notification permissions, microphone service restrictions, secure hardware and prolonged screen-off recording still need physical-device checks.

### iPhone and iPad

On an Apple silicon Mac with Xcode 26.1 or later, build the Swift 6 app for iOS 18 and later from the repository root.

```sh
bun install --frozen-lockfile
scripts/mobile.sh ios
xcodebuild -project ios/ActaViva.xcodeproj -scheme ActaViva -configuration Debug \
  -destination 'generic/platform=iOS Simulator' -derivedDataPath build/mobile/DerivedData build
```

The first script builds the device and simulator slices of ActaVivaCore, generates three localizations from `internal/i18n` and prepares the app icon, Reicon templates, avatars, fonts and version settings under `build/mobile/ios`. It also builds the arm64 ActaVivaSpeech framework for both targets. This reuses the exact Swift packages in the desktop speech lockfile. The initial build needs network access to fetch the packages and the Xcode Metal compiler. It does not fetch weights. Run it again after a Go or version change. For resource or Swift text changes alone, run `bash ios/resources.sh`. Keep the signing team and identities in local build settings outside the project.

First run asks before inserting the silent text sample. Declining leaves the library empty and can be revisited under Settings → General → Getting Started. Both paths lead to recording and optional model setup. Search shows matched timestamps and opens the source. Only tapping Search with AI sends the query and recording catalog to the configured service. A picker selection stays private until copied into the sandbox. The library compares the original content hash before queueing each file. Undoing a vocabulary paste restores only the entries it changed, unless one changed again.

The app uses the same DiceBear renderer and due dates as desktop and ArkUI. At build time `ios/avatars.ts` prepares the finite set of portrait layers and verifies that the selected drawings exist. At runtime JavaScriptCore chooses those local assets by name and saved appearance. Only SwiftUI draws them.

The ActaViva scheme opens the app’s private Application Support directory. Recording data is excluded from system backups by default. Opting in under Settings → General changes the directory attribute immediately. The keychain stays device-only. Only a device build can ask for the microphone. The tap writes 16 kHz mono PCM16 into the live folder and counts written frames. On stop or a subsequent launch the library finishes the mix, verifies the AAC and removes the mix. Without transcription support the title is indexed and the recording can be played or requeued. The app compiles the desktop module’s `Media.swift` directly. Keys stay in a device-only Keychain item accessible after the first unlock. If Keychain is unavailable, opening the library fails without resetting the keys.

When recording starts in the app, the Live Activity runs a system timer anchored to the written sample count. It refreshes at state changes and about once per minute, adjusting the start only for drift over one second. Pauses and interruptions show static sample times. If the system stops accepting updates, the activity asks the user to open the app after ten minutes. This hides the timer and pause button but keeps Stop available until the activity ends. The last timer may continue until then. The stale screenshot injects an eleven-minute-old sample with the system stale flag still pending. The clock test also covers the flag itself. The app removes old activities on relaunch.

The controls use both AudioRecordingIntent and LiveActivityIntent to change an existing recording in the app process. Disabling Live Activities removes the system controls. Starting and controlling a recording in the app still works. Interruption notifications are independent of ActivityKit and require notification permission. The notification prompt follows the first successful start. A failed reactivation stays interrupted until the next opportunity, including a return to the foreground. A manual pause stays paused. Hardware route changes keep the session active. Only a stopped engine or a changed input format needs a new tap and converter.

Each interruption is journaled in `interruptions.json` in the live directory. Each entry stores the frame index and wall-clock timestamps in Unix seconds. An absent end means capture never resumed. The core copies the log into the recording directory before inserting the row, so recovery preserves gaps without adding silence or changing the database schema.

Run `ios/Tests/Audio/run.sh <UDID>` on a disposable simulator after building the core. It injects synthetic PCM, kills the test app while recording, reopens its library, compares media output against the desktop module and checks two hours of accelerated input. The simulator-only Sample scheme uses a separate synthetic source and muted playback. Neither test uses microphone permission. With the local 0.8.4 and 0.9.0 history and cached Go dependencies, run `ios/Tests/Audio/compat.sh <UDID>` instead to also generate and open both older databases. The audio suite always restores the frozen 0.9.0 archive and checks both recordings after reopening. To also exercise installed public Core ML weights, pass `ACTAVIVA_TEST_MODEL_CACHE="$HOME/Library/Caches/qwen3-speech"` to this script. Only catalogued files with matching digests are copied to the disposable simulator. Missing weights and unavailable system recognition are reported as skips. The tests synthesize speech to files without playing it. With the model cache, install the Kyoko, Samantha and Tingting system voices on the build Mac. The integration test runs the simulator app in Simplified Chinese and checks Japanese, English and Mandarin separately through both the live reader and the saved recording queue. The Japanese check requires kana as well as the expected word. The simulator test requests CPU-only inference from the speech package because its emulated Neural Engine can return an all-zero WeSpeaker vector. The app on physical devices does not set this override.

Tap the recording timer to open the live page. Returning to the library keeps the capture running. The app reads only committed microphone frames. For a specified language, live and saved on-device recognition prefer an installed offline SpeechTranscriber or DictationTranscriber on iOS 26 and later. Earlier systems and missing locales can use a downloaded Qwen3-ASR 0.6B model. Automatic detection uses that model without a language hint whenever it is installed. Otherwise an available offline system recognizer listens in the system language. Settings and the live view disclose this limitation. If neither is available the recording remains playable and can be processed later. The Sample target can inject a deterministic source. The interface gives a source the path to `mic.pcm` and an offset in committed frames. It expects drafts, confirmed turns and the final frame count. Only confirmed turns enter the local outline. The core stages them in `live-turns.json` before finishing the mix. The production reader always requests a full file pass with speaker separation after capture. A source that provides a complete final transcript can stage it in the same transaction as the recording. After an interruption, a retry, or a missing final frame acknowledgement the preview stays separate and unindexed. The full audio remains eligible for transcription.

Use `ios/Tests/Sample/run.sh phone` or `ios/Tests/Sample/run.sh pad` to generate screenshots under `build/mobile/shots/ios`. Each run creates and removes one iOS 27.0 simulator. The fixture imports the silent text sample locally, with muted playback. Close other iOS simulators first. The test script writes only to disposable libraries. The script starts a loopback-only chat fixture on a random port and shuts it down with the simulator. The `Features` and `Voices` copies are separate from the home screen fixture. Map tests navigate by saved timestamps. Edit tests check a split and undo. The loopback server returns synthetic insights with citations. Only Sample can inject a deterministic embedding via `-voice-engine`. In the app, enrollment is enabled only after the WeSpeaker model is installed. Existing names remain visible without it. The iPad tests exercise a 430-point compact column and drag the system window handle to check the three pages in a resized window. The latter test reports a skip when the system disallows window resizing.

`bun run test:mobile` exercises an audio-only recording through the processing queue, local test transcription and chat servers, notes, to-dos and citations. A batch of pending recordings requires both the IDs shown to the user and the consent scope of the current transcription service. Saving settings alone never submits that batch. Single-recording questions use `ask` with a required recording ID. Only `askLibrary` searches the whole library.

#### Offline speech

Settings → Models → On device lists all three downloads before any transfer starts. The pinned Core ML ASR files and tokenizer total 945,583,332 bytes. Community-1 needs 33,699,183 bytes and WeSpeaker needs 13,339,594 bytes. The OS manages its own speech assets. The app never requests a system asset installation in the queue. An explicitly configured remote transcription service still takes precedence for saved files. Live audio always stays local. A download uses Wi-Fi by default, saves validated ranges outside the backed-up library and never shares credentials with either host. Cancel keeps the partial download. Delete removes the local copy and partial ranges. Model weights do not go into the app bundle or an archive.

The default Core ML path permits CPU and Neural Engine only, even in the foreground. Model work runs off the recorder thread. File transcription reads bounded windows, and preview drops out when it falls more than one minute behind. Speaker separation needs a whole-file timeline and skips under memory pressure. After a missing model or failed transcription, use Reprocess in the recording menu. The app asks for confirmation before submitting previous recordings. No download requeues a recording by itself.

See the [physical-device speech test](ios-speech-test.md) for the optional Debug entry point, identical synthetic fixtures, thermal and accuracy checks. Results on physical devices are pending.

#### Device checklist for a release build

These checks have not yet been run on physical devices. Use a test library, consented test speech and one device at a time. Record the OS, device, input, elapsed time, battery level and free space before and after each test.

- On a fresh install verify the microphone prompt only appears on Record. Deny it, follow the Settings action, allow access and try again. Check all three permission translations.
- Record for two hours with the screen locked. Switch apps and return, pause for a measured interval and resume. Compare the sample clock with the saved file, excluding the pause. Listen across each transition and check for gaps, repeated words and clipping. Log battery drain, temperature and memory during the run.
- Interrupt with a call, alarm and Siri. Test both automatic and denied resumption. Check the interrupted notification and the frozen sample count on the Lock Screen and Dynamic Island. Return to the app and check automatic recovery. Stop during an interruption and inspect the saved gap. Repeat with notification permission denied. Disable Live Activities and verify that in-app recording, controls and authorized interruption alerts still work. Pair, switch and disconnect Bluetooth headsets, then unplug a wired headset. Check the selected input and verify the app either continues or shows an interruption. Reset media services on a development device and repeat.
- Stop from a recording’s detail view. Verify playback works with the silent switch on, pauses when headphones are unplugged, releases other apps’ audio on pause and cannot play while recording.
- Force quit in mid-sentence and reopen. Check that only one recording returns and no more than a second is missing. Repeat under low storage and during background task expiration. Verify the old Live Activity is gone after reopening. After processing, check for a playable AAC and no leftover uncompressed mix.

## Library recovery and desktop regression checks

Use an isolated library for the following checks. Closing the last window on Windows or Linux quits the app and releases the queue. On macOS use **Quit**. Run `actaviva process` against the same library to resume unfinished jobs.

- `actaviva history ID` prints the snapshots saved when a new transcript replaced the previous one. Each snapshot includes the old lines, notes and to-dos with their original evidence. Deleting the recording also deletes this history.
- `actaviva restore-settings` restores `settings.json.bak` only when the current configuration is damaged. A private copy of the damaged file is kept. These files contain credentials. Keep them out of logs and source control.
- Automatic Markdown export records a content digest. After a manual edit, ActaViva preserves the edited file, writes the new export separately and reports the conflict. Check both files before retrying from the recording page.
- `actaviva import talk.mkv --track 2` selects the second audio stream for both playback and recognition on FFmpeg systems. Track numbers start at one. The desktop track menu can import another stream as a separate recording.
- `actaviva search project --json --offset 60` skips 60 matching recordings. Use `--rec ID --line-offset 40` to continue within one recording. The MCP search tool accepts `offset` and `line_offset`.

`go test ./cmd/actaviva -run TestConcurrentCLIImport -count=3` starts twelve independent processes per run and checks that one source produces one recording while every settings update survives. Run [the Linux close test](../scripts/linux-close.sh) in an isolated X11 session with Openbox and xdotool. On Windows, [the smoke test](../scripts/windows-smoke.ps1) uses the installed offline English recognizer and synthetic speech with a pause, then checks queue ownership before and after closing the desktop window.

## HarmonyOS PC library transfer

The 0.9.1 HAP keeps `dev.actaviva.app` so existing installations can export before the identifier changes in 1.0.0. Only HarmonyOS PC exposes [Export library](../harmony/README.md#export-your-library-before-100). The import function is for testing the restore path. Do not uninstall the old app before verifying a restore.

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
bun run build -- -platform windows/amd64,windows/arm64 -skip-installer
bun run build -- -platform linux/amd64,linux/arm64
```

Find packages in `build/`. Linux releases ship DEB, RPM and AppImage (`linux.formats` in `mygo.config.ts`); `tar.gz` and `install.sh` stay local build byproducts and are not uploaded or published. Windows releases ship dual-scope MSIs (`ActaViva-<version>-windows-{x64,arm64}.msi`, built on Windows with pinned WiX Toolset 5.0.2 via `scripts/windows/build-msi.ps1`: per-user by default, or `msiexec /i ActaViva-<version>-windows-x64.msi ALLUSERS=1 /qn /norestart` for per-machine deployment) and portable ZIP archives (`ActaViva-<version>-windows-{x64,arm64}-portable.zip`). Per-machine MSI installation cannot remove legacy per-user EXE installations belonging to other user accounts on a shared computer; when the current user has a legacy per-user EXE installed, the per-machine install prompts them to uninstall it first or upgrade per-user in place. On Windows Server or managed PCs where the `DisableMSI` policy blocks non-admin installs, non-administrators cannot install the MSI themselves and need an administrator install or the portable ZIP. In portable mode (detected strictly by `ActaViva.portable` next to `ActaViva.exe`), all data lives under `<exeDir>\data` (`library`, `state`, `logs`, `webview2` via `WEBVIEW2_USER_DATA_FOLDER`), API keys are protected per Windows machine and user with DPAPI under `<exeDir>\data\library\secrets\<hash>.dpapi` (so moving the folder across PCs never overwrites another PC's keys, keeps each PC's Agent key stable across restarts, and prompts to re-enter API keys only when remote services need them), Open at Login is disabled, and read-only locations fail with a native dialog instead of falling back to `%APPDATA%`. Build macOS on a Mac. Omit `-skip-dmg` to create a disk image. The [HarmonyOS build](../harmony/README.md#build) uses the DevEco SDK separately. Keep signing credentials outside the checkout.

Linux builds require `dpkg-deb` from dpkg (including when cross-compiling). Use `bun run build` so the [build script](../scripts/build.ts) adds Debian maintainer scripts after MyGo packages the app. The signed update archive stays unchanged.

[WebKitGTK 6.0 requires a web process sandbox](https://webkitgtk.org/reference/webkitgtk/stable/migrating-to-webkitgtk-6.0.html). [Ubuntu 24.04 restricts capabilities in unprivileged user namespaces](https://discourse.ubuntu.com/t/ubuntu-24-04-lts-noble-numbat-release-notes/39890). Without an exception, bubblewrap can fail while setting up the UID map. The DEB registers a [profile](../scripts/debian/actaviva-webkit) allowing `userns` for the root-owned `/opt/actaviva/actaviva` and its inherited execution context. It skips hosts without the restriction, AppArmor 4 or the parser, and systems with a dedicated bubblewrap profile. Removal and replacement detach the package's link and request policy removal. If a container denies policy loading, the installer removes only a link it just created and warns that the window may not open. An unload failure warns about the remaining policy. Neither failure stops package management. RPM and AppImage rely on the host allowing bubblewrap. Never grant a profile to a user-writable path.

ActaViva uses Pride Versioning. Run `bun run bump` once per new version to advance the last segment across platforms. Rebuilding the same version keeps the number. **Settings → About** displays the short Git revision. Click the version to copy the build identifier. An orange label marks development builds. Only a verified stable release built from its matching clean tag receives a release identifier. The desktop and HarmonyOS clients use GitHub's latest stable release. Automatic checks require an explicit choice in setup or About. The CLI and MCP server never check.

### Desktop identifier change

Desktop releases through 0.8.4 used `dev.actaviva.app`. Desktop 0.9.1 uses `moe.kiwi.actaviva`. Quit the old app first and replace it in place once. The updater signs the app identifier, platform, version and archive digest. A signature for the new identifier is invalid for the old one. Never relax that check. Subsequent updates use the new identifier and the same public key. Test with disposable keys and isolated directories. Never run upgrade fixtures against an installed app.

- **State and preferences.** MyGo 1.0.0-beta.15 uses `PathUserData` for window state, restoration, recent documents and the Windows and Linux language file. On GUI launch, missing files move from the old ID and then from `记得` under the user config directory. Existing files in the destination win. Conflicts, links and files that cannot be hard-linked remain in the source. Reopening completes interrupted moves. The CLI leaves old state alone. Before importing the window state, the macOS app checks for a supported AppleLanguages selection from the old domain. It keeps any choice already made in the new domain. Other macOS defaults stay with the old domain. Logs use the app name. Appearance, models and recordings stay in the existing library, including `~/Library/Application Support/ActaViva` on macOS.
- **Web storage.** Only the set of collapsed folders uses localStorage. WKWebView can start with a fresh store on macOS. Do not copy active WebKit databases. Windows retains `%LOCALAPPDATA%\ActaViva\WebView2`. Linux uses WebKitGTK's default network session and the same executable name.
- **Running instances.** MyGo uses the identifier and app name for its single-instance lock, so different versions can open separate windows. Both require the same library's `.pipeline.lock` before starting workers. Only the new GUI that owns the queue starts its recovery pass. Exit older versions before recording or editing. The development launcher uses `moe.kiwi.actaviva.dev` and a separate state directory. Set `ACTAVIVA_HOME` and `ACTAVIVA_VOICEPRINTS` for tests as the library location is independent of the identifier.
- **Login and notifications.** macOS manages login items, microphone, system audio and notification consent by app identity. Review them after replacement. Windows migrates the matching executable's Run value and StartupApproved setting on first GUI launch. Linux moves the XDG autostart file and retains disabled flags. Windows notifications use the tray and Linux sends the same app name over D-Bus. Existing delivered notifications do not transfer.
- **Links.** Keep `actaviva://` and `jide://`. The macOS bundle declares both. Replace the old copy in Finder because the macOS install script refuses a different bundle identifier and Launch Services may select either copy if both remain. The Windows MSI writes both URL handlers. Linux keeps both MIME handlers in `actaviva.desktop`. ActaViva uses the packaged registrations, not MyGo's optional per-user URL handler.
- **Windows.** Windows releases ship only MSI installers and portable ZIPs (no NSIS EXE). The [WiX definition](../scripts/windows/ActaViva.wxs) detects an existing per-user NSIS EXE (`dev.actaviva.app` from 0.8.4 or `moe.kiwi.actaviva` from 0.9.1-rc.1) via `RegistrySearch` and takes over its original installation folder (including custom paths) declaratively without running the legacy `Uninstall.exe`, removing the legacy uninstaller, metadata, and `dev.actaviva.app` ProgIDs/Open With entries in a rollback-safe transaction. Per-machine installation (`ALLUSERS=1`) refuses to run while the current user has a legacy per-user EXE installed. True uninstall removes ActaViva's `Run` and `StartupApproved` values without touching upgrades or other apps.
- **Linux.** Upgrade through the same packaging channel. DEB and RPM retain the package name `actaviva`, `/opt/actaviva`, `/usr/bin/actaviva`, `/usr/share/applications/actaviva.desktop` and the hicolor icons. Users who installed 0.8.4 with `install.sh` (`~/.local/actaviva.app`) should remove that user installation before switching to DEB, RPM or AppImage so two copies do not coexist; the library in `~/.config/ActaViva` is unaffected.

On pushes, [Build](../.github/workflows/build.yml) tests the packaged upgrade from the public 0.8.4 release on disposable [Windows](../scripts/windows/test-msi-and-portable.ps1), [Ubuntu](../scripts/linux-upgrade.sh) and [macOS](../scripts/macos-upgrade.sh) runners. Never run these scripts locally. Each test waits for the candidate process to report a rendered page. On Ubuntu the temporary profile for 0.8.4 is removed before installing the candidate. The test checks that its WebKit renderer runs in a separate PID namespace. On macOS both disk images are detached before their apps launch. The test checks the actual running bundle, visible window, migrated state, library probe and Launch Services handlers. Verify consent prompts and login items manually on a disposable Mac. On failure inspect the filtered diagnostics in the job artifacts.

When a desktop window opens, [the page](../src/main.ts) reports its first layout with visible content and a labelled control. A covered window can use a timer if animation frames are suspended. After 12 seconds without this signal, [the app](../cmd/actaviva/page.go) logs the navigation and renderer state and retries the page once. A second timeout opens a native alert. Neither action restarts the recording session. Look for `window: page` and the process ID in the application log. No page text or screenshots are logged.

### Publishing signed desktop updates

**0.9.1 exception.** Because the desktop app identifier changed, publish only manual installers and omit all `update-*.json` manifests and macOS/Windows update archives.

The public key in `mygo.config.ts` is pinned in every desktop build. Keep its Ed25519 private key backed up outside the checkout. For official builds only, supply the matching key contents as `MYGO_UPDATER_PRIVATE_KEY` in the release environment. The workflow exposes the repository secret of that name to the verified stable tag build step only. For an offline signing setup, run `bun scripts/version.ts release vX.Y.Z` in the clean tagged checkout, set `MYGO_LDFLAGS` to its output and provide the key only to the corresponding local `bun run build` command. Do not sign test builds with the release key.

MyGo writes `update-<platform>-<arch>.json` beside each release target. On macOS it pairs with `actaviva-X.Y.Z-darwin-arm64.tar.gz`; on Linux the manifest carries an `appImage` block signed for the AppImage (DEB and RPM under `/opt` are left to system package managers, and `tar.gz`/`install.sh` are not published). Check each manifest's version, size, signature2 and exact download URL under `releases/download/vX.Y.Z/` before publishing. Without the signing key the build still accepts future updates but produces no signed manifest. A missing manifest, a mismatched version or a read-only installation leaves the user with the manual release link. MyGo verifies the signed payload for the app, platform and version before replacement and keeps a previous version for recovery if first launch fails.

For a stable release, push the version tag at the tested main commit. Run `gh workflow run build.yml --ref vX.Y.Z -f stable=true` against that tag. Ordinary pushes, including a tag push, keep their development identifiers. Wait for all jobs to pass and verify the packaged revision. Build the unsigned HAP from the same clean tag with `ACTAVIVA_RELEASE_TAG=vX.Y.Z harmony/build.sh` and no signing profile or test fixture. Upload the individual packages and SHA-256 manifest to a draft, verify their digests and then publish the draft as the latest stable release.

## Before submitting a change

- Test with synthetic speech and a disposable library. Keep recordings, personal transcripts, voiceprints, logs, credentials and signing files out of Git. Capture documentation images with sample data.
- Exercise light and dark appearance, the three languages and the smallest supported window after UI changes. The default appearance follows the system.
- Run `bun run licenses` after dependency changes in a checkout with the Swift packages resolved. Review [third-party notices](../THIRD_PARTY_NOTICES.md) and the offline license text.
- Run `bun run check` and `git diff --check`. Review staged files and generated bindings before committing.

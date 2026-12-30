# ActaViva for HarmonyOS

The HarmonyOS 7 (API 26) ARM64 application contains two device-specific entry modules. Install only the HAP matching the device. Both use ArkUI and the Go library in [internal/mobile](../internal/mobile/).

- **Phones and tablets** load the library in-process via [session.c](native/session.c) and the [Go build overlay](native/go/overlay.py). The floating tabs become a sidebar on wide windows. Open a recording for notes, transcript and a saved map if available. Service keys go to Asset Store Kit with synchronization disabled. Large sets are split into 1024-byte parts and committed by replacing a single manifest. The previous single-item format migrates at first open. Start a recording in the foreground. An audioRecording continuous task keeps it active in the background. If the task is unavailable, the app warns you and pauses when hidden. An audio interruption is recorded at its sample position. A system resume signal may restart capture only in the foreground, never after a manual pause. Tap the timer to resume or stop and save. The recording details show the interruption times.
- **PC** retains the original entry module, window sizing and standalone executable. The phone installer rejects this executable even if it is never started. [devices.py](devices.py) builds the two entries from the same source tree, with the executable and its permission only in the PC entry.

## PC

The window uses ArkUI. AudioKit records, MediaKit plays audio and the platform codecs decode imported files. The app runs its own signed copy of the Go recording library and SQLite with FTS5 in its sandbox. The two processes communicate over a private socket pair. The app needs no desktop host or browser. A loopback port opens only when you enable MCP in Settings.

On first launch, choose whether to import a text sample with notes and tasks. Its silent WAV is generated on the device for playback and seeking. Declining opens a shorter tour without adding data. Open **Settings → General → Getting Started** to try it later. Esc closes the tour. Automatic update checks are optional at the end.

## Recording and playback

- Use the arrow next to **Record** to select the microphone, system audio where supported, or both. The app remembers your choices. Enable **Live transcript** and start recording to open the meeting view. Click the sidebar timer to return after switching pages.
- Offline Core Speech Kit recognizes Mandarin on supported devices. When both inputs are selected, the app aligns and mixes them on the recording clock. The recording continues if recognition stops. Retry when recording resumes.
- Live speaker numbers are estimates based on short samples. Overlapping speech, similar voices and noise can cause mistakes. In **Voiceprints**, choose a single-speaker recording with the speaker’s consent. The app keeps features from the first 20 seconds locally for future matches.
- The mind map groups nearby turns on device. Switch between the map and grouped key points. Click a point to locate the speaker’s words. Use Ctrl+F to search confirmed turns, or filter the timeline by speaker. Edit the title at the top to name the saved recording. Optional **AI** organization needs a separate confirmation for each recording. Only recent transcript text goes to the chosen loopback model. Make sure your local service does not forward it. If that service fails, earlier points stay visible and new ones come from local extraction.
- Keep the app open while recording. Pause, resume or stop in the recording controls. After 10 minutes of silence, a one-minute countdown appears. Sound or **Keep recording** resets the timer. At zero the app stops and saves. **Stop** saves audio, a time-linked map when available, and confirmed turns from an uninterrupted session. If transcription was interrupted, run recognition on the saved audio. If the app closed unexpectedly, choose **Recover recording** in the library.
- Click a timestamp, paragraph or saved map point to listen. With no audio, a citation locates the text. Use Ctrl+F to search and Alt+Left or Alt+Right to skip 15 seconds. Double-click a paragraph to edit, press Enter to split it, choose a speaker for each part and press Ctrl+Enter to save. Use Esc to cancel. Undo from the recording menu. Copy notes or export Markdown from the toolbar.
- Import WAV, M4A, MP3, AAC, MP4 or transcript JSON with `segments`. Media imports keep the first audio track as 16 kHz mono PCM, about 115 MB per hour. Keep the original for full fidelity. JSON imports ignore `source_file`. Drop files onto the app window or select multiple files in the picker. An identical transcript or decoded audio file with the same normalized name opens the existing recording when picked alone.
- Search titles, transcripts and indexed notes. Organize recordings with folders, subfolders, categories and tags. Ask across recordings from the sidebar or open a single recording for notes, insights and answers with citations. Filter to-dos by owner or status. Select a participant in Voices to see their recordings. Merging an unregistered participant requires confirmation and cannot be undone.

## Export your library before 1.0.0

Version 0.9.0 still uses `dev.actaviva.app`. Sign the HAP with the same identity as the existing installation and update in place. Version 1.0.0 will use a different app identifier, so HarmonyOS will give it a separate sandbox. Keep the old app until you have checked the restored library. The 0.9.0 interface only offers export.

Stop recording and recover any unfinished recordings. Choose **Settings → General → Export library** and save a new `.actaviva` file outside the sandbox. Allow roughly the size of the library at the destination, including about 115 MB per hour of audio. Keep the app open until it reports success. You can cancel and start again. Discard any partial file after an interruption. Export again if you change the library.

The file includes audio, transcripts, notes, tasks and completion status, insights, folders, tags, categories, vocabulary, edit history, avatars, voiceprint features and portable settings. **It is unencrypted.** Keep it private. API keys, the Agent key and model sharing approvals are excluded. You will need to enter keys and review recipients again.

Review the result before relying on the file. The export lists skipped items, including recording titles and dates where available. Missing, unreadable, invalid or linked attachments and unreadable history entries are skipped. The database transcript, notes and tasks stay with the recording. A recording without audio will be restored without playback. Recover missing files if possible and export again. Invalid input preferences or voice data can be skipped. If the settings file cannot be read, safe defaults are exported and the omission is reported.

A database read error, a change detected while copying a file, a destination write failure, insufficient space or cancellation stops the export. Address the reported problem and start another export. Discard interrupted files, even if they look complete.

## Settings and privacy

- **General** follows the system language and appearance by default. Set your name and aliases here.
- **Models** supports Ant Ling, Qwen, Zhipu, OpenAI, SiliconFlow, Groq, Mistral, ElevenLabs and custom OpenAI-compatible services for saved recordings without a transcript. **Recognition language** applies to the next transcription, including existing recordings. The editor indicates when a service can only detect the language automatically.
- System transcription and live captions support offline Mandarin only. Selecting **Auto-detect** does not add language detection to the system engine. Selecting another language, such as Japanese, turns off live captions and Mandarin fallback. Use a configured service for that recording. With **Chinese** or **Auto-detect**, a confirmed service request that fails or returns no text can retry the whole file in Mandarin. Turn off system fallback to disable those retries.
- Choose a service, then fetch its models or enter an ID manually. Fetching a list never selects a model. Ant Ling and Zhipu provide an editable transcription example instead of a list. The editor identifies text models that forward requests to the cloud.
- Add GPT, Gemini, Claude, DeepSeek or multiple custom text services. The picker also checks the default loopback addresses of Ollama, llama.cpp and LM Studio for available models. Select separate models for notes, questions and insights. Use the service menu to order backups. Automatic switching is off by default and never applies to the live map. No service is preconfigured. Review the recipient when you first save a service or change its endpoint, protocol or model. After confirmation, open **Data sharing** to see the details. Transcription services receive audio. Text services can read transcripts, notes and questions. Use HTTPS for remote services.
- **Vocabulary** manages corrections and automatic replacements. Select misheard text in a transcript to correct that recording or confirm a library-wide correction. Undo restores the affected lines. When a spelling is already assigned to a different word, choose whether to move it. **Categories** manages recording types, icons, colors and tags.
- **Agent** grants read-only or management access for this session. Copy the standard MCP configuration to a trusted local client. Its model can see what the client reads. Only `127.0.0.1` is supported. Closing the app stops the server.
- **About** lists the website and GitHub separately. Click the version and short commit hash to copy the build number. Development builds carry an orange label. Read the [privacy policy](../docs/privacy.md) and licenses offline or check GitHub for the latest stable release. Automatic checks are opt-in on first use or in **Settings → About**. A red dot on **Settings** leads to the new HAP. Sign it with the original signing identity before installing over the existing app. HarmonyOS cannot install an unsigned update automatically.

This build keeps its own library in the app sandbox. It does not sync with a Mac. The macOS speech models, watched desktop folders, automatic Markdown export, launch at login, CLI and LAN MCP are unavailable.

## Build

Set `DEVECO_SDK_HOME` to the SDK root containing `default/openharmony/native`. Put the API 26 DevEco command-line tools (`ohpm`, `hvigorw` and `hdc`) on PATH. Install the `aarch64-unknown-linux-ohos` Rust target (`rustup target add aarch64-unknown-linux-ohos`) for `libtinyasr.so`. Use Go 1.27.3+, Bun 1.3+, Python 3 and unzip. Run from the repository root.

```sh
bun install --frozen-lockfile
harmony/build.sh
```

For a device build, export `ACTAVIVA_SIGNING` pointing to a private JSON file containing the DevEco `signingConfigs` array for `dev.actaviva.app`. Use a debug profile covering the target device. Keep certificates, passwords and that file outside the repository. The build only injects them into the staging project under `build/harmony`. Without that variable the result is unsigned.

The build creates one distribution archive, `build/harmony/ActaViva-signed.app`. For local deployment use `build/harmony/ActaViva-handheld-signed.hap` on phones and tablets or `build/harmony/ActaViva-signed.hap` on PC. All use the same bundle name. The following commands target a PC.

```sh
harmony/build.sh
hdc -t "$TARGET" install -r build/harmony/ActaViva-signed.hap
hdc -t "$TARGET" shell aa start -a EntryAbility -b dev.actaviva.app
```

Local builds default to development mode. For an official release, use a clean checkout of the matching tag, a suitable signing profile and `ACTAVIVA_RELEASE_TAG=vX.Y.Z harmony/build.sh`. The build verifies the tag and selects release mode. `LLVM_OBJCOPY` can select a compatible local LLVM executable.

## Tests

Run the shared tests with both storage drivers.

```sh
CGO_ENABLED=0 go test ./...
go test -tags 'harmony sqlite_fts5 sqlite_omit_load_extension' ./cmd/harmony ./internal/mobile ./internal/core
```

For a phone or tablet, build with the synthetic PCM described below and install `build/harmony/ActaViva-handheld-test-signed.hap` on a disposable emulator. The test entry uses a separate `ActaViva-mobile-test` directory. It exercises the in-process session, sample, silent WAV playback, an injected PCM track with supplied transcript lines, saving a map, reopening the session and searching. Check for `PASS reopen, search and cleanup`. The offline test also checks task and folder changes, transcript edits, vocabulary undo, synthetic voice enrollment and removal, multi-file import, recognition languages and model-specific hints. It needs no server or microphone. To include AI search, cited answers, insights and API discovery in a disposable emulator, start the same loopback fixture and reverse forwarding as on PC, then create the empty file `cache/test-services` inside the handheld module's sandbox before starting the test HAP. Remove the marker and forwarding rule after the test. Restore the ordinary handheld HAP after testing.

The handheld test uses synthetic PCM and simulated focus events to check recording interruptions, release of the actual continuous task and manual pause. For a process restart check, create an empty `cache/test-restart` alongside the optional service marker. After `PASS reopen and search; restart to verify keys`, stop the test process and launch it again. Expect `PASS process restart, nine keys and cleanup`. This verifies recovery of nine synthetic keys across restarts, checks the settings file for plaintext and removes the test assets and test library.

The PC device test has a separate launcher and a disposable `ActaViva-test` library. It temporarily replaces the installed app. Close any recording before testing and restore the ordinary package afterward. Never distribute the test package.

1. Set `ACTAVIVA_TEST_PCM` to a synthetic Mandarin clip, 16 kHz mono signed 16-bit little-endian PCM. Say “今天讨论图书馆的开放时间。下周一上午九点，嘉慧负责发送通知。” Allow several seconds for speech after “图书馆”. Test builds use FFmpeg on the build host to make stereo fixtures. No test audio is checked in.
2. Run `bun harmony/tests/fixture.mjs` on the build host. The default HTTP replies are fixtures. Pass `--omlx` to send only the matching synthetic clip to an existing local `Qwen3-ASR-1.7B-8bit` service on port 8000. The optional `OMLX_API_KEY` stays on the host. Notes and answers are deterministic in both modes.
3. With `TARGET` set to the selected HDC device, run the following in another terminal with the same test clip and signing environment.

```sh
harmony/build.sh
hdc -t "$TARGET" rport tcp:31682 tcp:31683
hdc -t "$TARGET" install -r build/harmony/ActaViva-test-signed.hap
hdc -t "$TARGET" shell aa start -a EntryAbility -b dev.actaviva.app
hdc -t "$TARGET" shell hilog -x | grep 'ActaViva TEST'
```

4. Check for `PASS live map, on-device AI route and saved evidence` and `PASS service failure to offline transcript`. The empty reply fixture must fail with fallback off and produce “图书馆” with fallback on. A successful service response must skip offline recognition. The test also checks the selected language on a recording created before the setting changed, a Japanese request with no Mandarin fallback, and text and transcription model lists returned by the test service. After `PASS recording through Markdown`, force-stop and reopen this test app. Check for `PASS restart and cleanup`. The test also covers optional sample import and silent WAV playback, the silence timer with simulated time, drag records from the unified data framework, vocabulary conflicts, library-wide correction and undo, input alignment, live partial results, switching back from the local test model to extraction, pause and resume with injected audio, muted playback and seeking, decoding, duplicate imports, search, edits, citations, tasks, copying notes and export of both Markdown and the library archive. On success the test launcher saves a snapshot of its results component as `suite.png` in its cache. The second run replaces that snapshot. It does not grant permissions, record the room, automate the file picker or evaluate the quality of a text model.
5. Stop the fixture server and remove only the forwarding rule created for this test. Restore the ordinary package.

```sh
hdc -t "$TARGET" fport rm tcp:31682 tcp:31683
unset ACTAVIVA_TEST_PCM
harmony/build.sh
hdc -t "$TARGET" install -r build/harmony/ActaViva-signed.hap
hdc -t "$TARGET" shell aa start -a EntryAbility -b dev.actaviva.app
```

For a hardware check, use a quiet room with everyone's consent. Try the microphone and system audio separately first. Record a short phrase, pause, resume and finish. Check the saved audio, live preview and offline transcript. The platform can exclude protected streams from system capture.

# ActaViva for HarmonyOS PC

Experimental native build for ARM64 2-in-1 devices running HarmonyOS 7 (API 26). The window uses ArkUI. AudioKit records, MediaKit plays audio and the platform codecs decode imported files. The app runs its own signed copy of the Go recording library and SQLite with FTS5 in its sandbox. The two processes communicate over a private socket pair. The app needs no desktop host or browser. A loopback port opens only when you enable MCP in Settings.

## Recording and playback

- Use the arrow next to **Record** to select the microphone, system audio where supported, or both. The app remembers your choices. Enable **Live transcript** and start recording to open the meeting view. Click the sidebar timer to return after switching pages.
- Offline Core Speech Kit recognizes Mandarin on supported devices. When both inputs are selected, the app aligns and mixes them on the recording clock. The recording continues if recognition stops. Retry when recording resumes.
- Live speaker numbers are estimates based on short samples. Overlapping speech, similar voices and noise can cause mistakes. In **Voiceprints**, choose a single-speaker recording with the speaker’s consent. The app keeps features from the first 20 seconds locally for future matches.
- The mind map groups nearby turns on device. Click a point to locate the speaker’s words. Optional **AI** organization needs a separate confirmation for each recording. Only recent transcript text goes to the chosen loopback model. Make sure your local service does not forward it. An unavailable or changed model returns the map to local extraction.
- Keep the app open while recording. Pause, resume or stop in the recording controls. **Stop** saves audio, a time-linked map when available, and confirmed turns from an uninterrupted session. If transcription was interrupted, run recognition on the saved audio. If the app closed unexpectedly, choose **Recover recording** in the library.
- Click timestamps or saved map points to listen. Double-click a paragraph to edit, press Enter to split it and choose a speaker for each part. Undo from the recording menu. Export Markdown from the toolbar.
- Import WAV, M4A, MP3, AAC, MP4 or transcript JSON with `segments`. Media imports keep the first audio track as 16 kHz mono PCM, about 115 MB per hour. Keep the original for full fidelity. JSON imports ignore `source_file`.
- Search titles, transcripts and indexed notes. Organize recordings with folders, subfolders, categories and tags. Ask across recordings from the sidebar or open a single recording for notes, insights and answers with citations.

## Export your library before 1.0.0

Version 0.9.0 still uses `dev.actaviva.app`. Sign the HAP with the same identity as the existing installation and update in place. Version 1.0.0 will use a different app identifier, so HarmonyOS will give it a separate sandbox. Keep the old app until you have checked the restored library. The 0.9.0 interface only offers export.

Stop recording and recover any unfinished recordings. Choose **Settings → General → Export library** and save a new `.actaviva` file outside the sandbox. Allow roughly the size of the library at the destination, including about 115 MB per hour of audio. Keep the app open until it reports success. You can cancel and start again. Discard any partial file after an interruption. Export again if you change the library.

The file includes audio, transcripts, notes, tasks and completion status, insights, folders, tags, categories, vocabulary, edit history, avatars, voiceprint features and portable settings. **It is unencrypted.** Keep it private. API keys, the Agent key and model sharing approvals are excluded. You will need to enter keys and review recipients again.

Review the result before relying on the file. The export lists skipped items, including recording titles and dates where available. Missing, unreadable, invalid or linked attachments and unreadable history entries are skipped. The database transcript, notes and tasks stay with the recording. A recording without audio will be restored without playback. Recover missing files if possible and export again. Invalid input preferences or voice data can be skipped. If the settings file cannot be read, safe defaults are exported and the omission is reported.

A database read error, a change detected while copying a file, a destination write failure, insufficient space or cancellation stops the export. Address the reported problem and start another export. Discard interrupted files, even if they look complete.

## Settings and privacy

- **General** follows the system language and appearance by default. Set your name and aliases here.
- **Models** supports Ant Ling, Qwen, Zhipu, OpenAI, SiliconFlow, Groq, Mistral, ElevenLabs (Scribe v3 or v2) and custom OpenAI-compatible services for saved recordings without a transcript. If a confirmed service request fails or returns no text, the app can retry the whole file with offline Mandarin dictation. Turn off system fallback here to disable those retries.
- Add GPT, Gemini, Claude, DeepSeek or multiple custom text services. The picker also checks the default loopback addresses of Ollama, llama.cpp and LM Studio for available models. Select separate models for notes, questions and insights. Use the service menu to order backups. Automatic switching is off by default and never applies to the live map. No service is preconfigured. Review the recipient when you first save a service or change its endpoint, protocol or model. After confirmation, open **Data sharing** to see the details. Transcription services receive audio. Text services can read transcripts, notes and questions. Use HTTPS for remote services.
- **Vocabulary** manages corrections and automatic replacements. **Categories** manages recording types and tags.
- **Agent** grants read-only or management access for this session. Copy the standard MCP configuration to a trusted local client. Its model can see what the client reads. Only `127.0.0.1` is supported. Closing the app stops the server.
- **About** lists the website and GitHub separately. Click the version and short commit hash to copy the build number. Development builds carry an orange label. Read the [privacy policy](../docs/privacy.md) and licenses offline or check GitHub for the latest stable release. Automatic checks are opt-in on first use or in **Settings → About**. A red dot on **Settings** leads to the new HAP. Sign it with the original signing identity before installing over the existing app. HarmonyOS cannot install an unsigned update automatically.

This build keeps its own library in the app sandbox. It does not sync with a Mac. The macOS speech models, watched desktop folders, automatic Markdown export, launch at login, CLI and LAN MCP are unavailable.

## Build

Set `DEVECO_SDK_HOME` to the SDK root containing `default/openharmony/native`. Put the API 26 DevEco command-line tools (`ohpm`, `hvigorw` and `hdc`) on PATH. Use Go 1.27.3+, Bun 1.3+, Python 3 and unzip. Run from the repository root.

```sh
bun install --frozen-lockfile
harmony/build.sh
```

For a device build, export `ACTAVIVA_SIGNING` pointing to a private JSON file containing the DevEco `signingConfigs` array for `dev.actaviva.app`. Use a debug profile covering the target device. Keep certificates, passwords and that file outside the repository. The build only injects them into the staging project under `build/harmony-pc`. Without that variable the result is unsigned.

```sh
harmony/build.sh
hdc -t "$TARGET" install -r build/harmony-pc/ActaViva-signed.hap
hdc -t "$TARGET" shell aa start -a EntryAbility -b dev.actaviva.app
```

Local builds default to development mode. For an official release, use a clean checkout of the matching tag, a suitable signing profile and `ACTAVIVA_RELEASE_TAG=vX.Y.Z harmony/build.sh`. The build verifies the tag and selects release mode. `LLVM_OBJCOPY` can select a compatible local LLVM executable.

## Tests

Run the shared tests with both storage drivers.

```sh
CGO_ENABLED=0 go test ./...
go test -tags 'harmony sqlite_fts5 sqlite_omit_load_extension' ./cmd/harmony ./internal/core
```

The device test has a separate launcher and a disposable `ActaViva-test` library. It temporarily replaces the installed app. Close any recording before testing and restore the ordinary package afterward. Never distribute the test package.

1. Set `ACTAVIVA_TEST_PCM` to a synthetic Mandarin clip, 16 kHz mono signed 16-bit little-endian PCM. Say “今天讨论图书馆的开放时间。下周一上午九点，嘉慧负责发送通知。” Allow several seconds for speech after “图书馆”. Test builds use FFmpeg on the build host to make stereo fixtures. No test audio is checked in.
2. Run `bun harmony/tests/fixture.mjs` on the build host. The default HTTP replies are fixtures. Pass `--omlx` to send only the matching synthetic clip to an existing local `Qwen3-ASR-1.7B-8bit` service on port 8000. The optional `OMLX_API_KEY` stays on the host. Notes and answers are deterministic in both modes.
3. With `TARGET` set to the selected HDC device, run the following in another terminal with the same test clip and signing environment.

```sh
harmony/build.sh
hdc -t "$TARGET" rport tcp:31682 tcp:31683
hdc -t "$TARGET" install -r build/harmony-pc/ActaViva-test-signed.hap
hdc -t "$TARGET" shell aa start -a EntryAbility -b dev.actaviva.app
hdc -t "$TARGET" shell hilog -x | grep 'ActaViva TEST'
```

4. Check for `PASS live map, on-device AI route and saved evidence` and `PASS service failure to offline transcript`. The empty reply fixture must fail with fallback off and produce “图书馆” with fallback on. A successful service response must skip offline recognition. After `PASS recording through Markdown`, force-stop and reopen this test app. Check for `PASS restart and cleanup`. The test also covers input alignment, live partial results, switching back from the local test model to extraction, pause and resume with injected audio, muted playback and seeking, decoding and import, search, edits, citations, tasks and Markdown generation. It does not grant permissions, record the room, automate the file picker or evaluate the quality of a text model.
5. Stop the fixture server and remove only the forwarding rule created for this test. Restore the ordinary package.

```sh
hdc -t "$TARGET" fport rm tcp:31682 tcp:31683
unset ACTAVIVA_TEST_PCM
harmony/build.sh
hdc -t "$TARGET" install -r build/harmony-pc/ActaViva-signed.hap
hdc -t "$TARGET" shell aa start -a EntryAbility -b dev.actaviva.app
```

For a hardware check, use a quiet room with everyone's consent. Try the microphone and system audio separately first. Record a short phrase, pause, resume and finish. Check the saved audio, live preview and offline transcript. The platform can exclude protected streams from system capture.

# ActaViva for HarmonyOS PC

Experimental native build for ARM64 2-in-1 devices running HarmonyOS 7 (API 26). The window uses ArkUI. AudioKit records, MediaKit plays audio and the platform codecs decode imported files. The app runs its own signed copy of the Go recording library and SQLite with FTS5 in its sandbox. The two processes communicate over a private socket pair. There is no desktop host, browser or listening port.

## Use

- Select **Record**, choose the microphone and/or supported system audio, then **Start recording**. Allow the system prompts for the chosen inputs. Pause and resume control capture. Keep the app open during a recording. If interrupted, use **Recover recording** in the library.
- The live Mandarin transcript uses offline Core Speech Kit. With both inputs enabled the preview follows the microphone. **Finish** saves the mixed audio. Select **On device · Mandarin** for a full transcript of the saved file. A compatible offline engine must be present. The preview is never submitted to a service.
- If you confirm transcription through a configured service and it fails or returns no text, ActaViva retries the saved recording with offline Mandarin dictation. Turn this off under the transcription service in **Settings**. The switch only controls automatic retries.
- Import WAV, M4A, MP3, AAC, MP4 or transcript JSON with `segments`. Media imports store the first audio track as 16 kHz mono PCM, about 115 MB per hour. Keep the original for full fidelity. JSON imports ignore `source_file`.
- Click timestamps to listen. Double-click text to edit, use the recording menu to undo, and export Markdown from the toolbar. Search covers titles, transcripts and indexed notes. Folders support one level of subfolders.
- **Settings** follows the system appearance and language by default. It also accepts one OpenAI-compatible base URL and model for transcription, and another for notes and questions. Include the API prefix, usually `/v1`. No service is preconfigured. Review the destination before confirming. A transcription service receives the audio, while a text service can read transcripts, notes and questions. Use HTTPS. Keys are stored in the sandbox, never returned to the UI.

This version has its own library. It does not sync with a Mac. The macOS speech models, voiceprints, automatic speaker identification, multiple language-model routes, CLI and MCP are not included.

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

4. Check for `PASS service failure to offline transcript`. The empty reply fixture must fail with fallback off and produce “图书馆” with fallback on. A successful service response must skip offline recognition. After `PASS recording through Markdown`, force-stop and reopen this test app. Check for `PASS restart and cleanup`. The test also covers live partial results, pause and resume with injected audio, muted playback and seeking, decoding and import, search, edits, citations, tasks and Markdown generation. It does not grant permissions, record the room, automate the file picker or evaluate the quality of a text model.
5. Stop the fixture server and remove only the forwarding rule created for this test. Restore the ordinary package.

```sh
hdc -t "$TARGET" fport rm tcp:31682 tcp:31683
unset ACTAVIVA_TEST_PCM
harmony/build.sh
hdc -t "$TARGET" install -r build/harmony-pc/ActaViva-signed.hap
hdc -t "$TARGET" shell aa start -a EntryAbility -b dev.actaviva.app
```

For a hardware check, use a quiet room with everyone's consent. Try the microphone and system audio separately first. Record a short phrase, pause, resume and finish. Check the saved audio, live preview and offline transcript. The platform can exclude protected streams from system capture.

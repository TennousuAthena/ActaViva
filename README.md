<p align="center"><img src="resources/icon.png" width="80" alt=""></p>
<h1 align="center">ActaViva</h1>
<p align="center">A local-first recording library. Click a citation in your notes to replay the exact words.</p>
<p align="center">
  <a href="README.zh-CN.md">简体中文</a> · <a href="docs/cli.md">CLI &amp; MCP</a> · <a href="LICENSE">MIT</a>
</p>

![Meeting notes beside a timestamped transcript with speaker names](docs/images/recording.en.png)

Record a meeting on your Mac or import a recording. ActaViva turns it into a searchable transcript, decisions and to-dos. Ask a question across meetings and follow the answer back to the recording.

- Follow a **Live transcript** on your Mac with local oMLX, a downloaded built-in model or Apple’s offline speech recognition. The arrow next to **Record** toggles the preview. Stopping creates the full, timestamped transcript.
- Double-click to edit a paragraph. Press Return to split two speakers. Timestamps and citations follow your edits.
- Search by phrase, Chinese homophone or description. Organize recordings with folders, subfolders and tags.
- Export Markdown with links back to the audio. The interface, notes and answers support English, Simplified Chinese and Traditional Chinese.

## Install

[![Build](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml)

Sign in to GitHub, open the [latest successful build on main](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml?query=branch%3Amain+is%3Asuccess) and download your package under **Artifacts**. These builds are unsigned.

| Package | Platform | What works |
| --- | --- | --- |
| `ActaViva-macOS` | Apple silicon · DMG | Record both inputs on macOS 14.2+. Apple speech requires a supported offline language. Built-in Qwen and speaker recognition require macOS 15+. |
| `ActaViva-Windows` | x64 or ARM64 · installer | Experimental. Import media or transcripts. Offline transcription requires an installed Windows SAPI dictation recognizer and Windows PowerShell. |
| `ActaViva-Linux` | x64 or ARM64 · DEB, RPM or tar.gz | Experimental. Import media or transcripts. Requires GTK 4.14+ and WebKitGTK 6.0. Optional English recognition on Ubuntu uses `pocketsphinx` and `pocketsphinx-en-us`. |

An experimental [native HarmonyOS PC build](harmony/README.md) runs on ARM64 2-in-1 devices with HarmonyOS 7 (API 26). Build and sign it separately.

**Ubuntu** users need 24.04 LTS or later. The standard 22.04 repositories lack the required desktop libraries. With just the matching DEB in the directory, run `sudo apt install ./actaviva_*.deb` to include the GStreamer AAC playback plugins.

Install FFmpeg to import media on Windows or Linux, or for formats macOS can't decode. Importing transcript JSON alone needs no FFmpeg.

## First run and privacy

ActaViva follows your system appearance by default. Choose Light or Dark in **Settings → General → Appearance** to keep one appearance.

Open **Settings → Models** to choose where recordings and text go. The library stays on your computer.

- **Transcription** runs locally on supported Macs using an available oMLX speech model or the built-in Qwen3-ASR model, which downloads on first use. A remote transcription service receives the audio.
- **System transcription** is on by default. If the selected service fails or returns no text, ActaViva retries the whole file offline. It also works without a configured service. Check the spoken language and any required download or permission in **Settings → Models**. **Test** checks only the selected service.
- **Notes and Q&A** are optional. Choose GPT, Gemini, Claude, DeepSeek or a custom endpoint. You can assign separate models to notes, questions and insights. These services receive text, including transcripts and notes. Automatic fallback is off by default.
- **Agents** can read or manage the library through [MCP or the CLI](docs/cli.md). Set MCP permissions and copy the connection details in **Settings → Agent**. The agent's model can see what it reads.

## Build from source

Use Go 1.27.3+ and Bun 1.3+. macOS builds also require Xcode 26+ and the Metal toolchain (`xcodebuild -downloadComponent MetalToolchain`).

```sh
git clone https://github.com/TennousuAthena/ActaViva.git
cd ActaViva
bun install --frozen-lockfile
bun run build
```

The app builds into `build/`. For live reload, run `bun run dev`. See the [project layout](AGENTS.md#layout) and [design guide](DESIGN.md).

[MIT](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md). Recording, notes and vocabulary features draw on [Cicada](https://github.com/wquguru/cicada) (Apache-2.0). Avatars use Zoish’s Notionists artwork (CC0) via [DiceBear](https://www.dicebear.com).

<p align="center"><img src="resources/icon.png" width="96" alt=""></p>

<h1 align="center">ActaViva</h1>

<p align="center">Record, transcribe and recognize speakers on your own Mac, and get notes where every line cites its source.</p>

<p align="center">
  <a href="https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml"><img src="https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20Silicon-111" alt="macOS · Apple Silicon">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="License: MIT"></a>
</p>

<p align="center"><a href="README.md">简体中文</a> · English</p>

![A recording: notes on the left, the transcript by speaker on the right](docs/images/recording.en.png)

**ActaViva** is a local-first AI library for recordings. Record a meeting (the microphone and the sound of other apps together), or drop in recordings of meetings, classes, interviews and calls: it transcribes them on your Mac, tells the speakers apart, recognizes them by voiceprint, and writes notes in which every point cites the lines it came from. Find a recording again by its exact words, by words that sound alike, or by a vague description; ask questions across your recordings; and see the promises made in meetings as to-dos.

The interface is in English, Simplified Chinese and Traditional Chinese, following the system unless you choose one in the settings; notes and answers are written in the same language. The transcription models work best for Mandarin.

## Features

- **Recording**: the microphone and the system sound (the other side of a call) at once, with echo cancellation, so speakers can play out loud. Written as it records, so a crash or power loss keeps it; it stops by itself when the meeting app hangs up.
- **Editing the transcript**: double-click a paragraph and type. Where two people were taken for one, press Return between them: the app goes by the sound to say who speaks each part, or finds the change of voice itself for you to check. Times and citations follow, and every edit can be undone.
- **Transcription and speakers**: Qwen3-ASR, diarization and voiceprints all run inside the app, with nothing else to install; if you run oMLX, it transcribes with that. Renaming or merging a person changes the whole library.
- **Notes with sources**: summary, topics, decisions, to-dos and open questions, each pointing at the transcript; click one to play from that line.
- **Search**: exact words, same-sounding Chinese, or "the meeting last month about the server".
- **Ask**: about one recording or the whole library, with citations.
- **To-dos**: owners and due dates from every meeting, yours first.
- **Folders**: one for a project or a course, with one level of subfolders, filled by dragging; they work alongside types and tags.
- **For agents**: an MCP server, over stdio or HTTP, and a command line, so Claude Code, Codex and others can read transcripts and notes, file recordings and correct transcripts. You set what they may do; they can't delete a recording.
- **Privacy**: audio stays on your Mac by default; only text goes to the AI services you choose, one for everything or one each for notes, questions and insights. Before you use a service somewhere else, the app says what will be uploaded and who can read it.

<table>
  <tr>
    <td width="33%"><img src="docs/images/recording-live.png" alt="Recording: both levels, pause and stop"></td>
    <td width="33%"><img src="docs/images/ask.png" alt="Ask: answers with citations"></td>
    <td width="33%"><img src="docs/images/todos.png" alt="To-dos with owners, due dates and where they were said"></td>
  </tr>
  <tr>
    <td align="center">Recording</td>
    <td align="center">Ask</td>
    <td align="center">To-dos</td>
  </tr>
</table>

The recordings, people and conversations in the screenshots were made up for them.

## Platforms

| | macOS (Apple Silicon) | Windows, Linux |
|---|:---:|:---:|
| Library, notes, search, ask, to-dos | ✓ | experimental |
| Recording (microphone + system sound) | ✓ macOS 14.2 or later | — |
| Built-in transcription, speakers, voiceprints | ✓ macOS 15 or later | — |

CI builds all three platforms on every commit. Windows and Linux use a local or remote transcription service. Install FFmpeg to import or convert media. Importing existing transcripts works without FFmpeg.

**Linux desktops** require GTK 4.14 or later and WebKitGTK 6.0 (`libwebkitgtk-6.0-4`). Use **Ubuntu 24.04 LTS or later**. The default Ubuntu 22.04 LTS repositories lack the required desktop libraries, including for the tarball.

On Ubuntu, install the single package for your architecture with `sudo apt install ./actaviva_*.deb`. APT will install the GStreamer components for MP4 and AAC playback. For a tarball or an older package, run `sudo apt install gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav gstreamer1.0-pulseaudio` and reopen the app. Other distributions also need GStreamer with AAC support and an audio output plugin.

## Install

### Download

Open [the latest successful build in Actions](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml) and download from Artifacts at the bottom of the page (signed in to GitHub):

| Artifact | Contents |
|---|---|
| `ActaViva-macOS` | `.dmg` (Apple Silicon) |
| `ActaViva-Windows` | installers (x64, ARM64) |
| `ActaViva-Linux` | `.deb`, `.rpm`, `.tar.gz` (x64, ARM64) |

They are not signed. On macOS, the first time, right-click the app in Finder and choose Open, or click Open Anyway in System Settings › Privacy & Security; on Windows, choose Run anyway when SmartScreen asks.

### The first time

On Macs that support built-in transcription, there is nothing else to install. A short guide walks through a sample recording and ends at two choices:

1. **Transcription**: if [oMLX](https://github.com/jundot/omlx) runs here with a speech model, the app uses it. Otherwise the built-in one, after downloading its model:

   | Built-in model | Download | |
   |---|---|---|
   | Standard (Qwen3-ASR 0.6B) | 713 MB | the default, good for everyday use |
   | High accuracy (Qwen3-ASR 1.7B) | 2.2 GB | slightly fewer errors, more memory |

   The models that tell speakers apart and recognize them, about 50 MB, download when first needed. Models come from Hugging Face, or from the mirror hf-mirror.com when it can't be reached; the settings can fix either.
2. **The AI service that writes the notes**: GPT, Claude, Gemini or DeepSeek (with an API key), one running on your computer (oMLX, Ollama, llama.cpp, LM Studio, Claude Code), or any service with an OpenAI or Anthropic compatible API. You can set up several, give notes, questions and insights one each, and let the next take over when one is unavailable (off by default). Recording and transcribing work without one, and the missing notes are written once you pick it.

m4a, mp3, wav, aac, flac, aiff, mp4 and mov are decoded by macOS. Formats it can't read, such as mkv, webm and wma, need ffmpeg (`brew install ffmpeg`).

## Agents

ActaViva has an MCP server, reached in two ways with the same tools and permissions. Copy the configuration in Settings › Agent into your agent's MCP settings.

By a command (stdio), which the agent starts itself, whether the app is open or not:

```json
{
  "mcpServers": {
    "actaviva": {
      "command": "/Applications/ActaViva.app/Contents/MacOS/ActaViva",
      "args": ["mcp"]
    }
  }
}
```

Over the network (Streamable HTTP), while the app is open, with a key:

```json
{
  "mcpServers": {
    "actaviva": {
      "type": "http",
      "url": "http://127.0.0.1:17373/mcp",
      "headers": { "Authorization": "Bearer <key>" }
    }
  }
}
```

Only this computer reaches it until you choose Local network there. That is plain HTTP, so turn it on only in a network you trust. The port can be changed, and a new key shuts out the old one at once. It speaks MCP 2026-07-28 and the versions before it.

The tools, all named `actaviva_…`:

- Reading: `overview`, `list`, `search`, `find`, `get` (notes), `transcript` (numbered lines, in pages), `ask`, `todos`, `vocab`.
- Managing: `import`, `update` (title, type, tags, folder; many at once), `folder`, `edit_transcript`, `correct`, `rename_speaker`, `undo`, `set_todo`, `reprocess`, `add_word`.

The same page sets whether agents may read and manage (the default), only read, or do nothing; it takes effect at once. No tool deletes a recording. What an agent reads goes to the model it runs on. An edit needs the `rev` of the transcript it was read at, so nothing changed since is overwritten.

## Command line

The app's program is also its command line. On macOS, put it on the PATH:

```bash
printf '#!/bin/sh\nexec "/Applications/ActaViva.app/Contents/MacOS/ActaViva" "$@"\n' > ~/.local/bin/actaviva
chmod +x ~/.local/bin/actaviva
```

```bash
actaviva --version
actaviva list [--limit 30] | search <words> | find "<a vague description>"
actaviva show <id> [--transcript]
actaviva ask "<a question>" [--rec <id>]
actaviva todos [--all]
actaviva import recording.m4a [--kind meeting] [--speakers 3] [--folder <name>]
actaviva import-transcripts ~/Downloads/transcripts
actaviva reprocess <id> --from notes
actaviva process
actaviva call                              # list the MCP tools
actaviva call transcript '{"id": "<id>"}'  # call one from the shell
actaviva mcp                               # stdio MCP server
```

`import-transcripts` reads JSON files in a folder. Each transcript needs at least one entry with text in `segments`. Without `source_file`, the app imports the text and timestamps without decoding any audio.

With the desktop app closed, `actaviva process` scans the inbox and watched folders for files unchanged for at least 15 seconds, then processes the queue. Exit code `0` means success, `1` means a task failed during this run (including notes generation), and `2` means an invalid command or argument. Without a language model, the app skips notes.

Agents without MCP can read [`skills/actaviva/SKILL.md`](skills/actaviva/SKILL.md).

## Data and privacy

The library is in `~/Library/Application Support/ActaViva` (`ACTAVIVA_HOME` moves it): a SQLite database, `settings.json` (readable only by you), the recordings and the voiceprints' clips.

- Transcription runs on your Mac by default, in your oMLX or in the app: the audio stays there. Before a service in the cloud or on another computer gets it, the settings say who, and that they can read it.
- Notes and answers send only text (transcripts and notes), to the service you picked for them, which the settings explain in the same way. Another gets them only if you turn on Automatic fallback. Programs on your Mac that pass it on to the cloud, such as magpie and Claude Code, count as uploading.
- Each service's key is kept only in `settings.json` and sent only to the address it was saved with; the interface only ever shows it masked.
- Before remembering a new person's voice, the app asks you to confirm that they agreed.

## Build from source

Go 1.27+ and Bun 1.3+; on macOS, also Xcode and its Metal toolchain (`xcodebuild -downloadComponent MetalToolchain`). The first build fetches and compiles the speech engine, which takes a few minutes.

```bash
git clone https://github.com/TennousuAthena/ActaViva.git
cd ActaViva
bun install
bun run dev                                  # development, with live reload
bun run build                                # this platform: build/darwin-arm64/ActaViva.app and .dmg on macOS
bun run build -- -platform windows/amd64     # Windows and Linux build on any machine
CGO_ENABLED=0 go test ./... && bun run typecheck
```

Written with [MyGo](https://mygo.run): Go owns the library, the processing queue and the AI; the interface is a web page (Preact + htm, built with Vite) in the system's web view, calling Go through MyGo's generated, typed client. Three Swift modules record, read and write sound files, and run the speech models ([speech-swift](https://github.com/soniqo/speech-swift): MLX on the GPU, Core ML on the Neural Engine); there is no Python and no separate server. See [`AGENTS.md`](AGENTS.md) for the layout and rules, and [`DESIGN.md`](DESIGN.md) for the interface (in Chinese).

## Acknowledgements

- [Cicada](https://github.com/wquguru/cicada) (Apache-2.0): how it records (the process tap, the echo-cancelled microphone, writing as it records and keeping the tracks aligned, noticing meeting apps), and the ideas of its notes engine and word list, rewritten here.
- The product ideas of Get笔记 (now 得到大脑).
- [MyGo](https://mygo.run), [speech-swift](https://github.com/soniqo/speech-swift), [MLX](https://github.com/ml-explore/mlx-swift), [oMLX](https://github.com/jundot/omlx); the models are Qwen3-ASR, pyannote Community-1 (CC BY 4.0), WeSpeaker and Silero VAD.
- The Geist font (OFL-1.1), Reicon icons (MIT), LobeHub's `@lobehub/icons-static-svg` (MIT; each mark belongs to its company), DiceBear (MIT) with Zoish's Notionists (CC0 1.0), all bundled in the app.

## License

[MIT](LICENSE). The parts adapted from Cicada and the third-party components bundled in the app keep their own licenses; see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

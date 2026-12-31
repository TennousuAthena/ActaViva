<p align="center"><img src="resources/icon.png" width="80" alt=""></p>
<h1 align="center">ActaViva</h1>
<p align="center">Open-source, cross-platform audio notes. Transcribe on your device or bring your own API key.</p>
<p align="center">
  <a href="README.zh-CN.md">简体中文</a> · <a href="https://actaviva.kiwi.moe">Website</a> · <a href="docs/models.md">Models</a> · <a href="docs/cli.md">CLI &amp; MCP</a> · <a href="docs/privacy.md">Privacy</a>
</p>

![Notes and a timestamped transcript of the sample meeting](docs/images/recording.en.png)

ActaViva keeps your recordings, transcripts and notes on your device. Search across meetings, ask questions with citations, and collect decisions and to-dos. Organize recordings with folders and tags. Export Markdown with links back to the audio. The interface, notes and answers support English, Simplified Chinese and Traditional Chinese.

## Try it

1. Choose the silent sample meeting in the desktop guide or import audio, video or a [transcript](docs/cli.md#import-and-process). Click a timestamp to jump to that point. Double-click a paragraph to edit it and press Return to split speakers.
2. On Mac or HarmonyOS, enable **Live transcript** beside **Record**. Follow the speakers and the mind map side by side. Select a point to find the original words.
3. In **Settings → Models**, choose where to process your recordings. Live speech recognition runs locally. A cloud transcription service receives saved audio. An approved notes model can receive transcript text during a meeting on Mac. [See what each service receives](docs/models.md).

## Install

[![Build](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml)

Download the stable release for your device from the [website](https://actaviva.kiwi.moe/), or choose a package on [GitHub Releases](https://github.com/TennousuAthena/ActaViva/releases/latest). Verify the download against the accompanying `SHA256SUMS.txt`. The macOS build is not notarized by Apple and the Windows installers are unsigned.

| Package | Requirements | Recording and transcription |
| --- | --- | --- |
| macOS · DMG | Apple silicon, macOS 14.2+ | Record microphone and system audio. Built-in Qwen3-ASR and speaker recognition require macOS 15+. |
| Windows · MSI, Portable ZIP | x64 or ARM64 | Import files. Built-in TinyASR or Windows SAPI offline dictation. Requires WebView2 Runtime. |
| Linux · DEB, RPM, AppImage | x64 or ARM64, GTK 4.14+, WebKitGTK 6.0 | Import files. Built-in TinyASR or PocketSphinx for offline English dictation. |
| [HarmonyOS](harmony/README.md) | ARM64 2-in-1, HarmonyOS 7 (API 26) | Record or import files. Offline Mandarin dictation. Sign the unsigned HAP before installation. |

Windows, Linux and HarmonyOS support is experimental. Media import requires FFmpeg on Windows and Linux. On macOS it is optional for formats the system cannot read. Transcript JSON works without FFmpeg.

On Windows, the MSI installs for the current user by default and upgrades existing 0.8.4 per-user installations in place. For machine-wide silent deployment, run `msiexec /i ActaViva-0.9.1-windows-x64.msi ALLUSERS=1 /qn /norestart` (per-machine installation cannot remove legacy per-user EXE installs belonging to other user accounts). For the portable ZIP, extract the folder to a writable location and run `ActaViva.exe`; all data stays in the local `data` folder (identified by `ActaViva.portable`), API keys are encrypted with current-user Windows DPAPI (re-enter keys after moving to another PC; the original encrypted file is preserved), and Open at Login is disabled. Both Windows editions require the Microsoft Edge WebView2 Runtime.

On Ubuntu, use 24.04 LTS or later. The default 22.04 repositories lack the required libraries. In a directory with only the matching DEB, run `sudo apt install ./ActaViva-*-linux-*.deb` to install the AAC playback dependencies.

Use the DEB on Ubuntu 24.04. It provides the AppArmor permission WebKitGTK needs to sandbox its web process. An AppImage cannot install system policy, so on systems that restrict unprivileged user namespaces without allowing bubblewrap, AppImage and RPM may fail to open a window. The AppImage also relies on system GTK 4.14+, WebKitGTK 6.0 and GStreamer AAC plugins (`gstreamer1.0-libav` on Debian/Ubuntu, `gstreamer1-plugin-libav` on Fedora) for M4A playback. If FUSE (`libfuse2`) is not installed, run the AppImage with `--appimage-extract-and-run` (or `APPIMAGE_EXTRACT_AND_RUN=1`). You can invoke the CLI directly through the AppImage (for example, `./ActaViva-*.AppImage list`).

### Updates

**Upgrading the desktop app from 0.8.4 or earlier?** Download and install 0.9.1 manually. The desktop app identifier changed, so 0.9.1 has no in-app update package. When 0.8.4 detects the new version, it shows **View release**. Quit the old app before installing over it. Your recordings stay in place. On macOS, replace ActaViva.app in the same folder, review microphone, system audio and notification permissions, and check Open at Login.

**Installed 0.8.4 on Linux with `install.sh` (`~/.local`)?** Starting with 0.9.1, Linux ships DEB, RPM and AppImage instead of `tar.gz` and `install.sh`. Your recording library (`~/.config/ActaViva`) and window state (`~/.config/dev.actaviva.app`) are untouched. Quit the old app, remove the old user installation (`rm -rf ~/.local/actaviva.app ~/.local/bin/actaviva ~/.local/share/applications/actaviva.desktop ~/.local/share/mime/packages/actaviva.xml`), refresh desktop caches if installed (`update-desktop-database ~/.local/share/applications` and `update-mime-database ~/.local/share/mime`), then install the DEB/RPM or run the AppImage. If you had Open at Login enabled, review it in Settings after switching.

**HarmonyOS PC** keeps its original identifier in 0.9.1. Install with the same signing identity and choose **Settings → General → Export library**. Save the unencrypted `.actaviva` file somewhere private. It includes recordings, text and voiceprint features but excludes API keys and the Agent key. Version 1.0.0 will have a new identifier and cannot read the old sandbox. Export again after making changes and keep the old app until you verify the restored library. Version 0.9.1 only offers export.

When audio is missing or an attachment cannot be read, the export lists the affected recordings and dates. Transcripts, notes and tasks are preserved. A recording restored without audio cannot play. Review any skipped items and export again if you recover the files.

During setup or in **Settings → About**, choose whether to check GitHub for stable releases at startup and daily. Checks are off by default. If a red dot appears on **Settings**, click it to open **About**. On writable desktop installations, **Update now** downloads and verifies the signed update. Restart when convenient. You can also check manually. Use your package manager for system installations and sign the HAP before updating on HarmonyOS.

## Build from source

Use Go 1.27.3+ and Bun 1.3+. For macOS, install Xcode 26+ and run `xcodebuild -downloadComponent MetalToolchain`.

```sh
git clone https://github.com/TennousuAthena/ActaViva.git
cd ActaViva
bun install --frozen-lockfile
bun run build
```

Find the app in `build/`. See the [development guide](docs/development.md) for the source layout, tests and platform builds.

[MIT](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md) · Recording, notes and vocabulary draw on [Cicada](https://github.com/wquguru/cicada) (Apache-2.0). Avatars use Zoish’s Notionists artwork via [DiceBear](https://www.dicebear.com) (CC0).

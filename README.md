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

**Windows**

- **MSI installer**: Installs for the current user by default and upgrades existing 0.8.4 per-user EXE installations in place; does not support in-app updates.
- **Portable ZIP**: Extract to a writable folder and run `ActaViva.exe`. All data stays in the local `data` folder (identified by `ActaViva.portable`), Open at Login is disabled, and in-app updates are not supported. API keys are encrypted per PC and Windows user with DPAPI (re-enter them after moving to another PC; the original encrypted file is preserved). To update, quit the app, keep `data`, and replace the other files (or extract the new ZIP and move `data` into it).
- **Requirements and notes**: Both editions require the Microsoft Edge WebView2 Runtime. Installers are unsigned, so Windows SmartScreen may warn on first run. Windows ARM64 is packaged only and has not been runtime-tested.
- **Organization deployment and restricted PCs**: For machine-wide silent deployment, run `msiexec /i ActaViva-0.9.1-windows-x64.msi ALLUSERS=1 /qn /norestart`. If the current user already has an older EXE installation, the per-machine install is blocked—uninstall the old EXE in Windows **Settings → Apps** first, or upgrade in place with the default per-user MSI. Per-machine installs also cannot remove legacy per-user EXE installs belonging to other user accounts. On Windows Server or managed PCs where `DisableMSI` blocks non-admin installs, install the MSI as an administrator or use the portable ZIP.

**Linux**

- **DEB (preferred on Ubuntu 24.04+)**: Run `sudo apt install ./ActaViva-*-linux-*.deb` to install the AAC playback plugins and the AppArmor rule WebKitGTK’s sandbox needs (Ubuntu 22.04 repositories lack GTK 4.14 and WebKitGTK 6.0).
- **RPM (Fedora)**: Run `sudo dnf install ./ActaViva-*-linux-x64.rpm` (use the ARM64 filename on ARM64) to install with dependencies from default repositories.
- **AppImage**: Uses your system’s GTK 4.14+, WebKitGTK 6.0 and GStreamer AAC decoder (`gstreamer1.0-libav` on Debian/Ubuntu, `gstreamer1-plugin-libav` on Fedora) for M4A playback. Without FUSE, run with `--appimage-extract-and-run` (or `APPIMAGE_EXTRACT_AND_RUN=1`).
- **Testing coverage**: Tested in container and VM environments on Ubuntu 24.04 (including ARM64 DEB and AppImage), Debian 13 and Fedora 45 (x64); Linux ARM64 RPM has not been runtime-tested.

### Updates

**Upgrading the desktop app from 0.8.4 or earlier?** Finish recording, quit the app and back up your entire library first, then download and install 0.9.1 manually. The desktop app identifier changed, so 0.9.1 has no in-app update package. When 0.8.4 detects the new version, it shows **View release**. Your recordings stay in place. On macOS, replace ActaViva.app in the same folder, review microphone, system audio and notification permissions, and check Open at Login.

**Installed 0.8.4 on Linux with `install.sh` (`~/.local`)?** Starting with 0.9.1, Linux ships DEB, RPM and AppImage instead of `tar.gz` and `install.sh`. Your recording library (`~/.config/ActaViva`) and window state (`~/.config/dev.actaviva.app`) are untouched. Quit the old app, remove the old user installation (`rm -rf ~/.local/actaviva.app ~/.local/bin/actaviva ~/.local/share/applications/actaviva.desktop ~/.local/share/mime/packages/actaviva.xml`), refresh desktop caches if installed (`update-desktop-database ~/.local/share/applications` and `update-mime-database ~/.local/share/mime`), then install the DEB/RPM or run the AppImage. If you had Open at Login enabled, review it in Settings after switching.

**HarmonyOS PC** keeps its original identifier in 0.9.1. Install with the same signing identity and choose **Settings → General → Export library**. Save the unencrypted `.actaviva` file somewhere private. It includes recordings, text and voiceprint features but excludes API keys and the Agent key. Version 1.0.0 will have a new identifier and cannot read the old sandbox. Export again after making changes and keep the old app until you verify the restored library. Version 0.9.1 only offers export.

When audio is missing or an attachment cannot be read, the export lists the affected recordings and dates. Transcripts, notes and tasks are preserved. A recording restored without audio cannot play. Review any skipped items and export again if you recover the files.

During setup or in **Settings → About**, choose whether to check GitHub for stable releases at startup and daily. Checks are off by default. If a red dot appears on **Settings**, click it to open **About**. On writable desktop installations that support in-app updates, **Update now** downloads and verifies the signed update; restart when convenient. You can also check manually. Windows MSI and portable ZIP editions and Linux system packages do not support in-app updates (download and install manually or use your package manager), and sign the HAP before updating on HarmonyOS.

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

<p align="center"><img src="resources/icon.png" width="80" alt=""></p>
<h1 align="center">记得 · ActaViva</h1>
<p align="center">开源的跨平台录音整理工具。用端侧模型离线转写，或自带 API Key 接入云端。</p>
<p align="center">
  <a href="README.md">English</a> · <a href="https://actaviva.kiwi.moe">官网</a> · <a href="docs/models.zh-CN.md">模型设置</a> · <a href="docs/cli.zh-CN.md">命令行与 MCP</a> · <a href="docs/privacy.zh-CN.md">隐私政策</a>
</p>

![示例周会的纪要和带时间的原文](docs/images/recording.png)

「记得」把录音、原文和纪要保存在本机。你可以跨会议搜索、提问、核对出处，集中查看结论和待办。用文件夹和标签整理录音，导出带回听链接的 Markdown。界面、纪要和回答支持简体中文、繁体中文和英文。

## 快速体验

1. 在桌面版新手引导中选择导入无声示例周会，或导入音视频、[转写文件](docs/cli.zh-CN.md)。点时间跳转，双击段落改字，按回车拆分不同说话人的发言。
2. 在 Mac 或 HarmonyOS 上，点「录音」旁的箭头开启「实时转写」。录音时可同时查看发言和思维导图，点要点定位到原话。
3. 在「设置 → 模型」选择处理方式。实时语音识别在本机完成。云端转写会上传已保存的录音。Mac 上经你确认的纪要模型还会在录音时接收转写文字。[查看模型、下载大小和数据去向](docs/models.zh-CN.md)。

## 安装

[![构建](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml)

从[官网](https://actaviva.kiwi.moe/)下载适合当前设备的正式版，或在 [GitHub Releases](https://github.com/TennousuAthena/ActaViva/releases/latest) 选择安装包。可使用同一版本的 `SHA256SUMS.txt` 校验文件。macOS 版未经 Apple 公证，Windows 安装包未签名。

| 安装包 | 系统要求 | 录音与转写 |
| --- | --- | --- |
| macOS · DMG | Apple 芯片，macOS 14.2+ | 同时录制麦克风和系统音频。内置 Qwen3-ASR 和说话人识别需要 macOS 15+。 |
| Windows · MSI, 绿色版 ZIP | x64 或 ARM64 | 支持文件导入。内置 TinyASR 或 Windows SAPI 离线听写。需要 WebView2 运行时。 |
| Linux · DEB, RPM, AppImage | x64 或 ARM64，GTK 4.14+、WebKitGTK 6.0 | 支持文件导入。内置 TinyASR 或 PocketSphinx 英文离线听写。 |
| [HarmonyOS](harmony/README.md) | ARM64 二合一设备，HarmonyOS 7（API 26） | 支持录音、导入和普通话离线听写，HAP 未签名，安装前需自行签名。 |

Windows、Linux 和 HarmonyOS 版仍在实验阶段。Windows 和 Linux 导入音视频需要 FFmpeg，macOS 仅在系统无法解码时需要。单独导入 JSON 原文无需 FFmpeg。

**Windows**

- **MSI 安装包**：默认安装给当前用户，并原位接管 0.8.4 旧版 EXE；不支持应用内更新。
- **绿色版 ZIP**：解压到可写目录后直接运行 `ActaViva.exe`，所有数据保存在程序旁的 `data` 文件夹（通过 `ActaViva.portable` 识别），不提供「登录时打开」，不支持应用内更新。API Key 按当前电脑和用户用 Windows DPAPI 加密，换电脑后保留原加密文件并需重新填写。更新时先退出应用，保留 `data` 文件夹并替换其余文件（或解压新版后移入 `data`）。
- **要求与提示**：均需 Microsoft Edge WebView2 运行时；安装包未签名，首次运行可能出现 Windows SmartScreen 警告。Windows ARM64 仅打包，未实际运行过。
- **企业部署与受限电脑**：整机静默部署可运行 `msiexec /i ActaViva-0.9.1-windows-x64.msi ALLUSERS=1 /qn /norestart`。若当前用户已装旧版 EXE，整机安装会被拦下，请先在「系统设置 → 应用」中卸载旧版 EXE，或改用默认单用户 MSI 原位升级；整机安装也不会清理其他用户账号下的旧版 EXE。在 Windows Server 或启用了 `DisableMSI` 策略的公司电脑上，普通用户需由管理员安装 MSI 或改用绿色版。

**Linux**

- **DEB（Ubuntu 24.04+ 首选）**：运行 `sudo apt install ./ActaViva-*-linux-*.deb`，自动安装 AAC 播放插件和 WebKitGTK 沙箱所需的 AppArmor 规则（Ubuntu 22.04 源缺少 GTK 4.14 与 WebKitGTK 6.0）。
- **RPM（Fedora）**：运行 `sudo dnf install ./ActaViva-*-linux-x64.rpm`（ARM64 换成对应文件名），从默认软件源安装所需依赖。
- **AppImage**：需系统已有 GTK 4.14+、WebKitGTK 6.0 及 AAC 解码组件（Debian/Ubuntu：`gstreamer1.0-libav`；Fedora：`gstreamer1-plugin-libav`）。无 FUSE 时可加 `--appimage-extract-and-run`（或 `APPIMAGE_EXTRACT_AND_RUN=1`）运行。
- **测试范围**：已在容器和虚拟机测试环境中实测 Ubuntu 24.04（含 ARM64 的 DEB 和 AppImage）、Debian 13 与 Fedora 45（x64）；Linux ARM64 RPM 未实际运行过。

### 版本更新

**从桌面版 0.8.4 或更早版本升级时**，请先结束录音、退出应用并备份整个录音库，再手动下载安装 0.9.1。由于桌面应用标识变更，0.9.1 不提供应用内更新包。0.8.4 检测到新版后会显示「查看新版」。录音库位置不变。macOS 请在原位置替换 ActaViva.app，并检查麦克风、系统音频、通知权限和「登录时打开」。

**此前在 Linux 上用 `install.sh`（`~/.local`）装过 0.8.4？** 从 0.9.1 起，Linux 改为发布 DEB、RPM 和 AppImage，不再提供 `tar.gz` 与 `install.sh`。你的录音库（`~/.config/ActaViva`）和窗口状态（`~/.config/dev.actaviva.app`）不会受影响。请先退出旧版，删除旧的用户目录安装（`rm -rf ~/.local/actaviva.app ~/.local/bin/actaviva ~/.local/share/applications/actaviva.desktop ~/.local/share/mime/packages/actaviva.xml`），如有工具可刷新桌面索引（`update-desktop-database ~/.local/share/applications`、`update-mime-database ~/.local/share/mime`），再改用 DEB、RPM 或 AppImage。此前开过「登录时打开」的用户请在切换后到设置里重新确认。

**鸿蒙电脑版** 0.9.1 仍用原包名。请用原签名覆盖安装，在「设置 → 通用 → 导出录音库」中保存一份 `.actaviva` 文件。文件未加密，包含录音、文字和声纹特征，不含 API Key 和 Agent 密钥，请妥善保管。1.0.0 将更换包名，无法直接读取旧应用的录音库。录音库有变化时请再次导出。0.9.1 仅提供导出，确认新版已完整恢复后再卸载旧应用。

如果音频缺失或附件无法读取，导出结果会列出受影响的录音和日期。原文、纪要和待办仍会保留，缺少音频的录音恢复后无法播放。请核对跳过的项目，尽可能找回原文件后重新导出。

在新手引导或「设置 → 关于」里可开启自动检查。默认关闭，开启后会在启动时和之后每天向 GitHub 查询正式版。看到「设置」的红点，点按即可直达「关于」。支持应用内更新的桌面版可以点「立即更新」，应用会下载并验证签名，重启后生效。也可以随时手动检查。Windows MSI 与绿色版、Linux 系统软件包不提供应用内更新（请手动下载安装或通过包管理器更新），HarmonyOS 的 HAP 需用原签名签署后安装。

## 从源码构建

需要 Go 1.27.3+ 和 Bun 1.3+。构建 macOS 版还需要 Xcode 26+，并运行 `xcodebuild -downloadComponent MetalToolchain` 安装 Metal 工具链。

```sh
git clone https://github.com/TennousuAthena/ActaViva.git
cd ActaViva
bun install --frozen-lockfile
bun run build
```

构建产物位于 `build/`。项目结构、测试和各平台的构建方法见[开发指南](docs/development.md)。

[MIT 许可](LICENSE) · [第三方声明](THIRD_PARTY_NOTICES.md) · 录音、纪要和词表参考了 [Cicada（知了）](https://github.com/wquguru/cicada)（Apache-2.0）。头像由 [DiceBear](https://www.dicebear.com) 生成，采用 Zoish 的 Notionists 插画（CC0）。

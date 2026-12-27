<p align="center"><img src="resources/icon.png" width="80" alt=""></p>
<h1 align="center">ActaViva</h1>
<p align="center">保存在本机的录音纪要库。点击纪要中的引用，就能回听当时的原话。</p>
<p align="center">
  <a href="README.md">English</a> · <a href="docs/cli.zh-CN.md">命令行与 MCP</a> · <a href="LICENSE">MIT</a>
</p>

![左侧是会议纪要，右侧是带时间和说话人的原文](docs/images/recording.png)

在 Mac 上录制会议，或导入已有录音。ActaViva 将录音转成可搜索的原文，整理出结论和待办。也可以向整个录音库提问，从回答里的引用回听相关片段。

- Mac 可用本机 oMLX、已下载的内置模型或系统离线识别显示实时原文。点「录音」旁的箭头可关闭「实时转写」。停止后会生成带时间戳的完整原文。
- 双击段落修改原文。两个人的话被合在一起时，按回车拆分。时间和引用随编辑同步更新。
- 按原话、同音字或一段描述查找录音，用文件夹、子文件夹和标签归类。
- 导出 Markdown，文中的链接可直接打开对应的录音片段。界面、纪要和回答支持简体中文、繁体中文和英文。

## 安装

[![构建](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml/badge.svg?branch=main)](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml)

登录 GitHub，打开 [main 分支最近一次成功的构建](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml?query=branch%3Amain+is%3Asuccess)，在 **Artifacts** 下下载对应的安装包。构建产物未经正式签名。

| 安装包 | 平台 | 功能与要求 |
| --- | --- | --- |
| `ActaViva-macOS` | Apple 芯片 · DMG | macOS 14.2 起可双轨录音。系统转写需要对应的离线语音包。macOS 15 起支持内置 Qwen 和说话人识别。 |
| `ActaViva-Windows` | x64 或 ARM64 · 安装程序 | 实验版。可导入音视频和原文。离线转写需安装对应语言的 Windows SAPI 听写引擎，并可用 Windows PowerShell。 |
| `ActaViva-Linux` | x64 或 ARM64 · DEB、RPM 或 tar.gz | 实验版。可导入音视频和原文，需要 GTK 4.14+ 和 WebKitGTK 6.0。Ubuntu 可选装 `pocketsphinx` 和 `pocketsphinx-en-us`，仅支持英文离线转写。 |

[原生鸿蒙 PC 实验版](harmony/README.md) 适用于 HarmonyOS 7（API 26）的 ARM64 二合一设备，需单独构建和签名。

**Ubuntu** 请使用 24.04 LTS 或更高版本。22.04 的默认软件源缺少桌面运行库。在仅含对应架构 DEB 包的目录里运行 `sudo apt install ./actaviva_*.deb`，会一并安装播放 AAC 所需的 GStreamer 插件。

Windows 和 Linux 导入音视频需要 FFmpeg。macOS 仅在系统无法解码时需要。单独导入 JSON 原文无需 FFmpeg。

## 首次使用与隐私

外观默认跟随系统。要固定使用浅色或深色，可在「设置 → 通用 → 外观」中选择。

录音库保存在本机。在「设置 → 模型」中选择处理音频和文字的服务。

- **转写**　在支持本机转写的 Mac 上，优先使用已运行的 oMLX 语音模型，也可用内置的 Qwen3-ASR，首次使用时下载模型。选择远程转写服务会向该服务上传音频。
- **系统转写**　默认开启。主服务失败或未返回文字时，在本机离线重试整段录音。未配置主服务时也可使用。在「设置 → 模型」中查看录音语言、所需语音包和权限。「测试」只检查所选服务。
- **纪要与问答**　按需配置 GPT、Gemini、Claude、DeepSeek 或自定义服务。纪要、问答和洞察可以分别指定模型。服务方会收到原文、纪要等文字，默认关闭自动切换。
- **Agent**　可通过 [MCP 或命令行](docs/cli.zh-CN.md) 查阅和管理录音库。在「设置 → Agent」中设置 MCP 权限并复制连接配置。Agent 使用的模型可以读取所查阅的内容。

## 从源码构建

需要 Go 1.27.3 及以上版本和 Bun 1.3 及以上版本。构建 macOS 版还需要 Xcode 26 及以上版本和 Metal 工具链（`xcodebuild -downloadComponent MetalToolchain`）。

```sh
git clone https://github.com/TennousuAthena/ActaViva.git
cd ActaViva
bun install --frozen-lockfile
bun run build
```

构建产物位于 `build/`。开发时运行 `bun run dev` 启用热更新。另见[项目结构](AGENTS.md#layout)和[界面设计规范](DESIGN.md)。

[MIT 许可](LICENSE) · [第三方声明](THIRD_PARTY_NOTICES.md)。录音、纪要和词表参考了 [Cicada（知了）](https://github.com/wquguru/cicada)（Apache-2.0）。头像由 [DiceBear](https://www.dicebear.com) 生成，插画采用 Zoish 设计的 Notionists（CC0）。

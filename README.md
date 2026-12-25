<p align="center"><img src="resources/icon.png" width="96" alt=""></p>

<h1 align="center">记得 · ActaViva</h1>

<p align="center">在自己的 Mac 上录音、转写、认人，写出每条都有出处的纪要。</p>

<p align="center">
  <a href="https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml"><img src="https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20Silicon-111" alt="macOS · Apple Silicon">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="License: MIT"></a>
</p>

<p align="center">简体中文 · <a href="README.en.md">English</a></p>

![录音页：左边是纪要，右边是按说话人分好的原文](docs/images/recording.png)

**记得**（英文名 ActaViva）是一个本机优先的 AI 录音纪要库。直接录会议（麦克风和电脑里放出的声音一起录），或者把会议、课堂、访谈、通话的录音拖进窗口，它在你的 Mac 上转写、区分说话人、按声纹认人，再写出每条都标了出处的纪要。之后可以按原话、同音字或者一句模糊的描述把录音找回来，问它问题，把会上答应的事汇总成待办。

## 功能

- **录音**：同时录麦克风和电脑声音（会议软件里别人说的话）。麦克风开了回声消除，用扬声器外放也不会把对方录两遍；边录边存，应用崩溃或者断电也不丢；会议软件挂断后自己停。
- **转写和认人**：转写（Qwen3-ASR）、区分说话人、按声纹认人都在应用里跑，装好就能用；本机开着 oMLX 就直接用它转写。改名、合并一次改遍整个录音库。
- **有出处的纪要**：摘要、议题、结论、待办、待定问题，每条都标着原文的位置，点一下就从那句话播放。
- **找得回来**：按原话、同音字（「家辉」也能找到「嘉慧」），或者「上个月和嘉慧讨论服务器的那次」。
- **问问**：问一条录音或者整个录音库，回答带引用；还能发芽、点评、拷问、润色。
- **待办**：会上的承诺、负责人和截止日子汇总在一处，默认只看你自己的。
- **给 agent 用**：命令行和 MCP 服务，Claude Code 这类 agent 能直接查你的录音库。
- **隐私**：音频默认不离开这台 Mac；写纪要只把文字发给你选的那一家 AI 服务。

<table>
  <tr>
    <td width="33%"><img src="docs/images/recording-live.png" alt="录音中：两路音量、暂停、停止"></td>
    <td width="33%"><img src="docs/images/ask.png" alt="问问：回答带引用"></td>
    <td width="33%"><img src="docs/images/todos.png" alt="待办：负责人、截止日子和原话位置"></td>
  </tr>
  <tr>
    <td align="center">录音中</td>
    <td align="center">问问</td>
    <td align="center">待办</td>
  </tr>
</table>

截图里的录音、人名和对话都是为截图编的。

<details>
<summary><b>全部功能</b></summary>

| | |
|---|---|
| 录音 | 录音库右上角「录音」（或 ⌘R）：同时录麦克风和电脑里放出的声音，也可以只录一路、选用哪个麦克风。录音时侧栏和菜单栏有计时，录音库顶上是两路音量条、暂停和停止；停下后两路合成一个文件，自动转写、写纪要。会议软件挂断、又 30 秒没声音，或者 10 分钟没人说话，就倒数停下。应用崩溃或者关机，下次打开时那段录音会自动存进库 |
| 导入 | 拖进窗口、⌘O 选文件、访达里「打开方式 › 记得」、拖到 Dock 图标，或放进收件箱文件夹；设置里可以再加自动导入的文件夹 |
| 录音页 | 左边纪要（摘要、议题、要点、鱼骨图、结论、待办、待定问题/复习题、术语），右边按说话人分段、带头像的原文，底部播放条标出各议题、显示正在说话的人；点任何时间就从那句话播放，播放时原文跟着高亮；「导出」里能直接复制纪要（Markdown） |
| 改正 | 点说话人先听一句 TA 的声音，再起名、合并、记住声音或再加一段声音；认错了点「不是 TA」，以后也不会再这样认；在原文里选中错字整条录音一起改，可撤销，顺手记进词表以后新录音会自己改 |
| AI | 问这条录音、问整个库、按描述找录音；发芽、点评、拷问、润色 |
| 待办 | 全部录音里的承诺和分工。默认只看你自己的（侧栏的数字也只数你的），可以换成所有人或某个人；截止写成具体日子，会上的原话在悬停里；AI 抽错的右键标成「不是待办」 |
| 声纹 | 每个人的声纹、头像和 TA 出现过的录音。从录音里选一个说话人或者用一段音频新增声纹；合并、改名、删除（可以撤销）；名字相近或声音很像的会提示「可能是同一个人」；「在旧录音里认人」用现在的声纹把旧录音重认一遍。第一次记住一个人的声音前会弹窗确认，提醒先征得对方同意 |
| 头像 | 插画（Notion 式，「我」默认用它）、简笔、首字、照片四种，底色和五官可以逐项换。播放录音时，说话的人的头像跟着声音动嘴 |
| 词表 | 一个正确写法加几个常听错的写法，写纪要时交给模型，新录音的原文先按词表改一遍；改错字时自动记下；支持粘贴导入、在所有录音里一次改正 |
| 类型和标签 | 内置会议、课堂、速记、通话、访谈、视频/播客、其他，每个类型一个图标一种颜色，可以新增（选按哪种写纪要，再写一句要求）、改名、排序；录音还能打标签，列表按类型、标签、人筛选 |
| 模型 | 转写和大模型都能换。本机：oMLX、内置、whisper.cpp（转写），magpie、oMLX、Ollama、llama.cpp、LM Studio、Claude Code（大模型）；云端：OpenAI、Groq、硅基流动、Mistral（转写），OpenAI、Claude、Gemini、DeepSeek、通义千问、豆包、智谱、Kimi、MiniMax、硅基流动、腾讯混元、OpenRouter、Groq、xAI、Mistral（大模型）；也能填自定义的 OpenAI 兼容地址。打开设置就扫描本机在运行的服务 |
| 新手引导 | 新录音库里有一条示例录音，声音由你的 Mac 当场念出来；几步看完录音页、待办和录音，再选好转写和大模型。「帮助 › 新手引导」能再看 |
| 系统 | 写完纪要发通知；Dock 图标上显示处理中的数量；关掉窗口后队列在后台继续；可以设成登录时打开 |
| 链接 | `actaviva://r/<id>?t=<秒>` 打开某条录音的某一秒；导出的 Markdown 里就是这种链接，在 Obsidian 里点就能听 |
| 快捷键 | ⌘1–4 切换页面，⌘K 搜索，⌘, 设置，空格播放/暂停，⌥←/→ 前后 15 秒 |

</details>

## 平台

| | macOS（Apple Silicon） | Windows、Linux |
|---|:---:|:---:|
| 录音库、纪要、搜索、问答、待办 | ✓ | 实验性 |
| 录音（麦克风 + 电脑声音） | ✓ macOS 14.2 起 | — |
| 内置转写、区分说话人、认人 | ✓ macOS 15 起 | — |

每次提交都会在 CI 里构建三个平台的安装包。Windows 和 Linux 版能装、能打开，但要用云端服务转写，还要自己装 ffmpeg。

## 安装

### 下载

打开 [Actions 里最近一次成功的构建](https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml)，在页面底部的 Artifacts 里下载（需要登录 GitHub）：

| 下载 | 内容 |
|---|---|
| `ActaViva-macOS` | `.dmg`（Apple Silicon） |
| `ActaViva-Windows` | 安装程序（x64、ARM64） |
| `ActaViva-Linux` | `.deb`、`.rpm`、`.tar.gz`（x64、ARM64） |

这些安装包没有签名。macOS 第一次打开时在访达里右键 ›「打开」，或者到「系统设置 › 隐私与安全性」里点「仍要打开」；Windows 的 SmartScreen 提示时选「仍要运行」。

### 第一次打开

不用另装别的东西。新手引导会带你看一条示例录音，最后选好这两样：

1. **转写**：本机开着 [oMLX](https://github.com/jundot/omlx) 并且有语音模型，就直接用它。没有就用内置的，点一下下载模型：

   | 内置模型 | 下载大小 | |
   |---|---|---|
   | 标准（Qwen3-ASR 0.6B） | 713 MB | 默认，够日常用 |
   | 更准（Qwen3-ASR 1.7B） | 2.2 GB | 错字略少，占更多内存 |

   区分说话人和认人的模型共约 50 MB，第一次用到时自动下载。模型从 Hugging Face 下载，连不上时自动换国内镜像 hf-mirror.com，也可以在设置里固定用哪个。
2. **写纪要的大模型**：本机的（oMLX、Ollama、llama.cpp、LM Studio、Claude Code）或者云端的（OpenAI、Claude、DeepSeek……，填上 API Key）。没选也能录音和转写，选好后会自动补写纪要。

m4a、mp3、wav、aac、flac、aiff、mp4、mov 由系统解码，直接能导入。mkv、webm、wma 这类系统读不了的格式要先装 ffmpeg（`brew install ffmpeg`）。

## 使用

- **录音**：右上角「录音」或 ⌘R；旁边的小箭头选只录一路、换麦克风。第一次录音时系统会问麦克风权限（有的系统版本还会再问「录制系统音频」）。
- **导入**：把录音或视频拖进窗口。
- **查看和改正**：录音页左边是纪要，右边是原文；点说话人起名，点错字改正。
- **找和问**：⌘K 搜索；「问问」里问整个录音库。

### 命令行和 MCP

同一个程序带子命令时就是命令行。在 macOS 上把它放进 PATH：

```bash
printf '#!/bin/sh\nexec "/Applications/记得.app/Contents/MacOS/记得" "$@"\n' > ~/.local/bin/actaviva
chmod +x ~/.local/bin/actaviva
```

```bash
actaviva list | search 关键词 | find "上个月和嘉慧讨论服务器的那次"
actaviva show <id> [--transcript]
actaviva ask "周会上上线时间最后怎么定的？" [--rec <id>]
actaviva todos [--all]
actaviva import 录音.m4a [--kind meeting] [--speakers 3]
actaviva import-transcripts ~/Downloads/transcripts
actaviva reprocess <id> --from notes|transcribe
actaviva mcp                               # stdio MCP 服务
claude mcp add actaviva -- actaviva mcp    # 接进 Claude Code
```

MCP 工具：`actaviva_search`、`actaviva_find`、`actaviva_list`、`actaviva_get`、`actaviva_ask`、`actaviva_todos`、`actaviva_import`。不用 MCP 的 agent 读 [`skills/actaviva/SKILL.md`](skills/actaviva/SKILL.md)。

## 数据和隐私

```
~/Library/Application Support/ActaViva/   （ACTAVIVA_HOME 可以改位置）
  actaviva.db        录音、原文、纪要、待办、词表、洞察（SQLite）
  settings.json      设置和各家的 key（只有你能读，0600）
  recordings/<id>/   audio.m4a、转写、说话人分离的结果
  voices/<声纹>/      组成声纹的每一段声音
  inbox/             放进来的录音会自动导入
~/Library/Logs/记得/actaviva.log
```

- 转写默认在本机（你的 oMLX，或者应用内置的），音频不离开这台 Mac；换成云端服务时设置页会写明「上传音频」。
- 写纪要和问答只把转写出来的文字发给你在设置里选的那一家。
- 每家的 key 只存在 `settings.json`，只发给对应的那一家；页面上只显示遮住的样子。
- 播放器的音频由一个只监听 127.0.0.1、路径里带随机口令的小服务器提供。

## 处理流程

```
录音/视频 ─ 准备音频（AVFoundation）─ 转写（Qwen3-ASR）─ 区分说话人（Core ML）
          ─ 认人（声纹库）─ 整理原文、按词表改正 ─ 写纪要（大模型）─ 建索引、同步待办
```

- 纪要是 JSON，每条带 `ev`（原文行号）和 `t`（秒）；没有出处的话不写。长录音分段并行整理再合并。
- 录音（`modules/recorder`，Swift 写的 MyGo 原生模块）：电脑声音用排除了记得自己的全局进程 tap，经一个私有聚合设备读出；麦克风走系统的语音处理单元做回声消除。两路各写成边录边存的 AAC，一路落后了就补静音，始终对齐；停下后合成一个文件。
- 语音引擎（`modules/speech`）：用 [speech-swift](https://github.com/soniqo/speech-swift) 在应用进程里跑模型，转写用 MLX（GPU），区分说话人和声纹用 Core ML（神经网络引擎）。没有 Python，也不用另开服务。
- 在一台 Mac mini（M6）上：内置转写 1 小时的录音约 3 分钟，区分说话人约 4 分钟；52 分钟的组会写纪要约 60 秒，一次问答约 5 秒。

## 从源码构建

需要 Go 1.27+、Bun 1.3+；在 macOS 上还需要 Xcode 和它的 Metal 工具链（`xcodebuild -downloadComponent MetalToolchain`）。第一次构建要下载并编译语音引擎，约几分钟。

```bash
git clone https://github.com/TennousuAthena/ActaViva.git
cd ActaViva
bun install
bun run dev                                  # 开发：改 Go 自动重建重启，改前端即时刷新
bun run build                                # 本机平台，macOS 上是 build/darwin-arm64/记得.app 和 .dmg
bun run build -- -platform windows/amd64     # 交叉构建 Windows、Linux 不需要那个平台的机器
CGO_ENABLED=0 go test ./... && bun run typecheck
```

用 [MyGo](https://mygo.run/zh) 写成：Go 负责录音库、处理队列和 AI，界面是系统 webview 里的网页（Preact + htm，Vite 构建），两边通过 MyGo 生成的类型安全接口通信。这台 Mac 有 Apple Development 证书时用它签名，系统权限在重新构建后保持；没有就是 ad hoc 签名。

```
main.go  desktop.go  service*.go  cli.go   应用、窗口和菜单、给页面的服务、命令行和 MCP
record.go                                  录音：状态、菜单栏的计时、会议结束自己停
modules/recorder/  media/  speech/         原生模块（Swift）：录音、读写音频文件、语音引擎
internal/core/                             录音库、队列、纪要引擎、声纹、词表、搜索、AI、导出
src/  index.html                           界面；src/mygo.ts 是生成的
DESIGN.md  AGENTS.md                       界面设计规范；给 agent 看的结构和规则
```

## 致谢

- [Cicada（知了）](https://github.com/wquguru/cicada)（Apache-2.0）：录音的做法（进程 tap、回声消除的麦克风、边录边存和对齐、识别会议软件）和纪要引擎、词表的思路，代码照着它的思路重写。
- 得到大脑（原 Get笔记）的产品思路：好记、好找、好用。
- [MyGo](https://mygo.run/zh)、[speech-swift](https://github.com/soniqo/speech-swift)、[MLX](https://github.com/ml-explore/mlx-swift)、[oMLX](https://github.com/jundot/omlx)；模型来自 Qwen3-ASR、pyannote Community-1（CC BY 4.0）、WeSpeaker 和 Silero VAD。
- 界面用 Geist 字体（OFL-1.1）和 Reicon 图标（MIT）；模型服务的标志来自 LobeHub 的 `@lobehub/icons-static-svg`（MIT，各标志归各公司所有）；头像由 DiceBear（MIT）在本机画，插画用 Zoish 设计的 Notionists（CC0 1.0）。都打包进应用，不走网络。

## 还没做的

- 边录边转写（实时字幕、边听边写纪要）：现在录完才转写。
- 两路录音合成一个文件后才区分说话人；以后可以用「麦克风那一路就是我」帮着认人。
- 「一句话找回来」靠大模型读全库目录；录音多到几千条时再加向量检索。
- 腾讯会议、飞书妙记导出的文字稿还不能直接导入。

## 许可

[MIT](LICENSE)。参照 Cicada 改写的部分和打包进应用的第三方组件，各自的许可见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

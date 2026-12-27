<p align="center"><img src="resources/icon.png" width="96" alt=""></p>

<h1 align="center">ActaViva</h1>

<p align="center">在自己的 Mac 上录音、转写、认人，写出每条都有出处的纪要。</p>

<p align="center">
  <a href="https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml"><img src="https://github.com/TennousuAthena/ActaViva/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <img src="https://img.shields.io/badge/macOS-Apple%20Silicon-111" alt="macOS · Apple Silicon">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="License: MIT"></a>
</p>

<p align="center">简体中文 · <a href="README.en.md">English</a></p>

![录音页：左边是纪要，右边是按说话人分好的原文](docs/images/recording.png)

**ActaViva** 是一个本机优先的 AI 录音纪要库。直接录会议（麦克风和系统音频一起录），或者把会议、课堂、访谈、通话的录音拖进窗口，它在你的 Mac 上转写、区分说话人、按声纹认人，再写出每条都标了出处的纪要。之后可以按原话、同音字或者一句模糊的描述把录音找回来，问它问题，把会上答应的事汇总成待办。

## 功能

- **录音**：同时录麦克风和系统音频（会议软件里其他人的发言）。麦克风开了回声消除，用扬声器外放也不会把对方录两遍；边录边存，应用崩溃或者断电也不丢；会议软件挂断后自己停。
- **修改原文**：双击任意一段直接改。两个人的话识别成了一个人的，在换人处按回车切开，应用按声音认出每一段是谁说的；也可以让它自己找换人的地方，看过再保存。时间、纪要的出处都跟着走，随时能撤销。
- **转写和认人**：转写（Qwen3-ASR）、区分说话人、按声纹认人都在应用里跑，装好就能用；本机开着 oMLX 就直接用它转写。改名、合并一次改遍整个录音库。
- **有出处的纪要**：摘要、议题、结论、待办、待定问题，每条都标着原文的位置，点一下就从那句话播放。
- **找得回来**：按原话、同音字（「家辉」也能找到「嘉慧」），或者「上个月和嘉慧讨论服务器的那次」。
- **问答**：就一条录音或整个录音库提问，回答带引用；还能发芽、点评、拷问、润色。
- **待办**：会上的承诺、负责人和截止日子汇总在一处，默认只看你自己的。
- **文件夹**：一个项目、一门课一个文件夹，里面还能再分一级；拖过去就归好，和类型、标签一起用。
- **给 Agent 用**：MCP 服务（命令行和网络两种接法）和命令行，Claude Code、Codex 这类 Agent 能查阅原文和纪要，也能整理录音、修改原文；权限在设置里定，Agent 不能删除录音。
- **隐私**：音频默认不离开这台 Mac；写纪要和问答只把文字发给你选的 AI 服务，可以配多个、各管一样。换成别处的服务前，会先说清楚哪些内容会上传、谁能读到。
- **三种语言**：简体中文、繁體中文、English，默认跟随系统。

<table>
  <tr>
    <td width="33%"><img src="docs/images/recording-live.png" alt="录音中：两路音量、暂停、停止"></td>
    <td width="33%"><img src="docs/images/ask.png" alt="问答：回答带引用"></td>
    <td width="33%"><img src="docs/images/todos.png" alt="待办：负责人、截止日子和原话位置"></td>
  </tr>
  <tr>
    <td align="center">录音中</td>
    <td align="center">问答</td>
    <td align="center">待办</td>
  </tr>
</table>

截图里的录音、人名和对话都是为截图编的。

<details>
<summary><b>全部功能</b></summary>

| | |
|---|---|
| 录音 | 录音库右上角「录音」（或 ⌘R）：同时录麦克风和系统音频，也可以只录一路、选用哪个麦克风。录音时侧栏和菜单栏有计时，录音库顶上是两路音量条、暂停和停止；停下后两路合成一个文件，自动转写、写纪要。会议软件挂断、又 30 秒没声音，或者 10 分钟无人发言，就倒数停下。应用崩溃或者关机，下次打开时那段录音会自动存进库 |
| 导入 | 拖进窗口、⌘O 选文件、访达里「打开方式 › ActaViva」、拖到 Dock 图标，或放进收件箱文件夹；设置里可以再加自动导入的文件夹 |
| 录音页 | 左边纪要（摘要、议题、要点、鱼骨图、结论、待办、待定问题/复习题、术语），右边按说话人分段、带头像的原文，底部播放条标出各议题、显示正在说话的人；点任何时间就从那句话播放，播放时原文跟着高亮；「导出」里能直接复制纪要（Markdown） |
| 改正 | 点按说话人可以试听，再命名、合并、录入声纹或添加声音样本；识别错了点「识别有误」，以后不再这样识别；在原文中选中文字可以更正整条录音，可撤销，加入词表后新录音自动更正 |
| 修改原文 | 双击一段就地编辑，⌘回车保存；回车从光标处切开，段首退格并回上一段，每段单独选说话人，切开后按声音自动填上最像的人；「按声音拆分」自动找换人的地方，确认后才保存。点段首的名字换这一段的说话人。原文改过后可以重新生成纪要 |
| 文件夹 | 侧栏的「文件夹」，最多两级（文件夹里再建子文件夹），每条录音放在一个文件夹里；拖过去、右键、录音页标题下都能放，打开文件夹后可以一次添加多条，在里面录音和导入的直接归进来。删除文件夹不删录音 |
| AI | 就一条录音或整个录音库提问、按描述查找录音；发芽、点评、拷问、润色 |
| 待办 | 全部录音里的承诺和分工。默认只看你自己的（侧栏的数字也只数你的），可以换成所有人或某个人；截止写成具体日子，会上的原话在悬停里；AI 提取有误的，右键「移出待办」 |
| 声纹 | 每个人的声纹、头像和参与过的录音。从录音中选择说话人或者用音频文件录入声纹；合并、改名、删除（可以撤销）；名字相近或声音相似的会提示「可能为同一人」；「识别旧录音」用现有声纹重新识别旧录音。首次录入一个人的声纹前会弹窗确认，提醒先征得对方同意 |
| 头像 | 插画（Notion 式，「我」默认用它）、简笔、首字、照片四种，底色和五官可以逐项换。播放录音时，说话的人的头像跟着声音动嘴 |
| 词表 | 一个正确写法加几个误识写法，生成纪要时交给模型，新录音的原文先按词表自动更正；更正文字时自动加入；支持粘贴导入、一次更正整个录音库 |
| 类型和标签 | 内置会议、课堂、速记、通话、访谈、视频/播客、其他，每个类型一个图标一种颜色，可以新增（选择纪要格式，再写一句要求）、改名、排序；录音还能打标签，列表按类型、标签、人筛选 |
| 转写服务 | 本机：oMLX、内置、whisper.cpp；云端：OpenAI、Groq、硅基流动、Mistral；也能填自定义的 OpenAI 兼容地址 |
| 大模型 | 可以同时配多个：GPT、Claude、Gemini、DeepSeek 填好 API Key 就列出模型；其他服务用自定义添加（OpenAI 或 Anthropic 兼容接口，数量不限）；本机在运行的（oMLX、Ollama、llama.cpp、LM Studio、magpie、Claude Code）自动列出来。纪要、问答、洞察可以各用一个；打开「自动切换」后，一个不可用时换下一个 |
| 新手引导 | 新录音库里有一条示例录音，声音由你的 Mac 当场念出来；几步看完录音页、待办和录音，再选好转写和大模型。「帮助 › 新手引导」能再看 |
| 系统 | 写完纪要发通知；Dock 图标上显示处理中的数量；关掉窗口后队列在后台继续；可以设成登录时打开 |
| 链接 | `actaviva://r/<id>?t=<秒>` 打开某条录音的某一秒；导出的 Markdown 里就是这种链接，在 Obsidian 里点就能听 |
| 快捷键 | ⌘1–4 切换页面，⌘K 搜索，⌘, 设置，空格播放/暂停，⌥←/→ 前后 15 秒 |

</details>

## 平台

| | macOS（Apple Silicon） | Windows、Linux |
|---|:---:|:---:|
| 录音库、纪要、搜索、问答、待办 | ✓ | 实验性 |
| 录音（麦克风 + 系统音频） | ✓ macOS 14.2 起 | — |
| 内置转写、区分说话人、认人 | ✓ macOS 15 起 | — |

每次提交都会在 CI 里构建三个平台的安装包。Windows 和 Linux 版可接入本机或远程的转写服务。导入音视频和转换格式需要另装 FFmpeg，导入已有文字稿不需要。

**Linux 桌面**需要 GTK 4.14 或更高版本和 WebKitGTK 6.0（`libwebkitgtk-6.0-4`）。Ubuntu 建议使用 **24.04 LTS 或更高版本**。Ubuntu 22.04 LTS 默认软件源不满足桌面依赖，换用压缩包也无法绕过此限制。

在 Ubuntu 上用 `sudo apt install ./actaviva_*.deb` 安装对应架构的单个安装包，APT 会安装 GStreamer 的 MP4 和 AAC 播放组件。若使用压缩包或旧版安装包，可运行 `sudo apt install gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav gstreamer1.0-pulseaudio`，安装后重新打开应用。其他发行版也需要支持 AAC 的 GStreamer 插件和音频输出。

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

在支持内置转写的 Mac 上，无需另装软件。新手引导会带你看一条示例录音，最后选好这两样：

1. **转写**：本机开着 [oMLX](https://github.com/jundot/omlx) 并且有语音模型，就直接用它。没有就用内置的，点一下下载模型：

   | 内置模型 | 下载大小 | |
   |---|---|---|
   | 标准（Qwen3-ASR 0.6B） | 713 MB | 默认，够日常用 |
   | 高精度（Qwen3-ASR 1.7B） | 2.2 GB | 错字略少，占更多内存 |

   区分说话人和认人的模型共约 50 MB，第一次用到时自动下载。模型从 Hugging Face 下载，连不上时自动换国内镜像 hf-mirror.com，也可以在设置里固定用哪个。
2. **写纪要的大模型**：GPT、Claude、Gemini 或 DeepSeek（填上 API Key），本机在运行的（oMLX、Ollama、llama.cpp、LM Studio、Claude Code），或者任何兼容 OpenAI、Anthropic 接口的服务。可以配多个。没选也能录音和转写，选好后会自动补写纪要。

m4a、mp3、wav、aac、flac、aiff、mp4、mov 由系统解码，直接能导入。mkv、webm、wma 这类系统读不了的格式要先装 ffmpeg（`brew install ffmpeg`）。

## 使用

- **录音**：右上角「录音」或 ⌘R；旁边的小箭头选择录制来源和麦克风。第一次录音时系统会问麦克风权限（有的系统版本还会再问「录制系统音频」）。
- **导入**：把录音或视频拖进窗口。
- **查看和改正**：录音页左边是纪要，右边是原文；点按说话人命名，双击一段直接修改，选中文字更正整条录音。
- **查找和提问**：⌘K 搜索；在「问答」里向整个录音库提问。

### 让 Agent 使用录音库

ActaViva 自带 MCP 服务，有两种接法，工具和权限完全一样。在「设置 › Agent」里复制配置，粘贴到 Agent 的 MCP 设置即可。

**命令行**（stdio）：由 Agent 自己启动，应用不开着也能用。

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

**网络**（Streamable HTTP）：应用开着时可用，要带密钥，多个 Agent 可以同时连。

```json
{
  "mcpServers": {
    "actaviva": {
      "type": "http",
      "url": "http://127.0.0.1:17373/mcp",
      "headers": { "Authorization": "Bearer <密钥>" }
    }
  }
}
```

默认只有本机能连；要让其他电脑上的 Agent 使用，把「访问范围」改成「局域网」。局域网内是未加密的 HTTP，只在可信的网络（家里、VPN）里打开。端口可以改，密钥可以随时更换，换了以后旧的立即失效。

| | 工具（都以 `actaviva_` 开头） |
|---|---|
| 查阅 | `overview` 概况、`list` 列表、`search` 搜索、`find` 按描述找、`get` 纪要、`transcript` 原文（带行号，分页）、`ask` 提问、`todos` 待办、`vocab` 词表 |
| 管理 | `import` 导入、`update` 改标题/类型/标签/文件夹（可以一次多条）、`folder` 管理文件夹、`edit_transcript` 修改原文和说话人、`correct` 更正一个词、`rename_speaker` 命名说话人、`undo` 撤销、`set_todo` 更新待办、`reprocess` 重新生成纪要、`add_word` 加词表 |

- 权限在同一页：查阅和管理（默认）、仅查阅、停用，改了立即生效。没有删除录音的工具。
- Agent 读到的原文和纪要会发给它自己用的模型。
- `import` 的文件路径是ActaViva 所在的这台电脑上的路径，从其他电脑连过来时也一样。
- 支持 MCP 2026-07-28 和之前的各版（2024-11-05 起）。
- 改原文前要先读，带上读到的版本号（`rev`）；期间原文变过就会被拒绝，不会盖掉别人的修改。

### 命令行

同一个程序带子命令时就是命令行。在 macOS 上把它放进 PATH：

```bash
printf '#!/bin/sh\nexec "/Applications/ActaViva.app/Contents/MacOS/ActaViva" "$@"\n' > ~/.local/bin/actaviva
chmod +x ~/.local/bin/actaviva
```

```bash
actaviva --version
actaviva list [--limit 30] [--folder 摄影课] | search 关键词 | find "上个月和嘉慧讨论服务器的那次"
actaviva show <id> [--transcript]
actaviva ask "周会上上线时间最后怎么定的？" [--rec <id>]
actaviva todos [--all]
actaviva import 录音.m4a [--kind meeting] [--speakers 3] [--folder 摄影课]
actaviva import-transcripts ~/Downloads/transcripts
actaviva reprocess <id> --from notes
actaviva process
actaviva call                              # 列出 MCP 的全部工具
actaviva call transcript '{"id": "<id>"}'  # 在命令行里调用其中一个
actaviva mcp                               # stdio MCP 服务
```

`import-transcripts` 读取文件夹里的 JSON。每份转写至少要有一条含文字的 `segments`。没有 `source_file` 时，只导入文字和时间戳，不解码音频。

桌面应用退出后，运行 `actaviva process` 会先扫描收件箱和监视文件夹，只导入至少 15 秒未修改的文件，再处理队列。退出码 `0` 表示完成，`1` 表示本次处理出错（包括纪要生成失败），`2` 表示命令或参数有误。没配置大模型时会跳过纪要。

不用 MCP 的 Agent 读 [`skills/actaviva/SKILL.md`](skills/actaviva/SKILL.md)。

## 数据和隐私

```
~/Library/Application Support/ActaViva/   （ACTAVIVA_HOME 可以改位置）
  actaviva.db        录音、原文、纪要、待办、词表、洞察（SQLite）
  settings.json      设置和各家的 key（只有你能读，0600）
  recordings/<id>/   audio.m4a、转写、说话人分离的结果
  voices/<声纹>/      组成声纹的每一段声音
  inbox/             放进来的录音会自动导入
~/Library/Logs/ActaViva/actaviva.log
```

- 转写默认在本机（你的 oMLX，或者应用内置的），音频不离开这台 Mac；换成云端或别的电脑上的服务时，设置里会先写明录音会上传给谁、谁能读取。
- 写纪要和问答只把文字（原文和纪要）发给你在设置里给它选的那个服务；添加之前同样会说明。只有打开「自动切换」，才会在它不可用时发给下一个。magpie、Claude Code 这类装在本机、但会转发到云端的服务，也按上传来说明。
- 每个服务的 key 只存在 `settings.json`，只发给对应的地址，改了地址要重新填；页面上只显示遮住的样子。
- 给 Agent 的网络接口默认只监听 127.0.0.1，每次请求都要密钥，不接受网页发来的请求；在「设置 › Agent」里可以关掉。
- 播放器的音频由一个只监听 127.0.0.1、路径里带随机口令的小服务器提供。

## 处理流程

```
录音/视频 ─ 准备音频（AVFoundation）─ 转写（Qwen3-ASR）─ 区分说话人（Core ML）
          ─ 认人（声纹库）─ 整理原文、按词表改正 ─ 写纪要（大模型）─ 建索引、同步待办
```

- 纪要是 JSON，每条带 `ev`（原文行号）和 `t`（秒）；没有出处的话不写。长录音分段并行整理再合并。
- 录音（`modules/recorder`，Swift 写的 MyGo 原生模块）：系统音频用排除了 ActaViva 自己的全局进程 tap，经一个私有聚合设备读出；麦克风走系统的语音处理单元做回声消除。两路各写成边录边存的 AAC，一路落后了就补静音，始终对齐；停下后合成一个文件。
- 语音引擎（`modules/speech`）：用 [speech-swift](https://github.com/soniqo/speech-swift) 在应用进程里跑模型，转写用 MLX（GPU），区分说话人和声纹用 Core ML（神经网络引擎）。没有 Python，也不用另开服务。
- 在一台 Mac mini（M6）上：内置转写 1 小时的录音约 3 分钟，区分说话人约 4 分钟；52 分钟的组会写纪要约 60 秒，一次问答约 5 秒。

## 从源码构建

需要 Go 1.27+、Bun 1.3+；在 macOS 上还需要 Xcode 和它的 Metal 工具链（`xcodebuild -downloadComponent MetalToolchain`）。第一次构建要下载并编译语音引擎，约几分钟。

```bash
git clone https://github.com/TennousuAthena/ActaViva.git
cd ActaViva
bun install
bun run dev                                  # 开发：改 Go 自动重建重启，改前端即时刷新
bun run build                                # 本机平台，macOS 上是 build/darwin-arm64/ActaViva.app 和 .dmg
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

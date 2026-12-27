# 命令行与 MCP

[ActaViva](../README.zh-CN.md) · [English](cli.md)

## 命令行

桌面程序同时提供命令行。若 `actaviva` 不在 PATH 中，可直接使用程序的完整路径。在 macOS 上运行 `alias actaviva=/Applications/ActaViva.app/Contents/MacOS/ActaViva` 即可在当前终端使用以下命令。

```sh
actaviva --help
actaviva list --limit 10
actaviva search "上线日期"
actaviva todos
actaviva call
```

将 `ID` 替换为 `list` 列出的录音编号。用 `actaviva show ID --transcript` 查看纪要和原文，用 `actaviva ask "最后决定了什么？" --rec ID` 对这条录音提问。省略 `--rec ID` 即可向整个录音库提问。`ask` 和 `find` 会调用已配置的大模型。

### 导入和处理

```sh
actaviva import meeting.m4a --kind meeting --speakers 3
actaviva import-transcripts ./transcripts
actaviva process
```

`import-transcripts` 读取目录下的 JSON 文件，时间以秒为单位。每个文件至少需要一段有效文字。只导入文字时，省略 `source_file` 即可。

```json
{"segments":[{"start":0,"end":2.5,"text":"我们定在周五上线。"}]}
```

桌面应用运行时会自动处理队列。关闭应用后，可运行 `actaviva process`，扫描收件箱和监视目录中至少 15 秒未变动的文件，再处理队列。未配置大模型时跳过纪要。需要重新生成纪要时，用 `actaviva reprocess ID --from notes` 加入队列。

成功时退出码为 `0`，处理失败（包括纪要生成失败）为 `1`，参数无效为 `2`。手动中断批处理时退出码为 `130`。

## 连接 MCP 客户端

在「设置 → Agent」选择「查阅和管理」「仅查阅」或「停用」，然后复制一种连接配置到客户端。Agent 所用的模型可以读取查阅到的内容。MCP 工具无法删除录音。

### 命令行（stdio）

客户端启动服务，桌面应用关闭时仍可使用。程序路径以本机安装位置为准。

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

### 网络（Streamable HTTP）

使用时需保持应用打开。界面只显示密钥末几位，点击「复制」会包含完整密钥，请妥善保管配置。默认仅本机可访问。HTTP 明文传输密钥和内容，请仅在可信网络中启用「局域网」。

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

运行 `actaviva call` 可查看可用工具及其输入参数。读取和修改原文的示例见 [ActaViva Agent 使用指南](../skills/actaviva/SKILL.md)。

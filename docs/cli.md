# Command line and MCP

[ActaViva](../README.md) · [简体中文](cli.zh-CN.md)

## Command line

The desktop executable also runs these commands. If `actaviva` isn't on your PATH, use its full path. On macOS, `alias actaviva=/Applications/ActaViva.app/Contents/MacOS/ActaViva` works for the current shell.

```sh
actaviva --help
actaviva list --limit 10
actaviva search "launch date"
actaviva todos
actaviva call
```

Use the ID from `list` in `actaviva show ID --transcript` or `actaviva ask "What did we decide?" --rec ID`. Omit `--rec ID` to ask across the library. The `ask` and `find` commands use your configured language model.

### Import and process

```sh
actaviva import meeting.m4a --kind meeting --speakers 3
actaviva import-transcripts ./transcripts
actaviva process
```

`import-transcripts` reads JSON files in a directory. Times are in seconds. Each file needs at least one segment with text. Omit `source_file` for a text-only import.

```json
{"segments":[{"start":0,"end":2.5,"text":"We agreed to launch on Friday."}]}
```

The desktop app processes the queue automatically. When it's closed, `actaviva process` scans the inbox and watched folders for files unchanged for 15 seconds, then runs the queue. It skips notes if no language model is configured. To regenerate notes, queue them with `actaviva reprocess ID --from notes`.

Exit codes are `0` for success, `1` for errors including failed notes, and `2` for invalid arguments. An interrupted batch exits with `130`.

## Connect an MCP client

In **Settings → Agent**, choose **Read and manage**, **Read only** or **Off**. Copy the configuration for one of the following transports into your client. The model behind the agent can see the content it reads. No MCP tool deletes a recording.

### Command line (stdio)

The client starts the server. It works with the desktop app closed. Use the path from your installation.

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

### Network (Streamable HTTP)

Keep the app open. **Copy** includes the full key, which the app masks on screen. Keep the copied configuration private. The server listens on localhost by default. Switch to **Local network** only on a trusted network because HTTP sends the key and content without encryption.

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

Run `actaviva call` to see the available tools and their inputs. For examples of reading and editing transcripts, see the [ActaViva agent guide](../skills/actaviva/SKILL.md).

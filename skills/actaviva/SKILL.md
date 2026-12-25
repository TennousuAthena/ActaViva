---
name: actaviva
description: >-
  Search and read the user's recording library 记得 (meetings, classes, voice memos,
  calls transcribed on this Mac, with speaker names and evidence-cited notes). Use
  when the user asks what was said or decided in a meeting, who promised what,
  their open to-dos from meetings, to find "the recording where…", or to add a new
  recording for transcription and notes.
---

# 记得 (ActaViva) recording library

记得 is a desktop app (`/Applications/记得.app`); the same program is a command
line, `actaviva` on the PATH (`~/.local/bin/actaviva`; `jide` is the same):

| Need | Command |
|---|---|
| Exact words, names, terms (also misheard forms and same-sounding Chinese) | `actaviva search "nnU-Net"` |
| A recording from a vague description | `actaviva find "上个月和嘉慧讨论服务器坏了的那次"` |
| Recent recordings | `actaviva list --limit 20` |
| Notes of one recording (add `--transcript` for the full text) | `actaviva show <id>` |
| A question answered from the recordings, with citations | `actaviva ask "组会上关于收敛最后怎么定的？"` (one recording: `--rec <id>`) |
| Open to-dos from meetings | `actaviva todos` (`--all` includes done) |
| Add a recording | `actaviva import <file> [--kind meeting] [--speakers N]` |

- `find` and `ask` call the AI service (seconds); `search`, `list`, `show`, `todos` are instant.
- Answers cite lines; quote them as evidence with the recording's date and title.
  Point the user at a moment with `actaviva://r/<id>?t=<seconds>`, which opens the app there.
- New recordings are processed by the running app; `actaviva list` shows `processing` / `ready`.
- MCP with the same tools: `actaviva mcp` (stdio).
- Don't edit the library's files (`~/Library/Application Support/ActaViva`) directly.

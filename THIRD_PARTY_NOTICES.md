# Third-party notices

ActaViva is licensed under the MIT License ([LICENSE](LICENSE)). It builds on the works below, each under its own license.

## Adapted from Cicada

Parts of ActaViva follow [Cicada](https://github.com/wquguru/cicada) (知了), which is licensed under the Apache License 2.0; its full text is in [licenses/Apache-2.0.txt](licenses/Apache-2.0.txt). They were rewritten for ActaViva, in Go and Swift, and changed to fit it:

- `modules/recorder/`: how it records. The process tap for other apps' sound, the echo-cancelled microphone, writing AAC as it records and keeping the two tracks aligned, and finding the meeting apps that use a microphone.
- `record.go`: noticing that a meeting has ended.
- `internal/core/notes.go`: the notes engine, with evidence for every item.
- `internal/core/vocab.go`, `src/words.ts`: the word list, and when a fix is worth remembering.
- `internal/core/text.go`: the rule for the names of exported Markdown files.

## Bundled in the app

| Component | License |
|---|---|
| [MyGo](https://github.com/egoist/mygo) (`mygo-runtime`) | MIT |
| [Preact](https://preactjs.com) | MIT |
| [htm](https://github.com/developit/htm) | Apache-2.0 |
| Reicon (`reicon-preact`) | MIT |
| [Geist](https://vercel.com/font) | OFL-1.1 |
| LobeHub icons (`@lobehub/icons-static-svg`) | MIT; each mark belongs to its company |
| [DiceBear](https://www.dicebear.com) (`@dicebear/core`) | MIT |
| Notionists, Notionists Neutral (`@dicebear/notionists`, `@dicebear/notionists-neutral`) | code MIT; artwork by Zoish, CC0 1.0 |
| [go-pinyin](https://github.com/mozillazg/go-pinyin) | MIT |
| [purego](https://github.com/ebitengine/purego) | Apache-2.0 |
| [golang.org/x](https://pkg.go.dev/golang.org/x) (crypto, image, net, sys, text) | BSD-3-Clause |
| [go-text/typesetting](https://github.com/go-text/typesetting) | Unlicense or BSD-3-Clause |
| [CIRCL](https://github.com/cloudflare/circl) | BSD-3-Clause |

# Third-party notices

ActaViva is licensed under the MIT License ([LICENSE](LICENSE)). It builds on the works below, each under its own license. The license texts for the built-in Qwen3-ASR models and bundled components are in [resources/licenses.txt](resources/licenses.txt), which ships inside it (`bun run licenses` collects them).

## TinyASR desktop speech recognition

TinyASR and TinyLID · Apache-2.0

Runtime by dkaraush and contributors, vendored from https://github.com/dkaraush/tinyasr/tree/c2e03f26442ab2e4b9e14c3919a85eede2f86d84

Optional weights from TelegramMessenger: https://huggingface.co/TelegramMessenger/TinyASR/tree/0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239

ActaViva changes: desktop cdylib and macOS linking, Units::Char timestamps for ja and yue, Silero frame probabilities for external segmentation.

Silero VAD · Silero Team · MIT · https://github.com/snakers4/silero-vad

Primary training data credited by the model card: YODAS v3 by ESPnet (CC BY 3.0, https://creativecommons.org/licenses/by/3.0/). See https://huggingface.co/datasets/espnet/yodas3 for per-source attribution. ActaViva does not distribute the dataset.

See the [vendored code and modifications](modules/tinyasr/README.md), [Apache-2.0 license](modules/tinyasr/rust/LICENSE) and [Silero MIT notice](licenses/silero-vad/LICENSE).

## Adapted from Cicada

Parts of ActaViva follow [Cicada](https://github.com/wquguru/cicada) (知了), which is licensed under the Apache License 2.0; its full text is in [licenses/Apache-2.0.txt](licenses/Apache-2.0.txt). They were rewritten for ActaViva, in Go and Swift, and changed to fit it:

- `modules/recorder/`: how it records. The process tap for other apps' sound, the echo-cancelled microphone, writing AAC as it records and keeping the two tracks aligned, and finding the meeting apps that use a microphone.
- `cmd/actaviva/record.go`: noticing that a meeting has ended.
- `internal/core/notes.go`: the notes engine, with evidence for every item.
- `internal/core/vocab.go`, `src/words.ts`: the word list, and when a fix is worth remembering.
- `internal/core/text.go`: the rule for the names of exported Markdown files.

## Copied from speech-swift

The files below are copied from [speech-swift](https://github.com/soniqo/speech-swift) at commit `1318a06ac39b401b565f8877d48408e49c8f0c41`, licensed under the Apache License 2.0 ([licenses/Apache-2.0.txt](licenses/Apache-2.0.txt)). The rest of `modules/speech/` and `ios/Speech/` calls that library directly.

- `modules/speech/swift/Sources/Speech/CamPlusPlus.swift`: from `Sources/CosyVoiceTTS/CamPlusPlusSpeaker.swift` and `CamPlusPlusMelExtractor.swift` (with the changes its header lists).
- `modules/speech/swift/Sources/Speech/Community1Configuration.swift`, `Community1CoreML.swift`, `Community1Clustering.swift`, and `Community1DiarizationPipeline.swift` (also compiled into the iOS `ActaVivaSpeech` package by `ios/speech.sh`): from `Sources/SpeechVAD/Community1Configuration.swift`, `Community1CoreML.swift`, `Community1Clustering.swift`, `Community1DiarizationPipeline.swift`, and `compactSpeakerIdsAndEmbeddings` in `DiarizationHelpers.swift`. ActaViva changes: renamed types with a `Local` prefix to coexist with `SpeechVAD`, wrapped `segment()` and `embed()` Core ML `MLMultiArray` inputs and outputs inside `autoreleasepool` so buffers are released per chunk, and left the diarization algorithm, parameters, compute units, and model files unchanged.

## Product website

The [HarmonyOS mark](website/harmonyos.svg) is from [Simple Icons](https://simpleicons.org/?q=harmonyos) by the Simple Icons Collaborators ([CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/)).

The [llama.cpp icon](website/brands/llamacpp.svg) is from [ggml-org/llama-brand](https://github.com/ggml-org/llama-brand/blob/master/logo/svg/icon/icon-light.svg) ([CC BY-NC 4.0](https://creativecommons.org/licenses/by-nc/4.0/)). The [SGLang icon](website/brands/sglang.svg) adapts the [SGLang project's logo](https://github.com/sgl-project/sglang/blob/main/assets/logo_square.svg) ([Apache-2.0](licenses/Apache-2.0.txt)) for small monochrome displays, simplifying the strokes and removing the shadow. Other model service icons come from LobeHub, credited below.

## Packaging and library export

Library archives use the Go standard library's ZIP and SHA-256 implementations and the HarmonyOS system file picker. The DEB uses the host's AppArmor tools to load the application profile when needed. The file picker, AppArmor tools and Debian packaging utilities are supplied by the platform or build environment.

## Bundled in the app

| Component | License |
|---|---|
| [MyGo](https://github.com/egoist/mygo) (`mygo-runtime`) | MIT |
| [Preact](https://preactjs.com) | MIT |
| [htm](https://github.com/developit/htm) | Apache-2.0 |
| Reicon (`reicon-preact`) | MIT |
| [Geist](https://vercel.com/font) | OFL-1.1 |
| [LobeHub icons](https://github.com/lobehub/lobe-icons) (`@lobehub/icons-static-svg`) | [MIT](licenses/lobe-icons/LICENSE), Copyright (c) 2023 LobeHub |
| [magpie logo](https://github.com/yetone/magpie/blob/main/site/public/img/magpie.svg), via LobeHub | [MIT](licenses/magpie/LICENSE), Copyright (c) 2026 yetone ([upstream license](https://github.com/yetone/magpie/blob/main/LICENSE)) |
| [DiceBear](https://www.dicebear.com) (`@dicebear/core`) | MIT |
| Notionists, Notionists Neutral (`@dicebear/notionists`, `@dicebear/notionists-neutral`) | code MIT; artwork by Zoish, CC0 1.0 |
| [go-sqlite3](https://github.com/mattn/go-sqlite3) and [SQLite](https://sqlite.org/copyright.html) (HarmonyOS, Android and iOS) | MIT and public domain |
| [JUnit 4](https://junit.org/junit4/) and Hamcrest (Android tests only) | EPL-1.0 and BSD-3-Clause |
| [AndroidX](https://developer.android.com/jetpack), including Activity, Jetpack Compose and Material 3, and Guava ListenableFuture | [Apache-2.0](licenses/Apache-2.0.txt) |
| [Kotlin](https://kotlinlang.org/), kotlinx.coroutines, kotlinx.serialization and JetBrains annotations | [Apache-2.0](licenses/Apache-2.0.txt) |
| [go-pinyin](https://github.com/mozillazg/go-pinyin) | MIT |
| [purego](https://github.com/ebitengine/purego) | Apache-2.0 |
| [golang.org/x](https://pkg.go.dev/golang.org/x) (crypto, image, [net/websocket](https://pkg.go.dev/golang.org/x/net/websocket), sys, text) | BSD-3-Clause |
| [go-text/typesetting](https://github.com/go-text/typesetting) | Unlicense or BSD-3-Clause |
| [CIRCL](https://github.com/cloudflare/circl) | BSD-3-Clause |

Service names and logos identify compatible services. They belong to their respective owners. Their use does not imply affiliation or endorsement.

In the speech engine for macOS and iOS:

| Component | License |
|---|---|
| [speech-swift](https://github.com/soniqo/speech-swift) | Apache-2.0 |
| [mlx-swift](https://github.com/ml-explore/mlx-swift), with MLX and mlx-c | MIT |
| metal-cpp (in mlx-swift) | Apache-2.0 |
| [{fmt}](https://github.com/fmtlib/fmt), [JSON for Modern C++](https://github.com/nlohmann/json) (in mlx-swift) | MIT |
| [swift-transformers](https://github.com/huggingface/swift-transformers), [swift-huggingface](https://github.com/huggingface/swift-huggingface), [swift-jinja](https://github.com/huggingface/swift-jinja) | Apache-2.0 |
| [swift-collections](https://github.com/apple/swift-collections), [swift-numerics](https://github.com/apple/swift-numerics), [swift-crypto](https://github.com/apple/swift-crypto) | Apache-2.0 |
| [EventSource](https://github.com/mattt/eventsource), [yyjson](https://github.com/ibireme/yyjson) | MIT |

## Optional model downloads

On iOS, the user chooses which models to download in Settings. The app doesn't contain these models. It downloads the ones it needs from Hugging Face, or its mirror hf-mirror.com, the first time they are used. They are conversions published by [aufklarer](https://huggingface.co/aufklarer), under the licenses their model cards state.

| Model | From | License |
|---|---|---|
| [Pyannote-Community-1-CoreML](https://huggingface.co/aufklarer/Pyannote-Community-1-CoreML): who speaks when | [pyannote/speaker-diarization-community-1](https://huggingface.co/pyannote/speaker-diarization-community-1), by pyannote | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) |
| [WeSpeaker-ResNet34-LM-CoreML](https://huggingface.co/aufklarer/WeSpeaker-ResNet34-LM-CoreML): voiceprints | [pyannote/wespeaker-voxceleb-resnet34-LM](https://huggingface.co/pyannote/wespeaker-voxceleb-resnet34-LM) | MIT |
| [Qwen3-ASR-CoreML](https://huggingface.co/aufklarer/Qwen3-ASR-CoreML): on-device transcription on iOS, with the 0.6B 4-bit tokenizer | [Qwen3-ASR-0.6B](https://huggingface.co/Qwen/Qwen3-ASR-0.6B), by the Qwen team, Alibaba Cloud | Apache-2.0 |
| [Qwen3-ASR-0.6B-MLX-4bit](https://huggingface.co/aufklarer/Qwen3-ASR-0.6B-MLX-4bit), [Qwen3-ASR-1.7B-MLX-4bit](https://huggingface.co/aufklarer/Qwen3-ASR-1.7B-MLX-4bit), [Qwen3-ASR-0.6B-MLX-8bit](https://huggingface.co/aufklarer/Qwen3-ASR-0.6B-MLX-8bit), [Qwen3-ASR-1.7B-MLX-8bit](https://huggingface.co/aufklarer/Qwen3-ASR-1.7B-MLX-8bit). The app offers the 4-bit versions and also supports previously selected 8-bit models. | [Qwen/Qwen3-ASR-0.6B](https://huggingface.co/Qwen/Qwen3-ASR-0.6B), [Qwen/Qwen3-ASR-1.7B](https://huggingface.co/Qwen/Qwen3-ASR-1.7B) | Apache-2.0 |
| [Silero-VAD-v6.2.1-MLX](https://huggingface.co/aufklarer/Silero-VAD-v6.2.1-MLX): where someone speaks | [snakers4/silero-vad](https://github.com/snakers4/silero-vad) | MIT |
| [ReDimNet2-B6-CoreML](https://huggingface.co/aufklarer/ReDimNet2-B6-CoreML), only for a voiceprint folder shared with another program | [PalabraAI/redimnet2](https://github.com/PalabraAI/redimnet2) | MIT |
| [CamPlusPlus-Speaker-CoreML](https://huggingface.co/aufklarer/CamPlusPlus-Speaker-CoreML), likewise | [3D-Speaker](https://github.com/modelscope/3D-Speaker) | Apache-2.0 |

## Build-time packaging tools

The following tools are used only during release packaging and are not bundled into the application at runtime.

| Tool | Version | License |
|---|---|---|
| [WiX Toolset](https://wixtoolset.org/) (`wix`, `WixToolset.UI.wixext`, `WixToolset.Util.wixext`) | 5.0.2 | Microsoft Reciprocal License (MS-RL) |

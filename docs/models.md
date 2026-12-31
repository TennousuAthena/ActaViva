# Transcription, notes and live maps

[ActaViva](../README.md) · [简体中文](models.zh-CN.md) · [Privacy policy](privacy.md)

## Choose a transcription engine

Open **Settings → Models → Transcription** and select the recognition language. The model editor shows when a model cannot use that language and will detect it automatically. When multiple languages are mixed, utterances are very short, or background noise is high, selecting the main language is more reliable. For offline use, prepare the model or language pack before the meeting. A language model is optional.

| Option | What runs where |
| --- | --- |
| Built-in · Lightweight | TinyASR on macOS, Linux and Windows desktops. Download individual language packs for on-device transcription (and live captions on Mac). |
| Built-in · Standard | Qwen3-ASR 0.6B, MLX 4-bit, about 713 MB on Apple silicon with macOS 15+ |
| Built-in · High accuracy | Qwen3-ASR 1.7B, MLX 4-bit, about 2.2 GB on the same Macs |
| Local service | A new Mac library prefers oMLX if a speech model is available. Other desktop options include whisper.cpp and OpenAI-compatible services. Check the address of the server. |
| System transcription | Offline Apple Speech on Mac, SAPI on Windows, English PocketSphinx on Linux, or Mandarin Core Speech Kit on HarmonyOS PC |
| Cloud service | Saved audio goes to Ant Ling, Qwen, Zhipu, OpenAI, SiliconFlow, Groq, Mistral, ElevenLabs or your chosen custom endpoint. |

On desktop, choose a service to see models returned by its API. Search or enter an exact model ID. If the list is empty or unavailable, check the message and retry or enter the ID manually. For transcription, use a model that accepts recorded files. Ant Ling and Zhipu have no documented transcription catalog, so their editable fields start with a name from the service documentation. Saved models stay selected even when absent from the list. The built-in downloads, Claude Code aliases and whisper.cpp work without a catalog request.

A new library prefers a running local oMLX instance with a speech model, then recommends Lightweight. Existing Qwen and oMLX settings stay unchanged. Under **Built-in → Lightweight**, the suggested pack follows the selected recognition language or, in automatic mode, the system language. Only **Download** starts a transfer. The 20 packs cover 29 of the 30 recognition choices. Filipino is unavailable. Each pack is about 31–40 MB and may cover several languages. The first download adds about 5.8 MB for shared speech and language detection. The displayed download size includes these files when needed. Deleting a pack removes all its languages and keeps saved recordings and transcripts.

Automatic detection switches languages at pauses. If a pack is missing, the app keeps the speech it can transcribe and leaves gaps for the rest. The recording lists the missing languages. Install their packs and select **Retry** to transcribe the entire recording again. If no speech can be transcribed because packs are missing, a download prompt appears and the audio stays saved. Choosing a language skips detection. Within-sentence switches, brief replies and noisy meetings may still produce errors. On supported Macs, try Standard or High accuracy for difficult recordings.

Lightweight captions appear after pauses or about every ten seconds during uninterrupted speech. Missing packs trigger one notice and no automatic downloads. If the preview falls behind, captions can stop while recording continues. After saving, the app transcribes the full recording with timestamps for sentence playback. On Apple silicon Macs running macOS 15 or later, the separate Core ML engine still separates speakers and can match existing voiceprints. Short replies may be attributed to the wrong speaker. On other desktops, Lightweight alone cannot separate speakers or match voices.

On Linux, installed English PocketSphinx remains an offline fallback. System fallback never downloads a pack or uploads audio.

Lightweight verifies downloads with SHA-256. Qwen models download on first use. You can download them ahead of time and choose the source under **More options**. Automatic mode tries Hugging Face, then hf-mirror.com. **Settings → About → Third-party licenses** lists the original models, the MLX conversions and the Apache-2.0 license.

System transcription is enabled by default. If the primary recognizer fails or returns no text, the app can retry the whole recording offline. **Test** checks only the selected service. On Ubuntu, install `pocketsphinx` and `pocketsphinx-en-us` for offline English dictation.

## Follow a meeting

![Live transcript and locally extracted decisions, actions and questions from a synthetic meeting](images/recording-live.en.png)

Use the arrow beside **Record** to enable the live transcript. Live audio stays on the device. Select a map point to see the corresponding words. After saving, use the time link to replay the audio. Speaker matches are estimates. You can correct them in the transcript.

- **Mac** groups points locally until you approve a notes model. It then sends that model batches of confirmed text. If the model changes or becomes unavailable, local extraction continues. Live summaries never switch to a backup service.
- **HarmonyOS PC** uses offline Mandarin recognition. You can enable a local model for the current recording. The [HarmonyOS guide](../harmony/README.md) covers interrupted sessions and recovery.

## Connect a language model

In **Settings → Models**, add GPT, Gemini, Claude, DeepSeek or a custom service. Assign models to notes, questions and insights separately. Review the recipient and data before saving. Reopen **Data sharing** for details. A change of service, endpoint or model requires confirmation again.

A local gateway can forward content to the cloud. If you turn on automatic switching, backup models can also receive text for the selected task. It is off by default. [Connected agents](cli.md#connect-an-mcp-client) have separate permissions.

import { github } from './release';

// The public site has no dependency on the desktop runtime or its saved language.
export const languages = { 'zh-Hans': '简体中文', 'zh-Hant': '繁體中文', en: 'English' } as const;
export type Lang = keyof typeof languages;

export function matchLanguage(tag: string | null | undefined): Lang | undefined {
  if (!tag) return undefined;
  const parts = tag.split(';')[0]!.trim().replace(/_/g, '-').toLowerCase().split('-').filter(Boolean);
  const primary = parts[0];
  if (!primary) return undefined;
  if (primary === 'en') return 'en';
  if (primary === 'zh' || primary === 'yue' || primary === 'cmn') {
    if (parts.includes('hant') || parts.includes('cht')) return 'zh-Hant';
    if (parts.includes('hans') || parts.includes('chs')) return 'zh-Hans';
    if (parts.some(p => p === 'hk' || p === 'mo' || p === 'tw')) return 'zh-Hant';
    if (parts.includes('yue') && !parts.some(p => p === 'cn' || p === 'sg' || p === 'my')) return 'zh-Hant';
    return 'zh-Hans';
  }
  return undefined;
}

export function detectLanguage(search: string, preferred: readonly string[] = []): Lang {
  const requested = matchLanguage(new URLSearchParams(search).get('lang'));
  if (requested) return requested;
  for (const tag of preferred) {
    const matched = matchLanguage(tag);
    if (matched) return matched;
  }
  return 'en';
}

const preferred = typeof navigator === 'object'
  ? (navigator.languages?.length ? navigator.languages : navigator.language ? [navigator.language] : [])
  : [];
export const lang: Lang = detectLanguage(typeof location === 'object' ? location.search : '', preferred);
export const tr = (hans: string, hant: string, en: string) => lang === 'en' ? en : lang === 'zh-Hant' ? hant : hans;

export { github };
const source = github + '/blob/main/';
const suffix = lang === 'en' ? '.md' : '.zh-CN.md';
export const links = {
  readme: source + 'README' + suffix,
  models: source + 'docs/models' + suffix,
  privacy: source + 'docs/privacy' + (lang === 'zh-Hant' ? '.zh-TW.md' : suffix),
  cli: source + 'docs/cli' + suffix,
  mcp: source + 'docs/cli' + suffix + (lang === 'en' ? '#connect-an-mcp-client' : '#连接-mcp-客户端'),
  license: source + 'LICENSE',
  notices: source + 'THIRD_PARTY_NOTICES.md',
};

export const platforms = {
  mac: {
    name: 'macOS',
    engine: tr('内置模型或 Apple Speech', '內建模型或 Apple Speech', 'Built-in models or Apple Speech'),
    detail: tr(
      'Apple 芯片，macOS 14.2 及以上。可同时录制麦克风与系统音频，支持内置 TinyASR 与 Apple Speech。内置 Qwen3-ASR 和说话人识别需要 macOS 15 及以上。',
      'Apple 晶片，macOS 14.2 以上。可同時錄製麥克風與系統音訊，支援內建 TinyASR 與 Apple Speech。內建 Qwen3-ASR 和說話者辨識需要 macOS 15 以上。',
      'Apple silicon with macOS 14.2 or newer. Record your microphone and system audio together with built-in TinyASR or Apple Speech. Built-in Qwen3-ASR and speaker recognition require macOS 15 or newer.',
    ),
  },
  windows: {
    name: 'Windows',
    engine: tr('内置 TinyASR 或 Windows SAPI', '內建 TinyASR 或 Windows SAPI', 'Built-in TinyASR or Windows SAPI'),
    detail: tr(
      '支持 x64 和 ARM64，需要 WebView2 运行时。可下载内置 TinyASR 语言包离线转写，也可使用 Windows SAPI 离线听写。导入音视频需要 FFmpeg。',
      '支援 x64 和 ARM64，需要 WebView2 執行階段。可下載內建 TinyASR 語言套件離線轉錄，也可使用 Windows SAPI 離線聽寫。匯入影音檔案需要 FFmpeg。',
      'For x64 and ARM64 with the WebView2 Runtime. Download built-in TinyASR language packs or use Windows SAPI for offline transcription. Install FFmpeg to import audio and video.',
    ),
  },
  linux: {
    name: 'Linux',
    engine: tr('内置 TinyASR 或 PocketSphinx', '內建 TinyASR 或 PocketSphinx', 'Built-in TinyASR or PocketSphinx'),
    detail: tr(
      '支持 x64 和 ARM64。需要 GTK 4.14+ 和 WebKitGTK 6.0（Ubuntu 请使用 24.04 LTS 或更高版本）。可下载内置 TinyASR 语言包离线转写，也可安装 PocketSphinx 用于英文离线听写。导入音视频需要 FFmpeg。',
      '支援 x64 和 ARM64。需要 GTK 4.14+ 和 WebKitGTK 6.0（Ubuntu 請使用 24.04 LTS 以上版本）。可下載內建 TinyASR 語言套件離線轉錄，也可安裝 PocketSphinx 用於英文離線聽寫。匯入影音檔案需要 FFmpeg。',
      'For x64 and ARM64 with GTK 4.14+ and WebKitGTK 6.0 (Ubuntu 24.04 LTS or newer). Download built-in TinyASR language packs for offline transcription, or install PocketSphinx for offline English dictation. Install FFmpeg for media import.',
    ),
  },
  harmony: {
    name: 'HarmonyOS',
    engine: tr('内置 TinyASR 或普通话离线识别', '內建 TinyASR 或普通話離線辨識', 'Built-in TinyASR or offline Mandarin'),
    detail: tr(
      '适用于运行 HarmonyOS 7（API 26）的 ARM64 二合一设备。支持录音、文件导入，可下载内置 TinyASR 语言包或使用系统普通话离线听写。',
      '適用於執行 HarmonyOS 7（API 26）的 ARM64 二合一裝置。支援錄音、檔案匯入，可下載內建 TinyASR 語言套件或使用系統普通話離線聽寫。',
      'For ARM64 two-in-one devices running HarmonyOS 7 (API 26). Record and import files, and transcribe offline with downloadable TinyASR language packs or system Mandarin recognition.',
    ),
  },
};
export type Platform = keyof typeof platforms;
export const systems = Object.keys(platforms) as Platform[];

export const faq = [
  [tr('可以整理哪些录音？', '可以整理哪些錄音？', 'What kinds of recordings can I organize?'),
    tr('会议和通话侧重决定与待办，课堂笔记会列出知识点和复习问题，访谈、视频和播客会提炼主要观点。选择「速记」，还能把随口说出的灵感整理成短文。你也可以自定义录音类型和整理要求。',
      '會議和通話側重決議與待辦事項，課堂筆記會列出重點和複習問題，訪談、影片和播客會整理主要觀點。選擇「速記」，還能把隨口說出的靈感整理成短文。你也可以自訂錄音類型和整理需求。',
      'Meetings and calls highlight decisions and tasks. Lectures become study notes with review questions. Interviews, videos and podcasts get key takeaways. Turn voice memos into polished notes, or create your own recording types with custom instructions.')],
  [tr('没有 API Key 可以使用吗？', '沒有 API Key 可以使用嗎？', 'Can I use ActaViva without an API key?'),
    tr('可以。端侧语音识别不需要 API Key。提前下载模型或安装系统语言包即可离线转写。整理笔记和问答需要连接大语言模型，也可以选用本机运行的模型。',
      '可以。裝置端語音辨識不需要 API Key。事先下載模型或安裝系統語言套件即可離線轉錄。整理筆記與問答需要連接大型語言模型，也可以選用本機執行的模型。',
      'Yes. For offline transcription, download a model or install a system language pack in advance. Notes and Q&A need a language model, which can also run locally.')],
  [tr('可以用哪些端侧模型转写？', '可以用哪些裝置端模型轉錄？', 'What can I use for offline transcription?'),
    tr('所有支持平台均可按语言下载内置轻量模型（TinyASR，覆盖 29 种语言）。在搭载 Apple 芯片、运行 macOS 15 或更高版本的 Mac 上，还可下载 Qwen3-ASR 0.6B 标准模型或 1.7B 高精度模型。桌面版也可以连接本机的 oMLX、whisper.cpp，或使用各平台的系统离线语音识别。',
      '所有支援平台皆可依語言下載內建輕量模型（TinyASR，涵蓋 29 種語言）。使用 Apple 晶片且執行 macOS 15 以上版本的 Mac 還可下載 Qwen3-ASR 0.6B 標準模型或 1.7B 高精度模型。桌面版也可以連接本機的 oMLX、whisper.cpp，或使用各平台的系統離線語音辨識。',
      'On all supported platforms, download built-in Lightweight (TinyASR) language packs covering 29 languages. On Apple silicon with macOS 15 or later, you can also download the Qwen3-ASR 0.6B standard or 1.7B higher-accuracy model. The desktop app can also connect to local oMLX or whisper.cpp servers or use your system’s offline speech engine.')],
  [tr('我的录音会上传吗？', '我的錄音會上傳嗎？', 'Does my audio leave my device?'),
    tr('录音库保存在本机。使用内置模型或系统离线识别时，音频在本机处理。选择云端转写会上传录音。使用远程模型整理笔记或回答问题时，服务会收到相关文字。可在模型设置中查看数据去向。',
      '錄音庫儲存在本機。使用內建模型或系統離線辨識時，音訊在本機處理。選擇雲端轉錄會上傳錄音。使用遠端模型整理筆記或回答問題時，服務會收到相關文字。可在模型設定中查看資料傳送對象。',
      'Your library stays on your device. Built-in models and offline system recognition process audio locally. Cloud transcription uploads saved audio. Remote models for notes and Q&A receive relevant text. Review the destination in model settings.')],
  [tr('哪些平台支持实时录音？', '哪些平台支援即時錄音？', 'Which platforms support live recording?'),
    tr('Mac 和 HarmonyOS 支持录音和实时转写。Windows 和 Linux 目前支持导入已有的录音、视频和原文。Windows、Linux 和 HarmonyOS 版本仍在实验阶段。',
      'Mac 和 HarmonyOS 支援錄音與即時轉錄。Windows 和 Linux 目前可匯入現有的錄音、影片和逐字稿。Windows、Linux 和 HarmonyOS 版本仍在實驗階段。',
      'Mac and HarmonyOS support live recording and transcription. Windows and Linux currently import audio, video and transcripts. Windows, Linux and HarmonyOS support is experimental.')],
  [tr('哪些平台支持本地声纹识别？', '哪些平台支援本機聲紋辨識？', 'Where can I match voiceprints locally?'),
    tr('搭载 Apple 芯片的 Mac 需要 macOS 15 或更高版本。HarmonyOS 支持在实时转写中区分说话人，录入声纹时会在本机提取单人录音前 20 秒的声音特征。多人同时说话或环境嘈杂时，建议核对结果。',
      '使用 Apple 晶片的 Mac 需要 macOS 15 以上版本。HarmonyOS 支援在即時轉錄中區分說話者，登錄聲紋時會在本機擷取單人錄音前 20 秒的聲音特徵。多人同時說話或環境嘈雜時，建議核對結果。',
      'On Mac, you need Apple silicon and macOS 15 or later. HarmonyOS distinguishes speakers during live transcription. It creates a voiceprint locally from the first 20 seconds of a single-speaker recording. Review matches when voices overlap or the room is noisy.')],
  [tr('记得是免费开源的吗？', '記得是免費開源的嗎？', 'Is ActaViva free and open source?'),
    tr('是。记得以 MIT 许可开源，可以免费使用、修改和分发。第三方模型和服务适用各自的许可与计费规则，使用自己的 API Key 时由对应服务商计费。',
      '是。記得以 MIT 授權條款開放原始碼，可以免費使用、修改和散布。第三方模型與服務適用各自的授權與計費規則，使用自己的 API Key 時由對應服務商計費。',
      'Yes. The MIT license lets you use, modify and share ActaViva for free. Third-party models and services have their own terms. When you bring an API key, your provider handles billing.')],
];

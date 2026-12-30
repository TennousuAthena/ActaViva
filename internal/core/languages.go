package core

import (
	"sort"
	"strings"

	"actaviva/internal/i18n"
)

// AutoLanguage is the stored setting for automatic language detection.
const AutoLanguage = "auto"

// RecognitionLanguage is one choice for the recognition language setting.
type RecognitionLanguage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// LanguageSupport describes whether an ASR service honors a language choice.
type LanguageSupport struct {
	// AutoOnly is true when the service accepts no language parameter and
	// always detects the spoken language automatically.
	AutoOnly bool `json:"auto_only,omitempty"`
	// Supported is true when the service honors the selected language.
	Supported bool `json:"supported"`
	// Note is a short user-facing notice when the service cannot pin the
	// selected language, or "" when it is supported.
	Note string `json:"note,omitempty"`
}

type recognitionLang struct {
	id         string // canonical name (matches Qwen3-ASR config.json)
	label      string // Simplified Chinese i18n key
	common     bool   // listed first in fixed order before alphabetical/pinyin sort
	iso1       string // ISO 639-1 (empty if none, e.g. Cantonese)
	whisper    string // Whisper / Groq / Mistral / whisper.cpp / custom code
	elevenlabs string // ElevenLabs Scribe code (ISO 639-1 or ISO 639-3)
	qwen       string // DashScope qwen3-asr-flash asr_options.language (empty if unsupported)
	ling       string // Ant Ling Ming-3.0-asr-tiny language hint (empty if unsupported)
	locale     string // BCP-47 locale for offline system speech recognizers
	aliases    []string
}

// recognitionCatalog lists the 30 languages supported by the built-in
// Qwen3-ASR model. The first five are shown first in this order; the rest are
// sorted by their localized name in RecognitionLanguages.
var recognitionCatalog = []recognitionLang{
	// Common five (fixed order).
	{id: "Chinese", label: "中文", common: true, iso1: "zh", whisper: "zh", elevenlabs: "zh", qwen: "zh", ling: "zh", locale: "zh-CN", aliases: []string{"zh", "cn", "cmn", "zho"}},
	{id: "English", label: "英文", common: true, iso1: "en", whisper: "en", elevenlabs: "en", qwen: "en", ling: "en", locale: "en-US", aliases: []string{"en", "eng"}},
	{id: "Cantonese", label: "粤语", common: true, iso1: "", whisper: "yue", elevenlabs: "yue", qwen: "yue", ling: "", locale: "zh-HK", aliases: []string{"yue"}},
	{id: "Japanese", label: "日语", common: true, iso1: "ja", whisper: "ja", elevenlabs: "ja", qwen: "ja", ling: "", locale: "ja-JP", aliases: []string{"ja", "jp", "jpn"}},
	{id: "Korean", label: "韩语", common: true, iso1: "ko", whisper: "ko", elevenlabs: "ko", qwen: "ko", ling: "", locale: "ko-KR", aliases: []string{"ko", "kr", "kor"}},

	// Remaining 25 languages from Qwen3-ASR's support_languages.
	{id: "Arabic", label: "阿拉伯语", iso1: "ar", whisper: "ar", elevenlabs: "ar", qwen: "ar", locale: "ar-SA", aliases: []string{"ar", "ara"}},
	{id: "Czech", label: "捷克语", iso1: "cs", whisper: "cs", elevenlabs: "cs", qwen: "cs", locale: "cs-CZ", aliases: []string{"cs", "ces", "cze"}},
	{id: "Danish", label: "丹麦语", iso1: "da", whisper: "da", elevenlabs: "da", qwen: "da", locale: "da-DK", aliases: []string{"da", "dan"}},
	{id: "Dutch", label: "荷兰语", iso1: "nl", whisper: "nl", elevenlabs: "nl", qwen: "", locale: "nl-NL", aliases: []string{"nl", "nld", "dut"}},
	{id: "Filipino", label: "菲律宾语", iso1: "tl", whisper: "tl", elevenlabs: "fil", qwen: "fil", locale: "fil-PH", aliases: []string{"fil", "tl", "tagalog"}},
	{id: "Finnish", label: "芬兰语", iso1: "fi", whisper: "fi", elevenlabs: "fi", qwen: "fi", locale: "fi-FI", aliases: []string{"fi", "fin"}},
	{id: "French", label: "法语", iso1: "fr", whisper: "fr", elevenlabs: "fr", qwen: "fr", locale: "fr-FR", aliases: []string{"fr", "fra", "fre"}},
	{id: "German", label: "德语", iso1: "de", whisper: "de", elevenlabs: "de", qwen: "de", locale: "de-DE", aliases: []string{"de", "deu", "ger"}},
	{id: "Greek", label: "希腊语", iso1: "el", whisper: "el", elevenlabs: "el", qwen: "", locale: "el-GR", aliases: []string{"el", "ell", "gre"}},
	{id: "Hindi", label: "印地语", iso1: "hi", whisper: "hi", elevenlabs: "hi", qwen: "hi", locale: "hi-IN", aliases: []string{"hi", "hin"}},
	{id: "Hungarian", label: "匈牙利语", iso1: "hu", whisper: "hu", elevenlabs: "hu", qwen: "", locale: "hu-HU", aliases: []string{"hu", "hun"}},
	{id: "Indonesian", label: "印尼语", iso1: "id", whisper: "id", elevenlabs: "id", qwen: "id", locale: "id-ID", aliases: []string{"id", "ind"}},
	{id: "Italian", label: "意大利语", iso1: "it", whisper: "it", elevenlabs: "it", qwen: "it", locale: "it-IT", aliases: []string{"it", "ita"}},
	{id: "Macedonian", label: "马其顿语", iso1: "mk", whisper: "mk", elevenlabs: "mk", qwen: "", locale: "mk-MK", aliases: []string{"mk", "mkd", "mac"}},
	{id: "Malay", label: "马来语", iso1: "ms", whisper: "ms", elevenlabs: "ms", qwen: "ms", locale: "ms-MY", aliases: []string{"ms", "msa", "may"}},
	{id: "Persian", label: "波斯语", iso1: "fa", whisper: "fa", elevenlabs: "fa", qwen: "", locale: "fa-IR", aliases: []string{"fa", "fas", "per", "farsi"}},
	{id: "Polish", label: "波兰语", iso1: "pl", whisper: "pl", elevenlabs: "pl", qwen: "pl", locale: "pl-PL", aliases: []string{"pl", "pol"}},
	{id: "Portuguese", label: "葡萄牙语", iso1: "pt", whisper: "pt", elevenlabs: "pt", qwen: "pt", locale: "pt-BR", aliases: []string{"pt", "por"}},
	{id: "Romanian", label: "罗马尼亚语", iso1: "ro", whisper: "ro", elevenlabs: "ro", qwen: "", locale: "ro-RO", aliases: []string{"ro", "ron", "rum"}},
	{id: "Russian", label: "俄语", iso1: "ru", whisper: "ru", elevenlabs: "ru", qwen: "ru", locale: "ru-RU", aliases: []string{"ru", "rus"}},
	{id: "Spanish", label: "西班牙语", iso1: "es", whisper: "es", elevenlabs: "es", qwen: "es", locale: "es-ES", aliases: []string{"es", "spa"}},
	{id: "Swedish", label: "瑞典语", iso1: "sv", whisper: "sv", elevenlabs: "sv", qwen: "sv", locale: "sv-SE", aliases: []string{"sv", "swe"}},
	{id: "Thai", label: "泰语", iso1: "th", whisper: "th", elevenlabs: "th", qwen: "th", locale: "th-TH", aliases: []string{"th", "tha"}},
	{id: "Turkish", label: "土耳其语", iso1: "tr", whisper: "tr", elevenlabs: "tr", qwen: "tr", locale: "tr-TR", aliases: []string{"tr", "tur"}},
	{id: "Vietnamese", label: "越南语", iso1: "vi", whisper: "vi", elevenlabs: "vi", qwen: "vi", locale: "vi-VN", aliases: []string{"vi", "vie"}},
}

var (
	langByID    = map[string]recognitionLang{}
	langAliases = map[string]string{}
)

func init() {
	for _, l := range recognitionCatalog {
		langByID[l.id] = l
		langAliases[strings.ToLower(l.id)] = l.id
		for _, alias := range l.aliases {
			langAliases[strings.ToLower(alias)] = l.id
		}
		for _, name := range i18n.All(l.label) {
			langAliases[strings.ToLower(name)] = l.id
		}
	}
}

// RecognitionLanguages returns the recognition language choices in display
// order: Auto-detect first, then the five common languages, then the remaining
// languages sorted by localized name.
func RecognitionLanguages() []RecognitionLanguage {
	out := make([]RecognitionLanguage, 0, len(recognitionCatalog)+1)
	out = append(out, RecognitionLanguage{ID: AutoLanguage, Name: tr("自动检测")})
	var rest []RecognitionLanguage
	for _, l := range recognitionCatalog {
		item := RecognitionLanguage{ID: l.id, Name: tr(l.label)}
		if l.common {
			out = append(out, item)
		} else {
			rest = append(rest, item)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		ki, kj := PinyinKey(rest[i].Name), PinyinKey(rest[j].Name)
		if ki != kj {
			return ki < kj
		}
		return rest[i].Name < rest[j].Name
	})
	return append(out, rest...)
}

// LanguageName returns the localized name of a recognition language.
func LanguageName(lang string) string {
	canon := NormalizeLanguage(lang)
	if canon == "" {
		return tr("自动检测")
	}
	if l, ok := langByID[canon]; ok {
		return tr(l.label)
	}
	return canon
}

// NormalizeLanguage turns a language name, code or alias into its canonical
// English name, or "" for automatic detection.
func NormalizeLanguage(v string) string {
	key := pyTrim(v)
	low := strings.ToLower(key)
	switch low {
	case "", "auto", "自动", "自动识别", "自动检测", "auto-detect", "autodetect": // i18n:off
		return ""
	}
	if name, ok := langAliases[low]; ok {
		return name
	}
	// Accept BCP-47 tags such as zh-HK or en-US when provided externally.
	if base, _, ok := strings.Cut(strings.ReplaceAll(low, "_", "-"), "-"); ok {
		if low == "zh-hk" || low == "zh-yue" {
			return "Cantonese"
		}
		if name, ok := langAliases[base]; ok {
			return name
		}
	}
	return key
}

// normalizeLanguage is the internal alias kept for callers inside core.
func normalizeLanguage(v string) string { return NormalizeLanguage(v) }

// CanonicalLanguage turns a language setting into its canonical stored value:
// "auto" for automatic detection, or the canonical English name.
func CanonicalLanguage(v string) string {
	if canon := NormalizeLanguage(v); canon != "" {
		return canon
	}
	return AutoLanguage
}

// isOpenAIGPTTranscribe reports whether an OpenAI model uses the plural
// `languages[]` parameter instead of the singular `language` parameter.
func isOpenAIGPTTranscribe(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return m == "gpt-transcribe" || strings.HasPrefix(m, "gpt-transcribe-")
}

// ASRLanguageParam returns the form/JSON field name and value for a request to
// service a with recognition language lang. It returns ("", "") when no
// language parameter should be sent (auto-detect, or unsupported by a).
func ASRLanguageParam(a ASRSettings, lang string) (field, value string) {
	canon := NormalizeLanguage(lang)
	l, known := langByID[canon]
	switch a.Provider {
	case "", "builtin", "zhipu", "siliconflow":
		return "", ""
	case "omlx":
		if canon == "" {
			return "", ""
		}
		return "language", canon
	case "whispercpp":
		if canon == "" {
			// whisper-server defaults to its startup --language flag ("en")
			// when the field is omitted; "auto" explicitly enables detection.
			return "language", "auto"
		}
		if known && l.whisper != "" {
			return "language", l.whisper
		}
		return "", ""
	case "openai":
		if canon == "" {
			return "", ""
		}
		if isOpenAIGPTTranscribe(ASRModel(a)) {
			if known && l.whisper != "" {
				return "languages[]", l.whisper
			}
			return "", ""
		}
		if known && l.iso1 != "" {
			return "language", l.iso1
		}
		return "", ""
	case "groq", "mistral":
		if canon == "" {
			return "", ""
		}
		if known && l.whisper != "" {
			return "language", l.whisper
		}
		return "", ""
	case "elevenlabs":
		if canon == "" {
			return "", ""
		}
		if known && l.elevenlabs != "" {
			return "language_code", l.elevenlabs
		}
		return "", ""
	case "qwen":
		if canon == "" {
			return "", ""
		}
		if known && l.qwen != "" {
			return "language", l.qwen
		}
		return "", ""
	case "ling":
		if canon == "" {
			return "", ""
		}
		if known && l.ling != "" {
			return "language", l.ling
		}
		return "", ""
	default: // custom OpenAI-compatible gateway
		if canon == "" {
			return "", ""
		}
		if known && l.whisper != "" {
			return "language", l.whisper
		}
		return "language", canon
	}
}

// ASRLanguageSupport reports whether service a honors the selected recognition
// language, and returns a short user-facing notice when it does not.
func ASRLanguageSupport(a ASRSettings, lang string) LanguageSupport {
	canon := NormalizeLanguage(lang)
	switch a.Provider {
	case "":
		return LanguageSupport{Supported: true}
	case "zhipu", "siliconflow":
		if canon == "" {
			return LanguageSupport{AutoOnly: true, Supported: true}
		}
		return LanguageSupport{AutoOnly: true, Supported: false, Note: tr("此服务仅支持自动检测")}
	case "builtin":
		if a.Model == TinyModel && canon != "" && tinyCodes[tinyCode(canon)] == "" {
			return LanguageSupport{Note: tr("轻量模型不支持%s", LanguageName(canon))}
		}
		if canon == "" {
			return LanguageSupport{Supported: true}
		}
		if _, ok := langByID[canon]; ok {
			return LanguageSupport{Supported: true}
		}
		return LanguageSupport{Supported: false, Note: tr("此服务不能指定%s，将自动检测", LanguageName(canon))}
	default:
		if canon == "" {
			return LanguageSupport{Supported: true}
		}
		if field, _ := ASRLanguageParam(a, canon); field != "" {
			return LanguageSupport{Supported: true}
		}
		return LanguageSupport{Supported: false, Note: tr("此服务不能指定%s，将自动检测", LanguageName(canon))}
	}
}

// SystemLocale translates the recording's language, not the UI language.
// An empty identifier requests the OS default for automatic recognition.
func SystemLocale(lang string) string {
	language := NormalizeLanguage(lang)
	if language == "" {
		return ""
	}
	if language == "Chinese" && i18n.Lang() == i18n.Hant {
		return "zh-TW"
	}
	if l, ok := langByID[language]; ok && l.locale != "" {
		return l.locale
	}
	return strings.ReplaceAll(language, "_", "-")
}

// The page's texts in the language the app shows. The code is written in
// Simplified Chinese, and those texts are the keys of the tables Go and the
// page share (internal/i18n). tr`已移到「${name}」` looks up 已移到「{0}」;
// {0|file|files} in a translation is the first when argument 0 is 1. A word
// that means two things says which after @@, which doesn't show.
import { locale, onLocaleChange } from "mygo-runtime";
import en from "../internal/i18n/en.json";
import hant from "../internal/i18n/zh-Hant.json";

export type Lang = "zh-Hans" | "zh-Hant" | "en";
const tag = locale();
export const lang: Lang = tag === "zh-Hans" || tag === "zh-Hant" ? tag : "en";
const table: Record<string, string> = lang === "en" ? en : lang === "zh-Hant" ? hant : {};

document.documentElement.lang = lang;
// Texts are said as modules load too, so another language loads the page again.
onLocaleChange(() => location.reload());

const fill = (s: string, args: unknown[]) => s
  .replace(/\{(\d)\|([^|{}]*)\|([^|{}]*)\}/g, (_, i: string, one: string, many: string) => (String(args[+i]) === "1" ? one : many))
  .replace(/\{(\d)\}/g, (_, i: string) => String(args[+i] ?? ""));

/** A text, or a template with what goes in it, in the language the app shows. */
export function tr(text: string | TemplateStringsArray, ...args: unknown[]): string {
  const key = typeof text === "string" ? text : text.reduce((s, part, i) => s + `{${i - 1}}` + part);
  return fill(table[key] || key.split("@@")[0]!, args);
}

document.title = tr("记得");

/** Sentences one after another: a space between them in English. */
export const sentences = (...xs: (string | false | undefined)[]) => xs.filter(Boolean).join(lang === "en" ? " " : "");

/** A voice without a name yet, 说话人3, in any of the languages; group 1 is its number. */
export const UNNAMED = /^(?:说话人|說話者|Speaker )(\d+)$/;

/** The locale of dates and numbers. */
export const locales = lang === "zh-Hans" ? "zh-CN" : lang === "zh-Hant" ? "zh-TW" : "en";

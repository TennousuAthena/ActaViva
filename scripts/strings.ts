// The app's texts and their translations (internal/i18n). Each text with
// Chinese in it, in Go and in the page, is a key of zh-Hant.json and en.json;
// one that isn't said to the user (a prompt, a voice's old label) has
// "i18n:off" in a comment on its line, or between i18n:off and i18n:on.
//
//   bun scripts/strings.ts           what is missing, unused or wrong
//   bun scripts/strings.ts --todo    the missing ones, as JSON
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { parseSync } from "vite";

const HAN = /[\u3400-\u9fff]/;
const root = join(import.meta.dir, "..");
const texts = new Map<string, string>(); // text → where it is first
const add = (text: string, where: string, said = false) => { if ((HAN.test(text) || said && /[\u3000-\uffef]/.test(text)) && !texts.has(text)) texts.set(text, where); };

/** The lines of a file whose texts aren't the user's. */
function offLines(src: string): Set<number> {
  const off = new Set<number>();
  let inside = false;
  src.split("\n").forEach((line, i) => {
    if (/i18n:on\b/.test(line)) inside = false;
    if (inside || /i18n:off\b/.test(line)) off.add(i + 1);
    if (/^\s*\/\/ i18n:off\b/.test(line)) inside = true;
  });
  return off;
}

function goTexts(file: string) {
  const src = readFileSync(join(root, file), "utf8").replace(/\r\n/g, "\n"), off = offLines(src);
  const token = /\/\/[^\n]*|\/\*[\s\S]*?\*\/|'(?:\\.|[^'\\\n])+'|"(?:\\.|[^"\\\n])*"|`[^`]*`/g;
  for (const m of src.matchAll(token)) {
    const s = m[0], line = src.slice(0, m.index).split("\n").length, said = src.slice(0, m.index).endsWith("tr(");
    if (off.has(line)) continue;
    if (s[0] === "`") add(s.slice(1, -1), `${file}:${line}`, said);
    else if (s[0] === '"') add(JSON.parse(s.replace(/\\x([0-9a-f]{2})/gi, "\\u00$1")), `${file}:${line}`, said);
  }
}

const loose: string[] = []; // texts of the page nobody translates
function pageTexts(file: string) {
  const src = readFileSync(join(root, file), "utf8").replace(/\r\n/g, "\n"), off = offLines(src);
  const lines = [0];
  for (let i = 0; i < src.length; i++) if (src[i] === "\n") lines.push(i + 1);
  const at = (pos: number) => { let n = lines.findIndex(l => l > pos); if (n < 0) n = lines.length; return n; };
  const { program, errors } = parseSync(file, src);
  if (errors.length) throw new Error(`${file}: ${errors[0].message}`);
  const walk = (n: any, said: boolean) => {
    if (!n || typeof n !== "object") return;
    if (Array.isArray(n)) { for (const x of n) walk(x, said); return; }
    const skip = () => off.has(at(n.start));
    if (n.type === "TaggedTemplateExpression" && n.tag.name === "tr") {
      if (!skip()) add(n.quasi.quasis.map((q: any) => q.value.cooked).reduce((s: string, part: string, i: number) => s + `{${i - 1}}` + part), `${file}:${at(n.start)}`);
      walk(n.quasi.expressions, false);
      return;
    }
    if (n.type === "CallExpression" && n.callee.name === "tr") { walk(n.arguments[0], true); walk(n.arguments.slice(1), false); return; }
    if (n.type === "Literal" && typeof n.value === "string" && HAN.test(n.value) && !skip()) {
      if (said) add(n.value, `${file}:${at(n.start)}`); else loose.push(`${file}:${at(n.start)}  ${n.value}`);
    }
    if (n.type === "TemplateElement" && HAN.test(n.value.cooked ?? "") && !skip()) loose.push(`${file}:${at(n.start)}  ${n.value.cooked.trim().slice(0, 60)}`);
    for (const k in n) if (k !== "type" && k !== "start" && k !== "end") walk(n[k], said && n.type !== "CallExpression");
  };
  walk(program, false);
}

const list = (dir: string, end: string) => readdirSync(join(root, dir)).filter(f => f.endsWith(end) && !/_(test|e2e)\.go$/.test(f)).map(f => join(dir, f));
for (const f of [...list("cmd/actaviva", ".go"), ...list("cmd/harmony", ".go"), ...list("internal/core", ".go"), ...list("modules/speech", ".go"), ...list("modules/media", ".go"), ...list("modules/recorder", ".go")]) goTexts(f);
for (const f of list("src", ".ts")) if (f !== "src/mygo.ts") pageTexts(f);

const holes = (s: string) => [...s.replace(/\{(\d)\|[^|{}]*\|[^|{}]*\}/g, "").matchAll(/%%|%(?:\[\d+\])?[-+0#]*[\d.]*[a-zA-Z]|\{\d\}/g)].map(m => m[0]).filter(h => h !== "%%");
let wrong = 0;
const say = (title: string, items: string[]) => { if (items.length) { wrong += items.length; console.log(`${title} (${items.length})\n  ${items.join("\n  ")}`); } };
const todo: Record<string, string[]> = {};
for (const lang of ["zh-Hant", "en"]) {
  const table: Record<string, string> = JSON.parse(readFileSync(join(root, `internal/i18n/${lang}.json`), "utf8"));
  todo[lang] = [...texts.keys()].filter(t => !table[t]);
  if (process.argv.includes("--todo")) continue;
  say(`${lang}: not translated`, todo[lang].map(t => `${texts.get(t)}  ${JSON.stringify(t)}`));
  say(`${lang}: not used`, Object.keys(table).filter(t => !texts.has(t)));
  // A Go format's verbs keep their order, unless they are numbered; the page's
  // {0} may move, and none may be lost.
  say(`${lang}: other holes`, Object.entries(table).filter(([k, v]) => {
    const a = holes(k), b = holes(v), numbered = b.some(h => h.includes("["));
    const plain = (h: string) => h.replace(/\[\d+\]/, "");
    return numbered || a.some(h => h[0] === "{") ? a.map(plain).sort().join() !== b.map(plain).sort().join() : a.join() !== b.join();
  }).map(([k, v]) => `${JSON.stringify(k)} → ${JSON.stringify(v)}`));
  if (lang === "en") say("en: Chinese left", Object.entries(table).filter(([, v]) => HAN.test(v)).map(([k, v]) => `${k} → ${v}`));
}
if (process.argv.includes("--todo")) console.log(JSON.stringify([...texts].map(([text, where]) => ({ text, where })), null, 1));
else {
  say("page: said without tr", loose);
  console.log(wrong ? `${wrong} to look at, ${texts.size} texts` : `${texts.size} texts in three languages`);
  process.exit(wrong ? 1 : 0);
}

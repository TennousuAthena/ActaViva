// A missing space is common between adjacent ASR segments. Explicit
// spaces and punctuation on the right already supply their own boundary.
const word = (s: string) => /[\p{L}\p{N}]/u.test(s) && !/[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]/u.test(s);
export function separator(left = "", right = ""): string {
  const a = Array.from(left).at(-1) || "", b = Array.from(right)[0] || "";
  return a && word(b) && (word(a) || ".,!?:;)]”".includes(a)) ? " " : "";
}

export function textOf(lines: { text: string }[]) {
  return lines.map((l, i) => separator(lines[i - 1]?.text, l.text) + l.text).join("");
}

// Keep the actual boundary, including a selection made up of whitespace.
// Backspace can then put the text back exactly, even in the middle of a word.
export function splitText(text: string, start: number, end: number) {
  const cut = text.slice(start, end).trim() ? start : end;
  return [text.slice(0, cut), text.slice(end)] as const;
}

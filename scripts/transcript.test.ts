import { expect, test } from "bun:test";
import { splitText, textOf } from "../src/transcript";

test("split then join preserves every caret boundary", () => {
  for (const text of ["sapphire milestone", "中文 English，继续。", "今天开会", "don't split  twice", "10:30 a.m."]) {
    for (let i = 1; i < text.length; i++) expect(splitText(text, i, i).join("")).toBe(text);
  }
  expect(splitText("sapphire milestone", 8, 9).join("")).toBe("sapphire milestone");
});

test("rendered paragraphs keep English words apart and Chinese punctuation together", () => {
  const parts = ["checklist.", "The", "designs", ",", "ready!", "明天", "见", "。", "Test ", "case"];
  expect(textOf(parts.map(text => ({ text })))).toBe("checklist. The designs, ready!明天见。Test case");
});

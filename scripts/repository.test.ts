import { expect, test } from "bun:test";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { join, posix } from "node:path";

const root = join(import.meta.dir, "..");
const read = (path: string) => readFileSync(join(root, path), "utf8");
const files = new Set(execFileSync("git", ["ls-files", "--cached", "--others", "--exclude-standard", "-z"],
  { cwd: root, encoding: "utf8" }).split("\0").filter(path => path && existsSync(join(root, path))));

test("relative links point to files or directories in the repository", () => {
  const targets = new Set(files);
  for (const file of files) {
    for (let dir = posix.dirname(file); dir !== "."; dir = posix.dirname(dir)) targets.add(dir);
  }
  const broken: string[] = [];
  for (const file of files) {
    if (!file.endsWith(".md")) continue;
    const links = read(file).matchAll(/(?:\]\(|\b(?:href|src)=")(?![a-z]+:|#)([^\s)"#?]+)/gi);
    for (const [, target] of links) {
      const path = posix.join(posix.dirname(file), decodeURIComponent(target!)).replace(/\/$/, "");
      if (!targets.has(path)) broken.push(file + " → " + target);
    }
  }
  expect(broken).toEqual([]);
});

function resources(folder: string, kind: "string" | "color", locales: string[]) {
  const base = new Map<string, string>();
  for (const locale of locales) {
    const file = folder + "/resources/" + locale + "/element/" + kind + ".json";
    const rows: { name: string; value: string }[] = JSON.parse(read(file))[kind];
    const values = new Map(rows.map(({ name, value }) => [name, value]));
    expect(values.size, file + " has duplicate names").toBe(rows.length);
    for (const [name, value] of values) {
      expect(value.trim(), file + " / " + name).not.toBe("");
      if (locale === "base") base.set(name, value);
    }
    expect([...values.keys()].sort(), file).toEqual([...base.keys()].sort());
    const placeholders = (s: string) => (s.match(/%(?:\d+\$)?[sdf]/g) ?? []).sort();
    for (const [name, value] of values) {
      expect(placeholders(value), file + " / " + name).toEqual(placeholders(base.get(name)!));
    }
  }
  return [...base.keys()];
}

test("HarmonyOS strings, placeholders and colors match the resources used by ArkUI", () => {
  const entry = "harmony/entry/src/main";
  const strings = [...resources(entry, "string", ["base", "en", "zh_TW"]),
    ...resources("harmony/AppScope", "string", ["base", "zh", "zh_Hant"])];
  const colors = resources(entry, "color", ["base", "dark"]);
  const refs = new Set<string>();
  for (const file of files) {
    if (!file.startsWith(entry + "/") || !(file.endsWith(".ets") || file.endsWith("/module.json5"))) continue;
    for (const [, kind, name] of read(file).matchAll(/(?:app\.|\$)(string|color)[.:](\w+)/g)) refs.add(kind + "." + name);
  }
  expect([...refs].sort()).toEqual([...strings.map(k => "string." + k), ...colors.map(k => "color." + k)].sort());
});

test("the offline license list covers every downloadable Qwen ASR model", () => {
  const catalog = read("modules/speech/swift/Sources/Speech/Models.swift");
  const ids = [...catalog.matchAll(/= asr\("([^"]+)"/g)].map(m => m[1]!);
  expect(ids.length).toBeGreaterThan(0);
  const notices = read("resources/licenses.txt");
  expect(notices).toContain(read("licenses/Apache-2.0.txt").trim());
  for (const id of ids) {
    expect(notices).toContain("https://huggingface.co/" + id);
    expect(read("THIRD_PARTY_NOTICES.md")).toContain(id);
  }
  const speechCommit = "1318a06ac39b401b565f8877d48408e49c8f0c41";
  expect(read("modules/speech/swift/Package.swift")).toContain(speechCommit);
  for (const file of ["THIRD_PARTY_NOTICES.md", "resources/licenses.txt"]) {
    expect(read(file)).toContain(speechCommit);
    expect(read(file)).toContain("autoreleasepool");
  }
  expect(read("ios/speech.sh")).toContain("Community1*.swift");
});

test("TinyASR ships a pinned local Rust runtime and the model credits", () => {
  const runtime = "c2e03f26442ab2e4b9e14c3919a85eede2f86d84";
  const revision = "0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239";
  const manifest = JSON.parse(read("modules/tinyasr/mygo-plugin.json"));
  expect(manifest.libraries).toEqual([{ name: "tinyasr", build: { cargo: "./rust", args: ["--locked", "--offline"] } }]);
  expect(read("modules/tinyasr/rust/Cargo.lock")).not.toContain("source =");
  expect(read("modules/tinyasr/rust/Cargo.toml")).toContain('license = "Apache-2.0"');
  expect(read("internal/core/tiny_packs.go")).toContain(revision);
  for (const file of ["THIRD_PARTY_NOTICES.md", "resources/licenses.txt"]) {
    for (const credit of [runtime, revision, "Units::Char", "Silero VAD", "YODAS v3", "CC BY 3.0"]) expect(read(file)).toContain(credit);
  }
  expect(read("resources/licenses.txt")).toContain(read("licenses/silero-vad/LICENSE").trim());
});

test("HarmonyOS app configuration follows system font size", () => {
  const app = JSON.parse(read("harmony/AppScope/app.json5")).app;
  expect(app.configuration).toBe("$profile:configuration");
  const cfg = JSON.parse(read("harmony/AppScope/resources/base/profile/configuration.json")).configuration;
  expect(cfg.fontSizeScale).toBe("followSystem");
  expect(["1.15", "1.3", "1.45", "1.75", "2", "3.2"]).toContain(cfg.fontSizeMaxScale);
  expect(cfg.fontSizeMaxScale).toBe("2");
  for (const file of files) {
    if (file.startsWith("harmony/entry/src/main/ets/") && file.endsWith(".ets")) {
      expect(read(file), file + " should not keep simulated 3.2 maxFontScale fallback").not.toMatch(/maxFontScale\([^)]*3\.2/);
    }
  }
});

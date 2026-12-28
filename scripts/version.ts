// Keep the packagers, About, MCP and the CLI on one Pride Versioning number.
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";

const fields = ["proud", "default", "shame"];
export function bump(version: string, field = "shame"): string {
  const index = fields.indexOf(field.toLowerCase());
  const parts = version.split(".").map(Number);
  if (index < 0 || parts.length !== 3 || parts.join(".") !== version ||
      parts.some(n => !Number.isSafeInteger(n) || n < 0 || n >= Number.MAX_SAFE_INTEGER)) {
    throw new Error("Expected PROUD.DEFAULT.SHAME and proud, default or shame");
  }
  return parts.map((n, i) => i < index ? n : i === index ? n + 1 : 0).join(".");
}

export function versionSources() {
  const files: [string, RegExp][] = [
    ["internal/core/about.go", /const Version = "([^"]+)"/],
    ["mygo.config.ts", /version: "([^"]+)"/],
    ["harmony/AppScope/app.json5", /"versionName":\s*"([^"]+)"/],
    ["harmony/entry/oh-package.json5", /"version":\s*"([^"]+)"/],
    ["harmony/entry/src/main/cpp/types/libactaviva/oh-package.json5", /"version":\s*"([^"]+)"/],
  ];
  const sources = files.map(([file, re]) => {
    const text = readFileSync(file, "utf8");
    const version = text.match(re)?.[1];
    if (!version) throw new Error(`Missing version in ${file}`);
    return { file, text, version, re };
  });
  const current = sources[0]!.version;
  if (sources.some(s => s.version !== current)) throw new Error("Platform versions disagree");
  return sources;
}

function main(action: string, arg?: string) {
  const sources = versionSources();
  const current = sources[0]!.version;
  if (action === "release") {
    // Never trust a free-form tag as linker input.
    const git = (...args: string[]) => execFileSync("git", args, { encoding: "utf8" }).trim();
    if (!/^\d+\.\d+\.\d+$/.test(current) || arg !== "v" + current || git("status", "--porcelain") ||
        git("rev-parse", "HEAD") !== git("rev-parse", "--verify", `refs/tags/${arg}^{commit}`)) {
      throw new Error("Release requires a clean checkout of v" + current);
    }
    console.log("-X actaviva/internal/core.releaseTag=" + arg);
    return;
  }
  if (action !== "bump") throw new Error("Use bun run bump");
  if (arg && arg.toLowerCase() !== "shame" && process.argv[4] !== "--explicit") {
    throw new Error("Only the last segment advances automatically. Use proud or default with --explicit only on request.");
  }
  const next = bump(current, arg);
  const [proud, normal, shame] = next.split(".").map(Number);
  const edits = sources.map(({ file, text, re }) => {
    let out = text.replace(re, match => match.replace(current, next));
    if (file.endsWith("/app.json5")) {
      // The OS needs a strictly increasing integer even after a long run of fixes.
      const code = Math.max(JSON.parse(text).app.versionCode + 1, proud! * 10000 + normal! * 100 + shame!);
      if (!Number.isSafeInteger(code) || code > 2147483647) throw new Error("Invalid HarmonyOS versionCode");
      out = out.replace(/("versionCode":\s*)\d+/, (_, key) => key + code);
      if (JSON.parse(out).app.versionCode !== code) throw new Error("Missing HarmonyOS versionCode");
    }
    return { file, out };
  });
  for (const { file, out } of edits) writeFileSync(file, out);
  console.log(`${current} → ${next}`);
}

if (import.meta.main) main(process.argv[2] || "", process.argv[3]);

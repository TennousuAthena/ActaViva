// Collects license texts for bundled components and optional models into
// resources/licenses.txt, which ships in it (THIRD_PARTY_NOTICES.md lists
// them). Run it after changing dependencies, once the speech module was
// built: bun run licenses
import { execSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const wanted = /^(un)?licen[sc]e|^copying|^notice|^ofl/i;

/** The license files of a directory. */
function texts(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).filter((f) => f.isFile() && wanted.test(f.name)).map((f) => f.name).sort()
    .map((f) => readFileSync(join(dir, f), "utf8").replace(/\r\n/g, "\n").trim());
}

const found: { name: string; text: string[] }[] = [];
const add = (name: string, dir: string) => {
  const text = existsSync(dir) ? texts(dir) : [];
  // A package may only name its license.
  const about = join(dir, "package.json");
  if (!text.length && existsSync(about)) {
    const p = JSON.parse(readFileSync(about, "utf8"));
    const repo = typeof p.repository === "string" ? p.repository : p.repository?.url;
    if (p.license) text.push(`${p.name}: ${p.license}, by ${p.author?.name || p.author || "its authors"} (${p.homepage || repo}). The package has no license file.`);
  }
  if (!text.length) throw new Error(`no license text for ${name} in ${dir}`);
  found.push({ name, text });
};

// The optional model files are downloaded separately on supported devices.
// Put their credit and full license first, sharing the text with dependencies.
const models = ["0.6B", "1.7B"];
const modelNotice = [
  `TinyASR and TinyLID · Apache-2.0
Runtime by dkaraush and contributors, vendored from https://github.com/dkaraush/tinyasr/tree/c2e03f26442ab2e4b9e14c3919a85eede2f86d84
Optional weights from TelegramMessenger: https://huggingface.co/TelegramMessenger/TinyASR/tree/0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239
ActaViva changes: desktop cdylib and macOS linking, Units::Char timestamps for ja and yue, Silero frame probabilities for external segmentation.
Silero VAD · Silero Team · MIT · https://github.com/snakers4/silero-vad
Primary training data credited by the model card: YODAS v3 by ESPnet (CC BY 3.0, https://creativecommons.org/licenses/by/3.0/). See https://huggingface.co/datasets/espnet/yodas3 for per-source attribution. ActaViva does not distribute the dataset.
`,
  "Qwen3-ASR · Apache-2.0",
  "ActaViva for macOS and iOS · Optional transcription models downloaded on demand",
  "",
  "Original models by the Qwen team, Alibaba Cloud",
  ...models.map(size => "https://huggingface.co/Qwen/Qwen3-ASR-" + size),
  "",
  "iOS Core ML conversion by aufklarer (0.6B, tokenizer from the 4-bit repository)",
  "https://huggingface.co/aufklarer/Qwen3-ASR-CoreML",
  "",
  "MLX conversions by aufklarer (4-bit downloads, 8-bit for existing settings)",
  ...[4, 8].flatMap(bits => models.map(size => "https://huggingface.co/aufklarer/Qwen3-ASR-" + size + "-MLX-" + bits + "bit")),
  "",
  "speech-swift (vendored Community-1 Core ML diarization and CAM++ files) · Apache-2.0",
  "https://github.com/soniqo/speech-swift/tree/1318a06ac39b401b565f8877d48408e49c8f0c41",
  "ActaViva changes: autoreleasepool around Community-1 Core ML MLMultiArray inputs/outputs (shared by macOS and iOS) and standalone CAM++ without CosyVoiceTTS.",
].join("\n");
found.push({ name: "Qwen3-ASR (originals, MLX and Core ML conversions)", text: [readFileSync("licenses/Apache-2.0.txt", "utf8").trim()] });

add("TinyASR and TinyLID (runtime and weights)", "modules/tinyasr/rust");
add("Silero VAD", "licenses/silero-vad");

// The page: package.json's dependencies are what it bundles.
const pkg = JSON.parse(readFileSync("package.json", "utf8"));
for (const name of Object.keys(pkg.dependencies)) {
  // LobeHub's npm archive omits its license. Keep the upstream text with the logo notices.
  add(name, name === "@lobehub/icons-static-svg" ? "licenses/lobe-icons" : join("node_modules", name));
}
add("magpie logo (github.com/yetone/magpie)", "licenses/magpie");

// Go: the modules the program links.
const mods = execSync(`go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/actaviva`, { encoding: "utf8", env: { ...process.env, CGO_ENABLED: "0" } });
for (const line of [...new Set(mods.trim().split("\n"))].filter(Boolean).sort()) {
  const [path, dir] = line.split(" ") as [string, string];
  add(path, dir);
}

// Mobile clients and HarmonyOS link SQLite directly.
found.push({ name: "AndroidX (Activity, Compose, Material 3), Guava ListenableFuture, Kotlin, kotlinx.coroutines, kotlinx.serialization and JetBrains annotations", text: [readFileSync("licenses/Apache-2.0.txt", "utf8").trim()] });
const sqlite = "github.com/mattn/go-sqlite3";
add(sqlite, execSync(`go list -m -f '{{.Dir}}' ${sqlite}`, { encoding: "utf8" }).trim());

// Swift: the packages linked into the speech engine.
const checkouts = ["modules/speech/swift/.build/checkouts", "modules/speech/swift/.build/mygo-debug/checkouts", "build/mobile/Speech/.build/checkouts"].find((d) => existsSync(d));
if (!checkouts) throw new Error("build the speech module first: ./node_modules/.bin/mygo native check modules/speech");
for (const name of ["speech-swift", "mlx-swift", "swift-transformers", "swift-huggingface", "swift-jinja", "swift-collections", "swift-numerics", "swift-crypto", "eventsource", "yyjson"])
  add(name, join(checkouts, name));
for (const name of ["mlx", "mlx-c", "metal-cpp", "fmt", "json"]) add(`${name} (in mlx-swift)`, join(checkouts, "mlx-swift/Source/Cmlx", name));

// Components under the very same text share it.
const byText = new Map<string, string[]>();
for (const f of found) for (const t of f.text) byText.set(t, [...(byText.get(t) || []), f.name]);
const rule = "=".repeat(68);
writeFileSync("resources/licenses.txt", modelNotice + "\n\n" +
  [...byText].map(([text, names]) => `${rule}\n${names.join("\n")}\n${rule}\n\n${text}\n`).join("\n"));
console.log(`${found.length} components, ${byText.size} texts`);

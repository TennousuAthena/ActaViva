// Collects the license texts of what the app bundles into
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

// The page: package.json's dependencies are what it bundles.
const pkg = JSON.parse(readFileSync("package.json", "utf8"));
for (const name of Object.keys(pkg.dependencies)) add(name, join("node_modules", name));

// Go: the modules the program links.
const mods = execSync(`go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/actaviva`, { encoding: "utf8", env: { ...process.env, CGO_ENABLED: "0" } });
for (const line of [...new Set(mods.trim().split("\n"))].filter(Boolean).sort()) {
  const [path, dir] = line.split(" ") as [string, string];
  add(path, dir);
}

// HarmonyOS links its own SQLite instead of MyGo's desktop plugin.
const sqlite = "github.com/mattn/go-sqlite3";
add(sqlite, execSync(`go list -m -f '{{.Dir}}' ${sqlite}`, { encoding: "utf8" }).trim());

// Swift: the packages linked into the speech engine.
const checkouts = ["modules/speech/swift/.build/checkouts", "modules/speech/swift/.build/mygo-debug/checkouts"].find((d) => existsSync(d));
if (!checkouts) throw new Error("build the speech module first: ./node_modules/.bin/mygo native check modules/speech");
for (const name of ["speech-swift", "mlx-swift", "swift-transformers", "swift-huggingface", "swift-jinja", "swift-collections", "swift-numerics", "swift-crypto", "eventsource", "yyjson"])
  add(name, join(checkouts, name));
for (const name of ["mlx", "mlx-c", "metal-cpp", "fmt", "json"]) add(`${name} (in mlx-swift)`, join(checkouts, "mlx-swift/Source/Cmlx", name));

// Components under the very same text share it.
const byText = new Map<string, string[]>();
for (const f of found) for (const t of f.text) byText.set(t, [...(byText.get(t) || []), f.name]);
const rule = "=".repeat(78);
writeFileSync("resources/licenses.txt", "The components ActaViva bundles, and their licenses.\n\n" +
  [...byText].map(([text, names]) => `${rule}\n${names.join("\n")}\n${rule}\n\n${text}\n`).join("\n"));
console.log(`${found.length} components, ${byText.size} texts`);

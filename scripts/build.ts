// MyGo has no Debian maintainer-script hook. Finish only the DEBs just built,
// leaving the signed update archives and every other package untouched.
import { execFileSync } from "node:child_process";
import { appendFileSync, chmodSync, constants, copyFileSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createHash } from "node:crypto";

const args = process.argv.slice(2);
function option(name: string, fallback: string) {
  const i = args.findLastIndex(arg => new RegExp("^-{1,2}" + name + "(?:=|$)").test(arg));
  if (i < 0) return fallback;
  return args[i].includes("=") ? args[i].slice(args[i].indexOf("=") + 1) : args[i + 1];
}
const host = process.platform + "/" + (process.arch === "x64" ? "amd64" : process.arch);
const targets = option("platform", host).split(",").filter(p => p.startsWith("linux/"));
if (targets.length && !Bun.which("dpkg-deb")) throw new Error("Building Linux packages requires dpkg-deb (dpkg)");
execFileSync("mygo", ["build", ...args], { stdio: "inherit" });
for (const target of targets) {
  const dir = join(option("o", "build"), target.replace("/", "-"));
  const debs = readdirSync(dir).filter(s => s.endsWith(".deb"));
  if (debs.length !== 1) throw new Error("Expected one Debian package in " + dir);
  const file = join(dir, debs[0]);
  const work = mkdtempSync(join(dir, ".deb-"));
  try {
    const root = join(work, "package");
    execFileSync("dpkg-deb", ["--raw-extract", file, root]);
    const metadata = join(root, "DEBIAN");
    for (const script of ["postinst", "prerm"]) {
      const dest = join(metadata, script);
      copyFileSync(join(import.meta.dir, "debian", script), dest, constants.COPYFILE_EXCL);
      chmodSync(dest, 0o755);
    }
    const path = "usr/share/actaviva/actaviva-webkit";
    mkdirSync(join(root, "usr/share/actaviva"));
    const profile = readFileSync(join(import.meta.dir, "debian", "actaviva-webkit"));
    writeFileSync(join(root, path), profile, { mode: 0o644 });
    appendFileSync(join(metadata, "md5sums"), createHash("md5").update(profile).digest("hex") + "  " + path + "\n");
    const control = join(metadata, "control");
    writeFileSync(control, readFileSync(control, "utf8").replace(/^Installed-Size: (\d+)$/m,
      (_, kb) => "Installed-Size: " + (Number(kb) + Math.ceil(profile.length / 1024))));
    const output = join(work, "actaviva.deb");
    execFileSync("dpkg-deb", ["--build", "--root-owner-group", "-Zgzip", root, output], { stdio: "inherit" });
    renameSync(output, file);
  } finally { rmSync(work, { recursive: true, force: true }); }
}

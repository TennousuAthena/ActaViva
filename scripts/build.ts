// MyGo has no Debian maintainer-script hook or unified installer naming. Finish
// DEBs and rename installers to ActaViva-<version>-<os>-<arch>[-<type>].<ext>,
// leaving signed update archives and manifests' signatures intact.
import { execFileSync } from "node:child_process";
import { appendFileSync, chmodSync, constants, copyFileSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createHash } from "node:crypto";
import { renameTargetInstallers, rewriteChecksumsFile } from "./naming";
import { buildPortableZip } from "./portable";

const args = process.argv.slice(2);
function option(name: string, fallback: string) {
  const i = args.findLastIndex(arg => new RegExp("^-{1,2}" + name + "(?:=|$)").test(arg));
  if (i < 0) return fallback;
  return args[i].includes("=") ? args[i].slice(args[i].indexOf("=") + 1) : args[i + 1];
}
const goos = process.platform === "win32" ? "windows" : process.platform;
const host = goos + "/" + (process.arch === "x64" ? "amd64" : process.arch);
const allTargets = option("platform", host).split(",").filter(Boolean);
const linuxTargets = allTargets.filter(p => p.startsWith("linux/"));
if (linuxTargets.length && !Bun.which("dpkg-deb")) throw new Error("Building Linux packages requires dpkg-deb (dpkg)");
const version = readFileSync(join(import.meta.dir, "../internal/core/about.go"), "utf8").match(/const Version = "([^"]+)"/)?.[1];
if (!version) throw new Error("Unable to read core.Version from internal/core/about.go");

execFileSync("mygo", ["build", ...args], { stdio: "inherit" });

const outRoot = option("o", "build");
for (const target of linuxTargets) {
  const dir = join(outRoot, target.replace("/", "-"));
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

const allRenamed = new Map<string, string>();
for (const target of allTargets) {
  const dir = join(outRoot, target.replace("/", "-"));
  for (const [prev, next] of renameTargetInstallers(dir, target, version)) {
    allRenamed.set(prev, next);
  }
  if (target.startsWith("windows/")) {
    buildPortableZip(dir, target.split("/")[1]!, version);
  }
}
rewriteChecksumsFile(join(outRoot, "SHA256SUMS"), allRenamed);

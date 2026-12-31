import { existsSync, readdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";

export type PlatformOS = "macos" | "windows" | "linux" | "harmonyos";
export type PlatformArch = "x64" | "arm64";

export function archLabel(goarch: string): PlatformArch {
  if (goarch === "amd64" || goarch === "x64" || goarch === "x86_64") return "x64";
  if (goarch === "arm64" || goarch === "aarch64") return "arm64";
  throw new Error("Unsupported architecture: " + goarch);
}

export function osLabel(goos: string): PlatformOS {
  switch (goos) {
    case "darwin":
    case "macos":
      return "macos";
    case "windows":
      return "windows";
    case "linux":
      return "linux";
    case "harmonyos":
      return "harmonyos";
    default:
      throw new Error("Unsupported OS: " + goos);
  }
}

export function installerName(version: string, os: PlatformOS, arch: PlatformArch, ext: string, kind?: string): string {
  return `ActaViva-${version}-${os}-${arch}${kind ? "-" + kind : ""}.${ext}`;
}

/**
 * Renames MyGo's packaged installers in one platform directory to the unified
 * ActaViva-<version>-<os>-<arch>[-<type>].<ext> scheme without touching MyGo's
 * signed update manifests (update-*.json) or update archives (*.tar.gz).
 * When a Linux AppImage is renamed and update-linux-<goarch>.json exists,
 * updates only its appImage.url basename (MyGo's signature2 signs {App, Kind,
 * Target, Version, SHA256}, not the filename or URL).
 */
export function renameTargetInstallers(dir: string, target: string, version: string): Map<string, string> {
  const renamed = new Map<string, string>();
  if (!existsSync(dir)) return renamed;
  const [goos, goarch] = target.split("/");
  if (!goos || !goarch) return renamed;
  const os = osLabel(goos);
  const arch = archLabel(goarch);
  const files = readdirSync(dir);

  const renameOne = (match: (name: string) => boolean, next: string) => {
    const found = files.filter(match);
    if (found.length === 0) return;
    if (found.length > 1) throw new Error(`Expected at most one ${next} candidate in ${dir}, found ${found.join(", ")}`);
    const prev = found[0]!;
    if (prev !== next) {
      renameSync(join(dir, prev), join(dir, next));
      renamed.set(prev, next);
    }
  };

  if (os === "macos") {
    renameOne(f => f.endsWith(".dmg"), installerName(version, "macos", arch, "dmg"));
  } else if (os === "linux") {
    renameOne(f => f.endsWith(".deb"), installerName(version, "linux", arch, "deb"));
    renameOne(f => f.endsWith(".rpm"), installerName(version, "linux", arch, "rpm"));
    const appImageNext = installerName(version, "linux", arch, "AppImage");
    renameOne(f => f.endsWith(".AppImage"), appImageNext);
    const prevAppImage = [...renamed.entries()].find(([, v]) => v === appImageNext)?.[0];
    if (prevAppImage) {
      rewriteAppImageManifest(join(dir, `update-linux-${goarch}.json`), prevAppImage, appImageNext);
    }
  }
  return renamed;
}

export function rewriteAppImageManifest(manifestPath: string, oldName: string, newName: string): boolean {
  if (!existsSync(manifestPath)) return false;
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8")) as {
    appImage?: { url?: string };
  };
  const current = manifest.appImage?.url;
  if (!current || !current.endsWith("/" + oldName)) return false;
  manifest.appImage!.url = current.slice(0, -oldName.length) + newName;
  writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + "\n");
  return true;
}

export function rewriteChecksumsFile(checksumsPath: string, renamed: Map<string, string>): void {
  if (!renamed.size || !existsSync(checksumsPath)) return;
  const lines = readFileSync(checksumsPath, "utf8").split("\n").map(line => {
    for (const [prev, next] of renamed) {
      if (line.endsWith("/" + prev)) return line.slice(0, -prev.length) + next;
      if (line.endsWith("  " + prev)) return line.slice(0, -prev.length) + next;
    }
    return line;
  });
  writeFileSync(checksumsPath, lines.join("\n"));
}

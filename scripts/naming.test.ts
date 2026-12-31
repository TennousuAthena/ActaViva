import { expect, test } from "bun:test";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { installerName, renameTargetInstallers, rewriteChecksumsFile } from "./naming";

test("unified installer naming uses lowercase OS and x64/arm64", () => {
  expect(installerName("0.9.1", "macos", "arm64", "dmg")).toBe("ActaViva-0.9.1-macos-arm64.dmg");
  expect(installerName("0.9.1", "windows", "x64", "msi")).toBe("ActaViva-0.9.1-windows-x64.msi");
  expect(installerName("0.9.1", "windows", "arm64", "zip", "portable")).toBe("ActaViva-0.9.1-windows-arm64-portable.zip");
  expect(installerName("0.9.1", "linux", "x64", "deb")).toBe("ActaViva-0.9.1-linux-x64.deb");
  expect(installerName("0.9.1", "linux", "arm64", "AppImage")).toBe("ActaViva-0.9.1-linux-arm64.AppImage");
  expect(installerName("0.9.2", "harmonyos", "arm64", "hap", "unsigned")).toBe("ActaViva-0.9.2-harmonyos-arm64-unsigned.hap");
});

test("renaming Linux outputs updates AppImage manifest URL and checksums without touching tar.gz or signatures", () => {
  const root = mkdtempSync(join(tmpdir(), "actaviva-naming-"));
  try {
    writeFileSync(join(root, "actaviva_0.9.1_amd64.deb"), "deb");
    writeFileSync(join(root, "actaviva-0.9.1-1.x86_64.rpm"), "rpm");
    writeFileSync(join(root, "actaviva-0.9.1-linux-x86_64.AppImage"), "appimage");
    writeFileSync(join(root, "actaviva-0.9.1-linux-amd64.tar.gz"), "tar");
    writeFileSync(join(root, "update-linux-amd64.json"), JSON.stringify({
      version: "0.9.1",
      url: "https://github.com/TennousuAthena/ActaViva/releases/download/v0.9.1/actaviva-0.9.1-linux-amd64.tar.gz",
      signature2: "archive-sig",
      appImage: {
        url: "https://github.com/TennousuAthena/ActaViva/releases/download/v0.9.1/actaviva-0.9.1-linux-x86_64.AppImage",
        size: 123,
        signature2: "appimage-sig",
      },
    }));
    const sums = join(root, "SHA256SUMS");
    writeFileSync(sums, [
      "aaa  linux-amd64/actaviva_0.9.1_amd64.deb",
      "bbb  linux-amd64/actaviva-0.9.1-linux-x86_64.AppImage",
      "ccc  linux-amd64/actaviva-0.9.1-linux-amd64.tar.gz",
    ].join("\n") + "\n");

    const renamed = renameTargetInstallers(root, "linux/amd64", "0.9.1");
    rewriteChecksumsFile(sums, renamed);

    expect(existsSync(join(root, "ActaViva-0.9.1-linux-x64.deb"))).toBe(true);
    expect(existsSync(join(root, "ActaViva-0.9.1-linux-x64.rpm"))).toBe(true);
    expect(existsSync(join(root, "ActaViva-0.9.1-linux-x64.AppImage"))).toBe(true);
    expect(existsSync(join(root, "actaviva-0.9.1-linux-amd64.tar.gz"))).toBe(true);
    const manifest = JSON.parse(readFileSync(join(root, "update-linux-amd64.json"), "utf8"));
    expect(manifest.url).toEndWith("/actaviva-0.9.1-linux-amd64.tar.gz");
    expect(manifest.signature2).toBe("archive-sig");
    expect(manifest.appImage.url).toEndWith("/ActaViva-0.9.1-linux-x64.AppImage");
    expect(manifest.appImage.signature2).toBe("appimage-sig");
    const nextSums = readFileSync(sums, "utf8");
    expect(nextSums).toContain("aaa  linux-amd64/ActaViva-0.9.1-linux-x64.deb");
    expect(nextSums).toContain("bbb  linux-amd64/ActaViva-0.9.1-linux-x64.AppImage");
    expect(nextSums).toContain("ccc  linux-amd64/actaviva-0.9.1-linux-amd64.tar.gz");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

test("renaming macOS DMG keeps update-darwin-arm64.json and tar.gz intact", () => {
  const root = mkdtempSync(join(tmpdir(), "actaviva-naming-mac-"));
  try {
    writeFileSync(join(root, "actaviva-0.9.1-arm64.dmg"), "dmg");
    writeFileSync(join(root, "actaviva-0.9.1-darwin-arm64.tar.gz"), "tar");
    writeFileSync(join(root, "update-darwin-arm64.json"), "{}");
    renameTargetInstallers(root, "darwin/arm64", "0.9.1");
    expect(existsSync(join(root, "ActaViva-0.9.1-macos-arm64.dmg"))).toBe(true);
    expect(existsSync(join(root, "actaviva-0.9.1-darwin-arm64.tar.gz"))).toBe(true);
    expect(existsSync(join(root, "update-darwin-arm64.json"))).toBe(true);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

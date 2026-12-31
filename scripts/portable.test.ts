import { expect, test } from "bun:test";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { buildPortableZip, PORTABLE_FILES, PORTABLE_MARKER, PORTABLE_MARKER_TEXT } from "./portable";

test("buildPortableZip packs exact portable payload with ActaViva.portable marker", () => {
  const root = mkdtempSync(join(tmpdir(), "actaviva-portable-zip-"));
  try {
    for (const f of PORTABLE_FILES) writeFileSync(join(root, f), "content-" + f);
    // Files that must NOT enter the portable archive:
    writeFileSync(join(root, "Uninstall.exe"), "no");
    writeFileSync(join(root, ".mygo-files"), "no");
    writeFileSync(join(root, ".msi-managed"), "no");

    const zip = buildPortableZip(root, "amd64", "0.9.1");
    expect(zip).toEndWith("/ActaViva-0.9.1-windows-x64-portable.zip");

    const outDir = join(root, "extracted");
    execFileSync("python3", ["-c", "import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])", zip, outDir]);
    for (const f of PORTABLE_FILES) {
      expect(readFileSync(join(outDir, "ActaViva", f), "utf8")).toBe("content-" + f);
    }
    expect(readFileSync(join(outDir, "ActaViva", PORTABLE_MARKER), "utf8")).toBe(PORTABLE_MARKER_TEXT);
    const names = execFileSync("python3", ["-c", "import sys, zipfile; print('\\n'.join(zipfile.ZipFile(sys.argv[1]).namelist()))", zip], { encoding: "utf8" }).trim().split("\n");
    expect(names).toEqual([...PORTABLE_FILES.map(f => "ActaViva/" + f), "ActaViva/" + PORTABLE_MARKER]);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});

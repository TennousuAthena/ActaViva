import { expect, test } from "bun:test";
import { bump, versionSources } from "./version";

test("Go, MyGo and HarmonyOS report the same numeric version", () => {
  const sources = versionSources();
  expect(sources[0]!.version).toMatch(/^(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}$/);
  const app = sources.find(s => s.file.endsWith("/app.json5"))!;
  const { versionCode } = JSON.parse(app.text).app;
  expect(Number.isInteger(versionCode)).toBe(true);
  expect(versionCode).toBeGreaterThan(0);
  expect(versionCode).toBeLessThanOrEqual(2147483647);
});

test("Pride Versioning resets the less significant segments", () => {
  expect(bump("0.8.0")).toBe("0.8.1");
  expect(bump("1.2.3", "proud")).toBe("2.0.0");
  expect(bump("1.2.3", "default")).toBe("1.3.0");
  expect(bump("2.7.123", "shame")).toBe("2.7.124");
  expect(bump("0.7.1", "DEFAULT")).toBe("0.8.0");
  expect(() => bump("1.2.3", "other")).toThrow();
  expect(() => bump("0.1.2-dev", "shame")).toThrow();
});

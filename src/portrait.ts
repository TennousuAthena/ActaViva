// A single DiceBear renderer for the desktop and native ArkUI builds.
import { createAvatar } from "@dicebear/core";
import * as notionists from "@dicebear/notionists";
import * as faces from "@dicebear/notionists-neutral";
export type AvatarStyle = "notion" | "face" | "initial" | "photo";
export type AvatarCfg = { style?: AvatarStyle; color?: string; seed?: string; parts?: Record<string, string>; photo?: string };

// Soft colors: light enough for black line art, never saturated.
export const colors = ["#D4E2F7", "#CBE6EC", "#CDEBDF", "#DDEBC9", "#F5EBC4", "#F6E0C8", "#F2D7D5", "#F4D9E7", "#EAD9F2", "#DCD9F6", "#E8E2D6", "#E3E5E8"];
const hash = (s: string) => [...(s || "")].reduce((a, c) => (a * 31 + c.charCodeAt(0)) >>> 0, 7);
export const defaultColor = (name: string) => colors[hash(name) % colors.length]!;

export function parseAvatar(raw?: string): AvatarCfg | null {
  if (!raw) return null;
  try { return JSON.parse(raw) as AvatarCfg; } catch { return null; }
}

export function defaultAvatar(name: string, me: boolean): AvatarCfg {
  return { style: me ? "notion" : "face", color: defaultColor(name), seed: name };
}

export const optionalParts = ["glasses", "beard", "bodyIcon", "gesture"];
const svgCache = new Map<string, string>();
const lipsCache = new Map<string, string>();
/** An illustrated avatar as SVG, the face filling the circle. */
export function drawn(style: "notion" | "face", seed: string, parts: Record<string, string> = {}): string {
  const key = style + "\n" + seed + "\n" + JSON.stringify(parts);
  const hit = svgCache.get(key);
  if (hit) return hit;
  // The circle's color is the avatar's background: the drawing has none.
  const opts: Record<string, unknown> = { seed, randomizeIds: true, backgroundColor: ["transparent"] };
  // The bust, cropped to the face and shoulders.
  if (style === "notion") Object.assign(opts, { scale: 150, translateY: 16 });
  for (const [k, v] of Object.entries(parts)) {
    if (!v) continue;
    const optional = optionalParts.includes(k);
    if (v === "none") opts[k + "Probability"] = 0;
    else {
      opts[k] = [v];
      if (optional) opts[k + "Probability"] = 100;
    }
  }
  const made = style === "notion"
    ? createAvatar(notionists, opts as Parameters<typeof createAvatar<notionists.Options>>[1])
    : createAvatar(faces, opts as Parameters<typeof createAvatar<faces.Options>>[1]);
  // The licence note DiceBear writes into each drawing is credited in README instead.
  const svg = made.toString().replace(/<metadata[\s\S]*?<\/metadata>/, "");
  if (svgCache.size > 400) { svgCache.clear(); lipsCache.clear(); }
  svgCache.set(key, svg);
  lipsCache.set(key, String(made.toJson().extra?.lips || ""));
  return svg;
}

/** The mouth a drawing has: the one picked, or the one its seed gave. */
export function lipsOf(style: "notion" | "face", seed: string, parts: Record<string, string> = {}): string {
  drawn(style, seed, parts);
  return lipsCache.get(style + "\n" + seed + "\n" + JSON.stringify(parts)) || "";
}

const hexRGB = (hex: string) => {
  const n = parseInt(hex.replace("#", "").padEnd(6, "0").slice(0, 6), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
};
/** The ink of an initial on its color: the same hue, dark. */
export function inkOn(hex: string) {
  const [r, g, b] = hexRGB(hex).map((x) => x / 255) as [number, number, number];
  const max = Math.max(r, g, b), min = Math.min(r, g, b);
  let h = 0;
  if (max !== min) {
    const d = max - min;
    h = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  }
  const s = max === min ? 0 : Math.min(40, 100 * (max - min) / (1 - Math.abs(max + min - 1)));
  return `hsl(${Math.round(h * 60 + 360) % 360} ${Math.round(s)}% 30%)`;
}

export const letterOf = (name: string) => {
  const t = (name || "?").trim();
  const latin = /^[A-Za-z]/.test(t);
  return latin ? t.split(/\s+/).map((w) => w[0]).join("").slice(0, 2).toUpperCase() : [...t][0] || "?";
};

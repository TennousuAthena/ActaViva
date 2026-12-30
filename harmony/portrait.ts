export { formatDue } from "../src/due";
import { defaultAvatar, drawn, letterOf, parseAvatar } from "../src/portrait";

// ArkUI supplies the round clip and background, just like the desktop span.
export function portrait(name: string, me: boolean, stored: string) {
  const a = { ...defaultAvatar(name, me), ...parseAvatar(stored) };
  const color = a.color || defaultAvatar(name, me).color!;
  const photo = a.style === "photo" && /^[a-zA-Z0-9_-]+\.jpg$/.test(a.photo || "") ? a.photo! : "";
  const letter = a.style === "initial" ? letterOf(name) : "";
  const svg = photo || letter ? "" : drawn(a.style === "notion" ? "notion" : "face", a.seed || name, a.parts);
  // ImageKit needs intrinsic dimensions in addition to DiceBear's viewBox.
  return { color, photo, letter, svg: svg.replace("<svg ", '<svg width="160" height="160" ') };
}

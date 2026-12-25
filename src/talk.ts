// Moving mouths. While audio plays, whoever speaks opens and shuts their
// mouth with the sound: a big avatar swaps between three mouths, a small one
// gets a ring that swells with the voice (DESIGN.md › 说话的头像).
//
// The sound's loudness comes from Go, LOUD_RATE levels a second, so the
// audio never has to go through Web Audio. Avatars that can talk carry
// data-talker="<name>"; speak() gives the speaker's a data-mouth of 0–2 and
// says on <html> that someone is talking.
import { Library } from "./mygo";

export const LOUD_RATE = 25;

const louds = new Map<string, Promise<Uint8Array | null>>();
/** How loud a recording, a clip or a voiceprint's sound is; null when it can't be read. */
export function loudness(kind: "rec" | "sample" | "voice", id: string): Promise<Uint8Array | null> {
  const key = kind + ":" + id;
  let p = louds.get(key);
  if (!p) {
    p = Library.loudness(kind, id).then((b64) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))).catch(() => null);
    louds.set(key, p);
  }
  return p;
}

/**
 * Says who speaks, and how open their mouth is; every face of theirs follows.
 * It looks the faces up each time, so ones that came onto the page since (the
 * player's face when the speaker changes) join in; it only writes what changed.
 */
export function speak(who: string | null, mouth: number) {
  const m = who ? String(mouth) : undefined;
  set(document.documentElement, "talking", m);
  for (const el of document.querySelectorAll<HTMLElement>("[data-talker]")) set(el, "mouth", el.dataset.talker === who ? m : undefined);
}

function set(el: HTMLElement, key: string, value: string | undefined) {
  if (el.dataset[key] === value) return;
  if (value === undefined) delete el.dataset[key];
  else el.dataset[key] = value;
}

const still = matchMedia("(prefers-reduced-motion: reduce)");

/**
 * A mouth that opens and shuts per syllable, fed one loudness level at a
 * time. Quiet shuts it; the level against its own recent average says how
 * wide; a syllable's rise opens it; a mouth open for 160 ms closes a little.
 * On real recordings this changes 7–10 times a second, as talking does.
 */
export function flapper() {
  let avg = 0, prev = 0, mouth = 0, held = 0;
  return (level: number): number => {
    avg = avg * 0.8 + level * 0.2;
    let want = 0;
    if (level >= 28) {
      want = level > avg + 15 ? 2 : level > avg - 10 ? 1 : 0;
      const rising = level - prev > 12;
      if (rising && want === 0) want = 1;
      if (mouth > 0 && want === mouth && ++held >= 4 && !rising) want = mouth === 2 ? 1 : 0;
    }
    if (want !== mouth) held = 0;
    mouth = want;
    prev = level;
    return mouth;
  };
}

/**
 * Moves the mouths while audio plays. whoAt names who speaks at a time; loud
 * gives the levels once they are in. Without them, a speaker's mouth keeps a
 * talking rhythm. Returns a function that stops it all.
 */
export function talkWith(audio: HTMLAudioElement, loud: () => Uint8Array | null, whoAt: (t: number) => string | null) {
  let raf = 0, mouth = 0, at = -1, flap = flapper();
  // Runs every frame, but the faces change only with a new level, LOUD_RATE
  // times a second.
  const frame = () => {
    raf = 0;
    if (audio.paused || audio.ended) { speak(null, 0); return; }
    const t = audio.currentTime, i = Math.floor(t * LOUD_RATE);
    if (i !== at) {
      // A jump (a seek) starts the mouth afresh.
      if (Math.abs(i - at) > 5) flap = flapper();
      at = i;
      const who = whoAt(t), levels = loud();
      if (!who || still.matches) mouth = 0;
      else if (levels) mouth = flap(levels[i] ?? 0);
      else mouth = [1, 2, 1, 0][Math.floor(t * 7) % 4]!;
      speak(who, mouth);
    }
    raf = requestAnimationFrame(frame);
  };
  const start = () => { if (!raf) raf = requestAnimationFrame(frame); };
  const stop = () => { if (raf) cancelAnimationFrame(raf); raf = 0; speak(null, 0); };
  audio.addEventListener("play", start);
  audio.addEventListener("playing", start);
  audio.addEventListener("pause", stop);
  audio.addEventListener("ended", stop);
  if (!audio.paused) start();
  return () => {
    audio.removeEventListener("play", start);
    audio.removeEventListener("playing", start);
    audio.removeEventListener("pause", stop);
    audio.removeEventListener("ended", stop);
    stop();
  };
}

/** Who speaks at a time, from transcript lines sorted by start. */
export function speakerAt(lines: { start: number; end: number; speaker: number; who: string }[]) {
  return (t: number): string | null => {
    let lo = 0, hi = lines.length - 1, at = -1;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (lines[mid]!.start <= t) { at = mid; lo = mid + 1; } else hi = mid - 1;
    }
    const l = lines[at];
    return l && l.speaker >= 0 && t <= l.end + 0.3 ? l.who || null : null;
  };
}

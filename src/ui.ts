// What every page shares: formatting, toasts and dialogs, the router, context
// menus, and the people and status the whole window shows.
import { html } from "htm/preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Library, type KindDef, type Person, type Ref, type Status } from "./mygo";
import { I, Icon } from "./icons";
import { Menu, type MenuItem } from "./menu";
import { lang, locales, tr } from "./i18n";

export const onMac = /Macintosh/.test(navigator.userAgent);
export const onWindows = /Windows/.test(navigator.userAgent);

// MARK: - Formatting

export const clock = (t?: number | null): string => {
  if (t == null || isNaN(t)) return "";
  const s0 = Math.max(0, Math.floor(t));
  const h = Math.floor(s0 / 3600), m = Math.floor((s0 % 3600) / 60), s = s0 % 60;
  const p = (n: number) => String(n).padStart(2, "0");
  return h ? `${h}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`;
};
export const minutes = (sec: number): string => {
  const m = Math.round((sec || 0) / 60);
  if (m < 1) return tr("不到 1 分钟");
  if (m < 60) return tr`${m} 分钟`;
  return m % 60 ? tr`${Math.floor(m / 60)} 小时 ${m % 60} 分` : tr`${Math.floor(m / 60)} 小时`;
};
export const seconds = (sec: number) => (sec < 90 ? tr`${Math.round(sec)} 秒` : minutes(sec));
/** Things in a row, as the language separates them: 甲、乙 or A, B. */
export const listed = (xs: (string | number)[]) => xs.join(lang === "en" ? ", " : "、");

const format = (o: Intl.DateTimeFormatOptions) => { const f = new Intl.DateTimeFormat(locales, o); return (d: Date) => f.format(d); };
const dayOf = format({ month: "short", day: "numeric" }), dayOfYear = format({ year: "numeric", month: "short", day: "numeric" });
/** 周三, Wed. */
export const weekday = format({ weekday: "short" });
/** 2026年1月, January 2026. */
export const monthOf = format({ year: "numeric", month: "long" });
/** 1 月, Jan. */
export const monthShort = format({ month: "short" });
export const parseDate = (iso?: string) => {
  const d = iso ? new Date(iso) : null;
  return d && !isNaN(d.getTime()) ? d : null;
};
/** A day as people write it: 12月5日, with the year when it isn't this one. */
export const shortDate = (iso?: string) => {
  const d = parseDate(iso);
  return !d ? "" : d.getFullYear() === new Date().getFullYear() ? dayOf(d) : dayOfYear(d);
};

/**
 * When a to-do is due. The notes write what was said and the day it meant,
 * 「下周一至周二（2026-12-21至2026-12-22）」; days later "next Monday" means
 * nothing, so it reads 12月21日至22日 and what was said goes in the tooltip.
 */
export function dueLabel(due: string): { text: string; said: string } {
  const m = (due || "").match(/^(.*?)[（([]([^（）()[\]]*\d{4}-\d{1,2}-\d{1,2}[^（）()[\]]*)[）)\]]\s*$/);
  if (!m) return { text: due || "", said: "" };
  const said = m[1]!.trim(), inner = m[2]!;
  if (/[a-z]{3}/i.test(said) || lang === "en") { // said in English, or read in it
    return { text: inner.replace(/\d{4}-\d{1,2}-\d{1,2}/g, (iso) => shortDate(iso + "T00:00")).replace(/\s*至\s*/g, " – ").trim(), said };
  }
  const now = new Date().getFullYear();
  let year = 0, month = 0;
  let text = inner.replace(/(\d{4})-(\d{1,2})-(\d{1,2})/g, (_, y: string, mo: string, d: string) => {
    const Y = +y, M = +mo;
    const out = (Y !== now && Y !== year ? Y + "年" : "") + (M !== month || Y !== year ? M + "月" : "") + +d + "日"; // i18n:off
    year = Y; month = M;
    return out;
  }).replace(/\s+/g, "");
  // What was said may hold the time of day and a "before": 周二中午前 → 12月29日中午前.
  const tod = said.match(/上午|中午|下午|傍晚|晚上|早上/)?.[0];
  if (tod && !/上午|中午|下午|傍晚|晚上|早上/.test(text)) text += tod;
  if (/之?前$/.test(said) && !/[前后後]/.test(text)) text += "前"; // i18n:off
  return { text, said };
}
export const longDate = (iso?: string) => {
  const d = parseDate(iso);
  if (!d) return tr("日期不详");
  const hm = d.getHours() || d.getMinutes() ? ` ${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}` : "";
  return (lang === "en" ? `${weekday(d)}, ${dayOfYear(d)}` : `${dayOfYear(d)} ${weekday(d)}`) + hm;
};
export const stamp = (iso?: string) => (iso || "").slice(0, 16).replace("T", " ");
export const esc = (s: unknown) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c] as string));
export const trunc = (s: string, n: number) => (s && s.length > n ? s.slice(0, n) + "…" : s || "");
export const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));
export const pct = (x: number) => Math.round((x || 0) * 100);
// Each processing step's share of the whole, roughly by how long it takes.
const STEP_SHARE: [string, number][] = [["prepare", 0.04], ["transcribe", 0.46], ["diarize", 0.2], ["identify", 0.03], ["merge", 0.03], ["notes", 0.22], ["index", 0.02]];
/** How far a recording is through all its steps, 0–1, from its step and that step's progress. */
export function overall(stage: string, progress: number) {
  let done = 0;
  for (const [s, share] of STEP_SHARE) {
    if (s === stage) return Math.min(1, done + share * Math.min(1, Math.max(0, progress || 0)));
    done += share;
  }
  return 0;
}
export const value = (e: Event) => (e.target as HTMLInputElement).value;
export const score = (x: number) => (x || 0).toFixed(2);
/** How alike two voices are, in words; the number itself goes in tooltips. */
export const likeness = (x: number) => (x >= 0.7 ? tr("高度相似") : x >= 0.5 ? tr("较为相似") : tr("相似度较低"));

export function debounce<A extends unknown[]>(fn: (...args: A) => void, ms: number) {
  let t: ReturnType<typeof setTimeout> | undefined;
  return (...args: A) => { clearTimeout(t); t = setTimeout(() => fn(...args), ms); };
}

// Markdown from the AI, with its citations as moments to go to: data-go,
// not links, so the web view treats them as text (no link menu, no drag).
export function md(src: string, refs: Record<string, Ref> = {}, recId = ""): string {
  const out: string[] = [];
  let list: "ul" | "ol" | null = null;
  const flush = () => { if (list) { out.push(`</${list}>`); list = null; } };
  // A citation of the library is its day and moment (12月19日 49:12), the
  // recording's title in the tooltip; the next ones of the same recording in a
  // run are just the moment.
  const cite = (k: string, prev: string) => {
    const r = refs[k];
    if (!r) return "";
    if (r.rec_id) {
      const at = r.t != null ? `@${Math.floor(r.t)}` : "";
      const time = r.t != null ? clock(r.t) : "";
      const label = r.rec_id === prev && time ? time : [shortDate(r.recorded_at) || trunc(r.title || "", 8), time].filter(Boolean).join(" ");
      const tip = [r.title, time].filter(Boolean).join(" · ") + (r.text ? "\n" + trunc(r.text, 60) : "");
      return `<span class="cite rec" role="link" tabindex="0" data-go="#/r/${esc(r.rec_id)}${at}" title="${esc(tip)}">${esc(label)}</span>`;
    }
    return `<span class="cite" role="link" tabindex="0" data-go="#/r/${esc(recId)}@${Math.floor(r.t || 0)}" title="${esc(r.text)}">${clock(r.t)}</span>`;
  };
  const cites = (keys: string) => {
    let prev = "";
    return keys.split(",").map((k) => { const out = cite(k.trim(), prev); prev = refs[k.trim()]?.rec_id || ""; return out; }).join("");
  };
  const inline = (s: string) => esc(s)
    .replace(/\*\*(.+?)\*\*/g, "<b>$1</b>")
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/\[\[cite:([^\]]+)\]\]/g, (_, keys: string) => cites(keys));
  for (const raw of String(src || "").replace(/\r/g, "").split("\n")) {
    const l = raw.trimEnd();
    let m: RegExpMatchArray | null;
    if (!l.trim()) { flush(); continue; }
    if ((m = l.match(/^(#{1,4})\s+(.*)$/))) { flush(); const n = Math.min(3, m[1]!.length); out.push(`<h${n}>${inline(m[2]!)}</h${n}>`); continue; }
    if ((m = l.match(/^\s*[-*•]\s+(.*)$/))) { if (list !== "ul") { flush(); out.push("<ul>"); list = "ul"; } out.push(`<li>${inline(m[1]!)}</li>`); continue; }
    if ((m = l.match(/^\s*(\d+)[.)、]\s*(.*)$/))) { if (list !== "ol") { flush(); out.push("<ol>"); list = "ol"; } out.push(`<li>${inline(m[2]!)}</li>`); continue; }
    flush();
    out.push(`<p>${inline(l)}</p>`);
  }
  flush();
  return out.join("");
}

export function marked(text: string, spans: number[][] | undefined, cls = "") {
  if (!spans || !spans.length) return text;
  const out: unknown[] = [];
  let at = 0;
  for (const [a, b] of spans as [number, number][]) {
    if (a > at) out.push(text.slice(at, a));
    out.push(html`<mark class=${cls} title=${cls.includes("sound") ? tr("同音或误识写法") : undefined}>${text.slice(a, b)}</mark>`);
    at = b;
  }
  if (at < text.length) out.push(text.slice(at));
  return out;
}
export const soundClass = (match?: string) => (match === "sound" ? "sound" : "");

// Closes a popover on a click outside it or on Escape.
export function useDismiss(ref: { current: HTMLElement | null }, close: () => void) {
  const fn = useRef(close);
  fn.current = close;
  useEffect(() => {
    const down = (e: PointerEvent) => { if (ref.current && !ref.current.contains(e.target as Node)) fn.current(); };
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") fn.current(); };
    const id = setTimeout(() => addEventListener("pointerdown", down, true));
    addEventListener("keydown", key);
    return () => { clearTimeout(id); removeEventListener("pointerdown", down, true); removeEventListener("keydown", key); };
  }, []);
}

/** A store pages subscribe to: get() reads it, use() re-renders on change. */
export function store<T>(initial: T) {
  let now = initial;
  const subs = new Set<() => void>();
  return {
    get: () => now,
    set(v: T) { now = v; subs.forEach((f) => f()); },
    use(): T {
      const [, tick] = useState(0);
      useEffect(() => { const f = () => tick((n) => n + 1); subs.add(f); return () => { subs.delete(f); }; }, []);
      return now;
    },
  };
}

// MARK: - Toasts and dialogs

type ToastMsg = { text: string; bad?: boolean; action?: { label: string; fn: () => void }; key: number };
let pushToast: (t: ToastMsg | null) => void = () => {};
export function toast(text: string, opts: Partial<ToastMsg> = {}) { pushToast({ text, ...opts, key: Math.random() }); }
export const fail = (e: unknown) => toast(errText(e), { bad: true });

export function Toast() {
  const [t, setT] = useState<ToastMsg | null>(null);
  useEffect(() => { pushToast = setT; }, []);
  useEffect(() => {
    if (!t) return;
    const id = setTimeout(() => setT(null), t.action ? 8000 : 3200);
    return () => clearTimeout(id);
  }, [t]);
  if (!t) return null;
  return html`<div class="toast" data-tone=${t.bad ? "error" : undefined} role=${t.bad ? "alert" : "status"}>${t.bad && html`<${Icon} of=${I.error} />`}<span>${t.text}</span>
    ${t.action && html`<button class="toast-act" onClick=${() => { t.action!.fn(); setT(null); }}>${t.action.label}</button>`}</div>`;
}

type Ask = { notice?: boolean; text: string; detail?: string; ok: string; danger?: boolean; resolve: (v: boolean) => void };
let pushAsk: (a: Ask | null) => void = () => {};
export function confirmBox(text: string, ok = tr("确定"), detail = "", danger = false) {
  return new Promise<boolean>((resolve) => pushAsk({ text, detail, ok, danger, resolve }));
}
export function notice(text: string, detail: string) {
  pushAsk({ text, detail, ok: tr("确定"), notice: true, resolve: () => {} });
}
export function Confirm() {
  const [a, setA] = useState<Ask | null>(null);
  useEffect(() => { pushAsk = setA; }, []);
  if (!a) return null;
  const done = (v: boolean) => { a.resolve(v); setA(null); };
  return html`<${Modal} onClose=${() => done(false)}>
    <p class="ask">${a.text}</p>
    ${a.detail && html`<p class="ask-detail">${a.detail}</p>`}
    <div class="acts">${!a.notice && html`<button class="btn" onClick=${() => done(false)}>${tr("取消")}</button>`}
      <button class="btn primary" autofocus onClick=${() => done(true)}>${a.ok}</button></div>
  </${Modal}>`;
}

export function Modal({ title, children, onClose, wide }: { title?: string; children?: unknown; onClose: () => void; wide?: boolean }) {
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") close.current(); };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, []);
  return html`<div class="modal-bg" onClick=${(e: MouseEvent) => e.target === e.currentTarget && onClose()}>
    <div class=${"modal" + (wide ? " wide" : "")} role="dialog" aria-modal="true">${title && html`<h3>${title}</h3>`}${children}</div></div>`;
}

// MARK: - Router

// Routes live in the location's hash but never in the web view's history:
// the app keeps its own way back (stack), so there is no browser back,
// forward or reload to fall into.
export type Route = { page: string; id?: string; t?: number | null; name?: string; params: Record<string, string>; raw: string };

export function parseHash(h: string): Route {
  const raw = (h || "#/").replace(/^#/, "") || "/";
  const [path = "/", qs] = raw.split("?");
  const params = Object.fromEntries(new URLSearchParams(qs || ""));
  const m = path.match(/^\/r\/([^@/]+)(?:@(\d+(?:\.\d+)?))?/);
  if (m) return { page: "rec", id: m[1], t: m[2] != null ? +m[2] : null, params, raw };
  const v = path.match(/^\/voices\/(.+)$/);
  if (v) return { page: "person", name: decodeURIComponent(v[1]!), params, raw };
  const page = ({ "/live": "live", "/search": "search", "/ask": "ask", "/todos": "todos", "/voices": "voices", "/people": "voices", "/settings": "settings" } as Record<string, string>)[path] || "library";
  return { page, params, raw };
}

const route = store(location.hash || "#/");
let stack: { hash: string; scroll: number }[] = [];
let restore: number | null = null;
const mainEl = () => document.querySelector<HTMLElement>(".main");

/** Shows a route. root: a place of its own (the sidebar), with no way back;
 * replace: instead of the route shown, with the same way back. */
export function nav(h: string, opts: { root?: boolean; replace?: boolean } = {}) {
  const cur = location.hash || "#/";
  if (opts.root) stack = [];
  else if (!opts.replace && h !== cur) stack.push({ hash: cur, scroll: mainEl()?.scrollTop || 0 });
  if (h !== cur) history.replaceState(null, "", h);
  route.set(h);
}

/** Goes back where the user came from, to where they were on that page. */
export function back() {
  const prev = stack.pop();
  if (!prev) { nav("#/", { root: true }); return; }
  restore = prev.scroll;
  history.replaceState(null, "", prev.hash);
  route.set(prev.hash);
}

/** The scroll to put back after back(), once. */
export function takeRestore() { const r = restore; restore = null; return r; }

const pageNames: Record<string, string> = { library: tr("全部录音"), search: tr("搜索"), ask: tr("问答"), todos: tr("待办"), voices: tr("声纹"), settings: tr("设置"), rec: tr("返回") };
/** The name of where back() goes. */
export function backLabel(fallback = tr("全部录音")) {
  const prev = stack[stack.length - 1];
  if (!prev) return fallback;
  const r = parseHash(prev.hash);
  return r.page === "person" ? r.name || tr("返回") : (r.page === "library" && r.params.folder?.split("/").pop()) || pageNames[r.page] || tr("返回");
}

export function useRoute() {
  const h = route.use();
  useEffect(() => {
    // A hash set from elsewhere (an old link) still shows its page.
    const f = () => { if (location.hash !== route.get()) route.set(location.hash); };
    addEventListener("hashchange", f);
    return () => removeEventListener("hashchange", f);
  }, []);
  return useMemo(() => parseHash(h), [h]);
}

export const personHash = (name: string) => "#/voices/" + encodeURIComponent(name);

// MARK: - Context menus

type Ctx = { x: number; y: number; items: MenuItem[] } | null;
const ctx = store<Ctx>(null);

/** Opens the app's own menu at the pointer, instead of the web view's. */
export function openContext(e: MouseEvent, items: MenuItem[]) {
  e.preventDefault();
  e.stopPropagation();
  if (items.length) ctx.set({ x: e.clientX, y: e.clientY, items });
}

export function ContextHost() {
  const c = ctx.use();
  if (!c) return null;
  return html`<${Menu} key=${c.x + ":" + c.y} at=${{ x: c.x, y: c.y }} items=${c.items} onClose=${() => ctx.set(null)} />`;
}

export const copyText = (text: string, done = tr("已复制")) =>
  navigator.clipboard.writeText(text).then(() => toast(done), fail);

/** What a right-click on selected text offers. */
export function selectionItems(text: string, extra: MenuItem[] = []): MenuItem[] {
  return [
    { label: tr("复制"), icon: I.copy, run: () => copyText(text) },
    { label: tr`在录音库中搜索「${trunc(text, 8)}」`, icon: I.search, run: () => nav(`#/search?q=${encodeURIComponent(text)}`) },
    ...extra,
  ];
}

// MARK: - People, kinds, status

export const status = store<Status | null>(null);
export async function loadStatus() {
  try { status.set(await Library.status()); } catch { /* the sidebar keeps the last one */ }
}

const people = store<Map<string, Person>>(new Map());
export async function loadPeople() {
  try { people.set(new Map((await Library.people()).map((p) => [p.name, p]))); } catch { /* keep the last */ }
}
export const usePeople = () => people.use();
export const personOf = (name: string) => people.get().get(name);
export const ownerName = () => status.get()?.owner || tr("我");
export const mediaBase = () => status.get()?.media_base || "";

export const kindList = (): KindDef[] => status.get()?.kind_list || [];
export const kindName = (id: string) => kindList().find((k) => k.id === id)?.name || "";
export const baseKind = (id: string) => kindList().find((k) => k.id === id)?.base || "";
export const BASES: [string, string][] = [["meeting", tr("会议")], ["lecture", tr("课堂")], ["memo", tr("速记")], ["call", tr("通话")], ["interview", tr("访谈")], ["media", tr("视频/播客")], ["other", tr("其他")]];
/** How a kind's notes are written, as a choice reads: 按会议写 … 通用写法. */
export const baseLabel = (b: string) => (b === "other" ? tr("通用格式") : b === "media" ? tr("视频格式") : tr`${BASES.find(([x]) => x === b)?.[1] || tr("会议")}格式`);

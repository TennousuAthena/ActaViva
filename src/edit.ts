// Editing a paragraph of a transcript in place (DESIGN.md › 修改原文): a
// double click opens it as text. Return cuts it at the caret, for two people
// taken for one, and each part then has its own speaker; ⌫ at a part's start
// joins it to the one before. Go keeps the lines' times (core/paragraph.go).
import { html } from "htm/preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { Library, type Detail, type DetailLine } from "./mygo";
import { Avatar } from "./avatar";
import { I, Icon } from "./icons";
import { Menu, type MenuItem } from "./menu";
import { confirmBox, fail, minutes, Modal, onMac, toast, usePeople, value } from "./ui";
import { tr, UNNAMED } from "./i18n";

/** Who says a part: a voice of the recording, or someone by name. */
export type Who = { speaker: number; name: string };
type Part = Who & { key: number; text: string; /** The user chose the speaker. */ chosen: boolean };
/** Consecutive lines being edited, and where in their text the caret goes. */
export type Editing = { from: number; lines: DetailLine[]; caret: number };

export const textOf = (lines: DetailLine[]) => lines.map((l) => l.text).join("");
const UNKNOWN = tr("未识别");

/** What a voice is called: the name given, or the recording's for it. */
const nameOf = (rec: Detail, w: Who) => w.name || rec.speakers.find((s) => s.speaker === w.speaker)?.name || UNKNOWN;
/** What a voice new to the recording is called until it has a name. */
const newVoice = (rec: Detail, parts: Who[] = []) => {
  const n = Math.max(0, ...rec.speakers.map((s) => s.speaker + 1), ...parts.map((p) => +(p.name.match(UNNAMED)?.[1] || 0)));
  return tr`说话人${n + 1}`;
};

/** The voices a paragraph can be given to: those here, other people, a new one. */
export function whoItems(rec: Detail, people: string[], now: Who, pick: (w: Who) => void, other: () => void, parts: Who[] = []): MenuItem[] {
  const here = rec.speakers.map((s) => s.name);
  const added = [...new Set(parts.map((p) => p.name).filter((n) => n && !here.includes(n)))];
  const rest = people.filter((n) => !here.includes(n) && !added.includes(n));
  const cur = nameOf(rec, now);
  return [
    ...rec.speakers.map((s): MenuItem => ({ label: s.name, note: minutes(s.seconds), checked: s.name === cur, run: () => pick({ speaker: s.speaker, name: "" }) })),
    ...added.map((n): MenuItem => ({ label: n, checked: n === cur, run: () => pick({ speaker: -1, name: n }) })),
    { label: tr("新说话人"), icon: I.newVoice, gap: true, run: () => pick({ speaker: -1, name: newVoice(rec, parts) }) },
    ...(rest.length ? [{ label: tr("其他人"), icon: I.person, items: rest.slice(0, 40).map((n): MenuItem => ({ label: n, run: () => pick({ speaker: -1, name: n }) })) }] : []),
    { label: tr("其他名字…"), icon: I.rename, run: other },
  ];
}

/** Asks for the name of someone who isn't in the lists. */
export function AskName({ close, done }: { close: () => void; done: (name: string) => void }) {
  const [v, setV] = useState("");
  const ok = () => { if (v.trim()) { done(v.trim()); close(); } };
  return html`<${Modal} title=${tr("说话人")} onClose=${close}>
    <input class="input" autofocus placeholder=${tr("名字")} aria-label=${tr("名字")} value=${v} onInput=${(e: Event) => setV(value(e))}
      onKeyDown=${(e: KeyboardEvent) => { e.stopPropagation(); if (e.key === "Escape") close(); if (e.key === "Enter" && !e.isComposing) ok(); }} />
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button><button class="btn primary" disabled=${!v.trim()} onClick=${ok}>${tr("确定")}</button></div>
  </${Modal}>`;
}

/** Saves an edit and offers to take it back; says whether it is saved. */
export async function saveLines(rec: Detail, from: number, lines: DetailLine[], parts: (Who & { text: string })[], reload: () => unknown, done = tr("已保存")) {
  try {
    const r = await Library.editLines(rec.id, from, lines.length, textOf(lines), parts.map(({ speaker, name, text }) => ({ speaker, name, text })));
    await reload();
    if (r.id) {
      toast(done, { action: { label: tr("撤销"), fn: async () => { try { await Library.undo(rec.id, r.id); } catch (e) { fail(e); } reload(); } } });
    }
    return true;
  } catch (e) { fail(e); return false; }
}

let keys = 0;

/**
 * The paragraph as text. ask is what the transcript calls before opening
 * another one or leaving: it saves what has changed.
 */
export function ParagraphEditor({ rec, at, voices, close, reload, play, ask }: {
  rec: Detail; at: Editing; voices: boolean; close: () => void; reload: () => unknown;
  play: (from: number, to: number) => void; ask: { current: (() => Promise<boolean>) | null };
}) {
  const first = at.lines[0]!;
  const was = textOf(at.lines);
  const [parts, setPartsState] = useState<Part[]>(() => [{ key: ++keys, speaker: first.speaker, name: "", text: was, chosen: true }]);
  const now = useRef(parts);
  const setParts = (p: Part[]) => { now.current = p; setPartsState(p); };
  const boxes = useRef(new Map<number, HTMLTextAreaElement>());
  const [on, setOn] = useState(parts[0]!.key);
  const [busy, setBusy] = useState("");
  const [menu, setMenu] = useState<{ key: number; el: HTMLElement } | null>(null);
  const [naming, setNaming] = useState(0);
  const people = [...usePeople().keys()];
  const caret = useRef<{ key: number; pos: number } | null>({ key: parts[0]!.key, pos: at.caret });
  useLayoutEffect(() => {
    for (const el of boxes.current.values()) { el.style.height = "0"; el.style.height = `${el.scrollHeight}px`; }
    const c = caret.current;
    const el = c && boxes.current.get(c.key);
    if (c && el) { caret.current = null; el.focus({ preventScroll: true }); el.setSelectionRange(c.pos, c.pos); }
  }, [parts]);
  useEffect(() => {
    const fit = () => { for (const el of boxes.current.values()) { el.style.height = "0"; el.style.height = `${el.scrollHeight}px`; } };
    addEventListener("resize", fit);
    return () => removeEventListener("resize", fit);
  }, []);

  const dirty = () => now.current.length !== 1 || now.current[0]!.text !== was || now.current[0]!.speaker !== first.speaker || !!now.current[0]!.name;
  const save = async () => {
    if (busy === "save") return false;
    if (!dirty()) { close(); return true; }
    setBusy("save");
    const ok = await saveLines(rec, at.from, at.lines, now.current, reload);
    setBusy("");
    if (ok) close();
    return ok;
  };
  ask.current = save;
  useEffect(() => () => { ask.current = null; }, []);
  const cancel = async () => {
    if (dirty() && !(await confirmBox(tr("放弃修改？"), tr("放弃"), "", true))) { boxes.current.get(on)?.focus(); return; }
    close();
  };

  // Where a part of the text is in the recording, by its share of the words.
  const timeAt = (n: number) => {
    const all = now.current.reduce((k, p) => k + p.text.length, 0) || 1;
    let left = (n / all) * was.length;
    for (const l of at.lines) {
      if (left <= l.text.length) return l.start + (l.end - l.start) * (l.text.length ? left / l.text.length : 0);
      left -= l.text.length;
    }
    return at.lines[at.lines.length - 1]!.end;
  };
  const hear = (i: number) => {
    const before = parts.slice(0, i).reduce((n, p) => n + p.text.length, 0);
    play(timeAt(before), timeAt(before + parts[i]!.text.length));
  };

  // A part cut off is most likely someone else's: the last other voice heard
  // before, until its sound says who.
  const other = (w: Who): Who => {
    if (w.name) return { speaker: first.speaker, name: "" };
    const prev = rec.lines.slice(0, at.from).reverse().find((l) => l.speaker >= 0 && l.speaker !== w.speaker);
    const next = rec.lines.slice(at.from + at.lines.length).find((l) => l.speaker >= 0 && l.speaker !== w.speaker);
    const l = prev || next;
    return l ? { speaker: l.speaker, name: "" } : { speaker: -1, name: newVoice(rec, now.current) };
  };
  const guessing = useRef(0);
  const guess = async () => {
    if (!rec.guess_ready || now.current.every((p) => p.chosen)) return;
    const turn = ++guessing.current;
    const asked = now.current;
    setBusy("guess");
    try {
      const gs = await Library.guessVoices(rec.id, at.from, at.lines.length, asked.map(({ speaker, name, text }) => ({ speaker, name, text })));
      if (turn !== guessing.current) return;
      setParts(now.current.map((p) => {
        const i = asked.findIndex((x) => x.key === p.key);
        const g = i >= 0 ? gs[i] : undefined;
        return !p.chosen && g && (g.speaker >= 0 || g.name) ? { ...p, speaker: g.speaker, name: g.name } : p;
      }));
    } catch { /* the user says who */ }
    if (turn === guessing.current) setBusy((b) => (b === "guess" ? "" : b));
  };
  const later = useRef<ReturnType<typeof setTimeout>>();
  useEffect(() => () => { clearTimeout(later.current); guessing.current++; }, []);

  const split = (key: number) => {
    const el = boxes.current.get(key);
    const i = parts.findIndex((p) => p.key === key);
    if (!el || i < 0) return;
    const p = parts[i]!;
    const a = p.text.slice(0, el.selectionStart), b = p.text.slice(el.selectionEnd);
    if (!a.trim() || !b.trim()) return;
    const part: Part = { ...other(p), key: ++keys, text: b.trimStart(), chosen: false };
    caret.current = { key: part.key, pos: 0 };
    setOn(part.key);
    setParts([...parts.slice(0, i), { ...p, text: a.trimEnd() }, part, ...parts.slice(i + 1)]);
    clearTimeout(later.current);
    later.current = setTimeout(guess, 500);
  };
  const join = (i: number) => { // part i to the one before
    const a = parts[i - 1], b = parts[i];
    if (!a || !b) return;
    caret.current = { key: a.key, pos: a.text.length };
    setOn(a.key);
    setParts([...parts.slice(0, i - 1), { ...a, text: a.text + b.text }, ...parts.slice(i + 1)]);
  };
  const go = (i: number, end: boolean) => {
    const p = parts[i], el = p && boxes.current.get(p.key);
    if (!el) return;
    const pos = end ? el.value.length : 0;
    el.focus();
    el.setSelectionRange(pos, pos);
  };
  const onKey = (e: KeyboardEvent, i: number) => {
    if (e.isComposing || e.keyCode === 229) return;
    const el = e.target as HTMLTextAreaElement;
    const bare = el.selectionStart === el.selectionEnd && !e.shiftKey && !e.metaKey && !e.altKey && !e.ctrlKey;
    const start = bare && el.selectionStart === 0, end = bare && el.selectionStart === el.value.length;
    let did = true;
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) save();
    else if (e.key === "Enter") split(parts[i]!.key);
    else if (e.key === "Escape") cancel();
    else if (e.key === "Backspace" && start && i > 0) join(i);
    else if (e.key === "Delete" && end && i < parts.length - 1) join(i + 1);
    else if ((e.key === "ArrowUp" || e.key === "ArrowLeft") && start && i > 0) go(i - 1, true);
    else if ((e.key === "ArrowDown" || e.key === "ArrowRight") && end && i < parts.length - 1) go(i + 1, false);
    else did = false;
    if (did) { e.preventDefault(); e.stopPropagation(); }
  };
  const byVoice = async () => {
    guessing.current++;
    clearTimeout(later.current);
    setBusy("voice");
    try {
      const before = now.current;
      const out = await Library.splitByVoice(rec.id, at.from, at.lines.length, before.map(({ speaker, name, text }) => ({ speaker, name, text })));
      if (before !== now.current) return; // edited meanwhile
      if (out.length <= before.length) toast(out.length > 1 ? tr("未发现新的拆分位置") : tr("未发现其他说话人"));
      else {
        const next = out.map((p): Part => ({ ...p, key: ++keys, chosen: true }));
        caret.current = { key: next[0]!.key, pos: 0 };
        setOn(next[0]!.key);
        setParts(next);
      }
    } catch (e) { fail(e); } finally { setBusy((b) => (b === "voice" ? "" : b)); }
  };
  const setWho = (key: number, w: Who) => {
    caret.current = { key, pos: boxes.current.get(key)?.selectionStart ?? 0 };
    setParts(now.current.map((p) => (p.key === key ? { ...p, ...w, chosen: true } : p)));
  };
  // A click beside the text, on a button or the edge, leaves the caret where it is.
  const hold = (e: MouseEvent) => { if (!(e.target as HTMLElement).closest("textarea, .modal")) e.preventDefault(); };
  const shown = voices || parts.length > 1;
  const open = menu && parts.find((p) => p.key === menu.key);
  return html`<div class="blk editing" role="group" aria-label=${tr("修改原文")} onMouseDown=${hold}>
    ${parts.map((p, i) => {
      const name = nameOf(rec, p);
      return html`<div class="ed-part" key=${p.key}>
        ${shown && html`<div class="ed-h">
          <button class=${"chip who" + (menu?.key === p.key ? " on" : "")} aria-haspopup="menu" title=${tr("更改说话人")}
            onClick=${(e: MouseEvent) => setMenu(menu?.key === p.key ? null : { key: p.key, el: e.currentTarget as HTMLElement })}>
            ${name === UNKNOWN ? html`<${Icon} of=${I.user} />` : html`<${Avatar} name=${name} size=${20} />`}${name}
            <${Icon} of=${busy === "guess" && !p.chosen ? I.loader : I.down} spin=${busy === "guess" && !p.chosen} /></button>
          ${rec.has_audio && html`<button class="ibtn" aria-label=${tr("试听")} title=${tr("试听")} onClick=${() => hear(i)}><${Icon} of=${I.play} /></button>`}
        </div>`}
        <textarea class="ed-text" rows="1" spellcheck=${false} aria-label=${tr("原文")} value=${p.text}
          ref=${(el: HTMLTextAreaElement | null) => { if (el) boxes.current.set(p.key, el); else boxes.current.delete(p.key); }}
          onFocus=${() => setOn(p.key)} onKeyDown=${(e: KeyboardEvent) => onKey(e, i)}
          onInput=${(e: Event) => setParts(now.current.map((x) => (x.key === p.key ? { ...x, text: value(e).replace(/\s*\n\s*/g, " ") } : x)))}></textarea>
      </div>`;
    })}
    <div class="ed-acts">
      <button class="btn sm quiet" title=${tr("在光标处拆分（回车）")} disabled=${!!busy && busy !== "guess"} onClick=${() => split(on)}><${Icon} of=${I.split} />${tr("拆分")}</button>
      ${rec.guesses && html`<button class="btn sm quiet" title=${tr("在换人处拆分")} disabled=${!!busy} onClick=${byVoice}>
        <${Icon} of=${busy === "voice" ? I.loader : I.voices} spin=${busy === "voice"} />${tr("按声音拆分")}</button>`}
      <span class="grow"></span>
      <button class="btn sm quiet" title=${tr("取消（esc）")} onClick=${cancel}>${tr("取消")}</button>
      <button class="btn sm primary" title=${onMac ? tr("保存（⌘回车）") : tr("保存（Ctrl+回车）")} disabled=${busy === "save" || busy === "voice"} onClick=${save}>${tr("保存")}</button>
    </div>
    ${menu && open && html`<${Menu} anchor=${menu.el} align="start" onClose=${() => setMenu(null)}
      items=${whoItems(rec, people, open, (w) => setWho(open.key, w), () => setNaming(open.key), parts)} />`}
    ${naming > 0 && html`<${AskName} close=${() => setNaming(0)} done=${(name: string) => {
      const s = rec.speakers.find((x) => x.name === name);
      setWho(naming, s ? { speaker: s.speaker, name: "" } : { speaker: -1, name });
    }} />`}
  </div>`;
}

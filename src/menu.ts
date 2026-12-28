// A desktop menu with submenus (DESIGN.md › 多级菜单): submenus open after a
// short rest on their item and close a moment after the pointer moves on; a
// safe triangle keeps a submenu open while the pointer travels toward it.
import { html } from "htm/preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { I, Icon, type IconType } from "./icons";

export type MenuItem = {
  label: string;
  icon?: IconType;
  run?: () => void;
  items?: MenuItem[];
  checked?: boolean;
  toggle?: boolean;
  disabled?: boolean;
  /** A dim word at the end, such as a count. */
  note?: string;
  /** Starts a new group: 8px of space above, no divider. */
  gap?: boolean;
  /** Is inside the item above it, and set in. */
  inside?: boolean;
};

const OPEN_DELAY = 120;
const CLOSE_DELAY = 300;
const BLEED = 8; // the triangle's far corners reach this far past the submenu's top and bottom
const GAP = 4; // between a panel and its submenu
const EDGE = 8; // panels keep this far from the window's edges

type Pt = { x: number; y: number };
type Triangle = { level: number; a: Pt; b: Pt; c: Pt };

const cross = (p: Pt, q: Pt, r: Pt) => (p.x - r.x) * (q.y - r.y) - (q.x - r.x) * (p.y - r.y);
export function inTriangle(p: Pt, t: { a: Pt; b: Pt; c: Pt }) {
  const d1 = cross(p, t.a, t.b), d2 = cross(p, t.b, t.c), d3 = cross(p, t.c, t.a);
  return !((d1 < 0 || d2 < 0 || d3 < 0) && (d1 > 0 || d2 > 0 || d3 > 0));
}

const usable = (it?: MenuItem) => !!it && !it.disabled;
const hasSub = (it?: MenuItem) => usable(it) && !!it!.items?.length;

function scrollParents(el: Element | null) {
  const out: (Element | Window)[] = [window];
  for (let p = el?.parentElement; p; p = p.parentElement) {
    if (/(auto|scroll)/.test(getComputedStyle(p).overflowY)) out.push(p);
  }
  return out;
}

/** The first panel opens under anchor, lined up with its edge align, or at
 * a point (a context menu at the pointer). */
export function Menu({ anchor, trigger = anchor, at, items, onClose, align = "end" }: {
  /** For a split button, the menu sits under the group but the arrow receives focus. */
  trigger?: HTMLElement;
  anchor?: HTMLElement; at?: { x: number; y: number }; items: MenuItem[]; onClose: () => void; align?: "start" | "end";
}) {
  // path[k]: the item, in the panel at level k, whose submenu is open.
  const [path, setPathState] = useState<number[]>([]);
  // lit[k]: the highlighted item in the panel at level k, -1 for none.
  const [lit, setLitState] = useState<number[]>([-1]);
  const pathRef = useRef<number[]>([]);
  const litRef = useRef<number[]>([-1]);
  const itemsRef = useRef(items);
  itemsRef.current = items;
  const panels = useRef<(HTMLElement | null)[]>([]);
  const layer = useRef<HTMLDivElement>(null);
  const tri = useRef<Triangle | null>(null);
  const timers = useRef({ open: 0, close: 0, hold: 0 });
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  const listAt = (level: number) => {
    let list = itemsRef.current;
    for (let k = 0; k < level; k++) list = list[pathRef.current[k]!]?.items || [];
    return list;
  };
  const setPath = (p: number[]) => { pathRef.current = p; setPathState(p); };
  const setLit = (level: number, i: number) => {
    const a = litRef.current.slice(0, Math.max(level + 1, pathRef.current.length + 1));
    while (a.length <= level) a.push(-1);
    a[level] = i;
    litRef.current = a;
    setLitState(a);
  };
  const stop = (...names: ("open" | "close" | "hold")[]) => { for (const n of names) clearTimeout(timers.current[n]); };

  const openSub = (level: number, i: number, keyboard = false) => {
    stop("open", "close", "hold");
    tri.current = null;
    setPath([...pathRef.current.slice(0, level), i]);
    setLit(level, i);
    const first = listAt(level + 1).findIndex(usable);
    setLit(level + 1, keyboard ? first : -1);
  };
  const closeBelow = (level: number) => {
    stop("close");
    if (pathRef.current.length > level) setPath(pathRef.current.slice(0, level));
  };
  // Moves the highlight to item i: its submenu opens after OPEN_DELAY, the
  // submenu open at this level closes after CLOSE_DELAY (at once when the
  // pointer has already rested that long).
  const activate = (level: number, i: number, rested = false) => {
    stop("hold", "open");
    tri.current = null;
    setLit(level, usable(listAt(level)[i]) ? i : -1);
    const open = pathRef.current[level];
    if (open === i) { stop("close"); return; }
    if (hasSub(listAt(level)[i])) timers.current.open = window.setTimeout(() => openSub(level, i), OPEN_DELAY);
    if (open !== undefined) {
      stop("close");
      if (rested) closeBelow(level);
      else timers.current.close = window.setTimeout(() => closeBelow(level), CLOSE_DELAY);
    }
  };

  const onItemMove = (level: number, i: number, e: PointerEvent) => {
    const open = pathRef.current[level];
    if (open === i) { // back on the parent
      stop("close", "hold");
      tri.current = null;
      if (litRef.current[level] !== i) setLit(level, i);
      return;
    }
    const t = tri.current;
    if (t && t.level === level && open !== undefined && inTriangle({ x: e.clientX, y: e.clientY }, t)) {
      // On the way to the submenu: keep it open and its parent lit. Switch
      // to the item underneath only if the pointer rests here.
      stop("hold");
      timers.current.hold = window.setTimeout(() => activate(level, i, true), CLOSE_DELAY);
      return;
    }
    if (litRef.current[level] !== i || t) activate(level, i);
  };
  // Leaving the parent of an open submenu: the triangle runs from where the
  // pointer is now to the ends of the submenu's edge that faces it.
  const onItemLeave = (level: number, i: number, e: PointerEvent) => {
    if (pathRef.current[level] !== i) return;
    const sub = panels.current[level + 1], own = panels.current[level];
    if (!sub || !own) return;
    const r = sub.getBoundingClientRect();
    const x = r.left >= own.getBoundingClientRect().left ? r.left : r.right;
    tri.current = { level, a: { x: e.clientX, y: e.clientY }, b: { x, y: r.top - BLEED }, c: { x, y: r.bottom + BLEED } };
  };
  const onPanelEnter = (level: number) => {
    if (!level) return;
    stop("open", "close", "hold");
    tri.current = null;
    const open = pathRef.current[level - 1];
    if (open !== undefined && litRef.current[level - 1] !== open) setLit(level - 1, open);
  };
  const choose = (level: number, i: number, keyboard = false) => {
    const it = listAt(level)[i];
    if (!usable(it)) return;
    if (hasSub(it)) { openSub(level, i, keyboard); return; }
    closeRef.current();
    it!.run?.();
  };

  useEffect(() => {
    layer.current?.focus({ preventScroll: true });
    const key = (e: KeyboardEvent) => {
      const level = pathRef.current.length; // the deepest panel takes the keys
      const list = listAt(level);
      const cur = litRef.current[level] ?? -1;
      const step = (d: number) => {
        for (let k = 1; k <= list.length; k++) {
          const n = (cur + d * k + list.length * 2) % list.length;
          if (usable(list[n])) { setLit(level, n); return; }
        }
      };
      let done = true;
      if (e.key === "ArrowDown") step(1);
      else if (e.key === "ArrowUp") step(cur < 0 ? 0 : -1);
      else if (e.key === "ArrowRight" && hasSub(list[cur])) openSub(level, cur, true);
      else if (e.key === "ArrowLeft" && level > 0) closeBelow(level - 1);
      else if (e.key === "Escape") { if (level > 0) closeBelow(level - 1); else closeRef.current(); }
      else if (e.key === "Enter" || e.key === " ") { if (cur >= 0) choose(level, cur, true); }
      else done = false;
      if (done) { e.preventDefault(); e.stopPropagation(); }
    };
    const down = (e: PointerEvent) => {
      const t = e.target as Node;
      if (!layer.current?.contains(t) && !anchor?.contains(t)) closeRef.current();
    };
    const close = () => closeRef.current();
    const scrollers = scrollParents(anchor || document.querySelector(".main"));
    addEventListener("keydown", key, true);
    addEventListener("pointerdown", down, true);
    addEventListener("blur", close);
    addEventListener("resize", close);
    for (const s of scrollers) s.addEventListener("scroll", close, { passive: true });
    return () => {
      stop("open", "close", "hold");
      removeEventListener("keydown", key, true);
      removeEventListener("pointerdown", down, true);
      removeEventListener("blur", close);
      removeEventListener("resize", close);
      for (const s of scrollers) s.removeEventListener("scroll", close);
      if (layer.current?.contains(document.activeElement)) trigger?.focus({ preventScroll: true });
    };
  }, []);

  // Where each panel goes: the first under the anchor, lined up with one of
  // its edges; each submenu beside its parent item, on the left if the right is short.
  // A first panel too tall for either side goes below and scrolls.
  const place = (level: number, w: number, h: number) => {
    let left: number, top: number;
    if (!level && at) {
      // At the pointer, like a Mac context menu: to the left or above when short of room.
      left = at.x + w > innerWidth - EDGE ? at.x - w : at.x;
      top = at.y + h > innerHeight - EDGE ? Math.max(EDGE, at.y - h) : at.y;
      h = Math.min(h, innerHeight - EDGE * 2);
    } else if (!level) {
      const r = anchor!.getBoundingClientRect();
      left = align === "end" ? r.right - w : r.left;
      if (left < EDGE || left + w > innerWidth - EDGE) left = align === "end" ? r.left : r.right - w;
      const below = innerHeight - r.bottom - EDGE * 2, above = r.top - EDGE * 2;
      if (h <= below || below >= above) {
        h = Math.min(h, below);
        top = r.bottom + EDGE;
      } else {
        h = Math.min(h, above);
        top = r.top - EDGE - h;
      }
    } else {
      const own = panels.current[level - 1]!;
      const pr = own.getBoundingClientRect();
      const item = own.querySelector(`[data-i="${pathRef.current[level - 1]}"]`)?.getBoundingClientRect() || pr;
      left = pr.right + GAP;
      if (left + w > innerWidth - EDGE) left = pr.left - GAP - w;
      top = item.top - EDGE;
    }
    return {
      left: Math.max(EDGE, Math.min(left, innerWidth - w - EDGE)),
      top: Math.max(EDGE, Math.min(top, innerHeight - h - EDGE)),
      height: h,
    };
  };

  const lists: MenuItem[][] = [items];
  for (const i of path) {
    const next = lists[lists.length - 1]![i]?.items;
    if (!next) break;
    lists.push(next);
  }
  return html`<div class="menu-layer" ref=${layer} tabIndex=${-1}>
    ${lists.map((list, level) => html`<${Panel} key=${level + ":" + path.slice(0, level).join(".")}
      level=${level} list=${list} lit=${lit[level] ?? -1} open=${path[level] ?? -1}
      setRef=${(el: HTMLElement | null) => { panels.current[level] = el; }}
      place=${place} onEnter=${onPanelEnter} onMove=${onItemMove} onLeave=${onItemLeave} onChoose=${choose} />`)}
  </div>`;
}

type PanelProps = {
  level: number; list: MenuItem[]; lit: number; open: number;
  setRef: (el: HTMLElement | null) => void;
  place: (level: number, w: number, h: number) => { left: number; top: number; height: number };
  onEnter: (level: number) => void;
  onMove: (level: number, i: number, e: PointerEvent) => void;
  onLeave: (level: number, i: number, e: PointerEvent) => void;
  onChoose: (level: number, i: number) => void;
};

function Panel({ level, list, lit, open, setRef, place, onEnter, onMove, onLeave, onChoose }: PanelProps) {
  const el = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const p = el.current!;
    const at = place(level, p.offsetWidth, p.offsetHeight);
    if (at.height < p.offsetHeight) p.style.maxHeight = `${at.height}px`;
    p.style.left = `${at.left}px`;
    p.style.top = `${at.top}px`;
    p.style.visibility = "visible";
  }, []);
  return html`<div class="menu" role="menu" ref=${(e: HTMLDivElement | null) => { el.current = e; setRef(e); }}
    onPointerEnter=${() => onEnter(level)}>
    ${list.map((it, i) => html`${it.gap && i > 0 ? html`<div class="menu-gap" role="none"></div>` : ""}
      <button type="button" tabIndex=${-1} data-i=${i}
        class=${"menu-item" + (lit === i ? " on" : "") + (it.inside ? " inside" : "")}
        role=${it.toggle ? "menuitemcheckbox" : it.checked !== undefined ? "menuitemradio" : "menuitem"}
        aria-checked=${it.checked !== undefined ? String(!!it.checked) : undefined}
        aria-haspopup=${it.items?.length ? "menu" : undefined}
        aria-expanded=${it.items?.length ? String(open === i) : undefined}
        aria-disabled=${it.disabled ? "true" : undefined}
        onPointerMove=${(e: PointerEvent) => onMove(level, i, e)}
        onPointerLeave=${(e: PointerEvent) => onLeave(level, i, e)}
        onClick=${() => onChoose(level, i)}>
        ${it.checked ? html`<${Icon} of=${I.check} />` : it.icon ? html`<${Icon} of=${it.icon} />` : html`<span class="icon"></span>`}
        <span class="menu-label">${it.label}</span>
        ${it.note ? html`<span class="menu-note">${it.note}</span>` : ""}
        ${it.items?.length ? html`<span class="menu-sub"><${Icon} of=${I.sub} /></span>` : ""}
      </button>`)}
  </div>`;
}

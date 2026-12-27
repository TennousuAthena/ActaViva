// How kinds, tags and people show: a kind is an icon in one of the soft
// colors, a tag a color, people a row of avatars (DESIGN.md › 类型和标签).
import { html } from "htm/preact";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import type { IconComponent } from "reicon-preact/createIcon";
import BookOpen from "reicon-preact/icons/BookOpen";
import Briefcase from "reicon-preact/icons/Briefcase";
import Bulb2 from "reicon-preact/icons/Bulb2";
import Call from "reicon-preact/icons/Call";
import Chart from "reicon-preact/icons/Chart";
import ChatRound from "reicon-preact/icons/ChatRound";
import Code from "reicon-preact/icons/Code";
import Film from "reicon-preact/icons/Film";
import Flag from "reicon-preact/icons/Flag";
import Folder from "reicon-preact/icons/Folder";
import Globe from "reicon-preact/icons/Globe";
import Headphones from "reicon-preact/icons/Headphones";
import Heart from "reicon-preact/icons/Heart";
import Microphone2 from "reicon-preact/icons/Microphone2";
import Note from "reicon-preact/icons/Note";
import Pen from "reicon-preact/icons/Pen";
import Podcast from "reicon-preact/icons/Podcast";
import Star from "reicon-preact/icons/Star";
import Teacher from "reicon-preact/icons/Teacher";
import Users from "reicon-preact/icons/Users";
import { Library, type TagInfo } from "./mygo";
import { Avatar } from "./avatar";
import { I, Icon } from "./icons";
import { kindList, listed, store, useDismiss } from "./ui";
import { tr } from "./i18n";

/** The icons a kind can have, with what each says. */
export const KIND_ICONS: [string, IconComponent, string][] = [
  ["users", Users, tr("会议")], ["teacher", Teacher, tr("课堂")], ["note", Note, tr("速记")], ["call", Call, tr("通话")],
  ["mic", Microphone2, tr("访谈")], ["film", Film, tr("视频")], ["podcast", Podcast, tr("播客")], ["headphones", Headphones, tr("收听")],
  ["chat", ChatRound, tr("聊天")], ["book", BookOpen, tr("读书")], ["pen", Pen, tr("写作")], ["briefcase", Briefcase, tr("工作")],
  ["bulb", Bulb2, tr("想法")], ["code", Code, tr("技术")], ["chart", Chart, tr("数据")], ["flag", Flag, tr("目标")],
  ["star", Star, tr("重要")], ["heart", Heart, tr("生活")], ["globe", Globe, tr("外出")], ["folder", Folder, tr("其他")],
];
/** The icon of a kind's icon name. */
export const kindIconOf = (k: string) => KIND_ICONS.find(([id]) => id === k)?.[1] || Folder;
const iconOf = kindIconOf;

/** Only a known color name can be interpolated into the inline style. */
const COLORS = {
  blue: tr("蓝"), green: tr("绿"), yellow: tr("黄"), orange: tr("橙"), purple: tr("紫"),
  pink: tr("粉"), teal: tr("青"), red: tr("红"), gray: tr("灰"),
};
const tint = (color: string) => Object.hasOwn(COLORS, color) ? color : "gray";
const paint = (color: string) => {
  const name = tint(color);
  return `--k-bg:var(--${name}-bg);--k-fg:var(--${name}-fg)`;
};

export const kindOf = (id: string) => kindList().find((k) => k.id === id);
/** An icon in its own color on the page background. */
export const kindInk = (color?: string) => `var(--${tint(color || "gray")}-fg)`;

/** A kind's icon on its color. */
export function KindIcon({ id, icon, color, size = 24 }: { id?: string; icon?: string; color?: string; size?: number }) {
  const k = id ? kindOf(id) : undefined;
  return html`<span class="kind-ic" style=${`${paint(color || k?.color || "gray")};--s:${size}px`} aria-hidden="true">
    <${Icon} of=${iconOf(icon || k?.icon || "folder")} /></span>`;
}

/** A kind as a small label: its icon and name, in its color. */
export function KindBadge({ id, onClick, title }: { id: string; onClick?: (e: MouseEvent) => void; title?: string }) {
  const k = kindOf(id);
  if (!k) return null;
  const body = html`<${Icon} of=${iconOf(k.icon || "folder")} />${k.name}`;
  // One that can be changed says so with a chevron, as a pop-up button does.
  return onClick
    ? html`<button class="badge pick" style=${paint(k.color || "gray")} title=${title} aria-haspopup="menu" onClick=${onClick}>${body}<${Icon} of=${I.down} /></button>`
    : html`<span class="badge" style=${paint(k.color || "gray")}>${body}</span>`;
}

/** A tag's mark on its color. */
export function TagIcon({ color, size = 24 }: { color: string; size?: number }) {
  return html`<span class="kind-ic" style=${`${paint(color)};--s:${size}px`} aria-hidden="true"><${Icon} of=${I.tag} /></span>`;
}

// MARK: - Tags

const tagStore = store<TagInfo[]>([]);
export const useTags = () => tagStore.use() || [];
export const loadTags = () => Library.tags().then((t) => tagStore.set(t)).catch(() => {});
export const tagNames = () => (tagStore.get() || []).map((t) => t.name);
export const tagColor = (name: string) => (tagStore.get() || []).find((t) => t.name === name)?.color || "gray";

/** A tag in its color; with remove, a × on hover takes it off. */
export function Tag({ name, onClick, remove }: { name: string; onClick?: (e: MouseEvent) => void; remove?: () => void }) {
  useTags();
  const body = html`<${Icon} of=${I.tag} /><span>${name}</span>`;
  return html`<span class=${"badge tag" + (remove ? " intent" : "")} style=${paint(tagColor(name))}>
    ${onClick ? html`<button class="tag-name" onClick=${onClick}>${body}</button>` : body}
    ${remove && html`<button class="tag-x reveal" aria-label=${tr`移除「${name}」`} onClick=${(e: MouseEvent) => { e.stopPropagation(); remove(); }}><${Icon} of=${I.close} /></button>`}
  </span>`;
}

// MARK: - People

/** People as overlapping avatars, the first few and how many more. */
/** Stacked faces; +N says how many more there are, unless their names are written next to them (named). */
export function Faces({ names, max = 4, size = 20, named }: { names: string[]; max?: number; size?: number; named?: boolean }) {
  if (!names.length) return null;
  const more = named ? 0 : names.length - max;
  return html`<span class="faces" style=${`--s:${size}px`} title=${listed(names)}>
    ${names.slice(0, max).map((n) => html`<${Avatar} name=${n} size=${size} key=${n} />`)}
    ${more > 0 && html`<span class="faces-more">+${more}</span>`}</span>`;
}

// MARK: - Picking a look

/** A small panel under its anchor: the icons (for a kind) and the colors. */
export function LookPop({ anchor, icon, color, close, pick }: {
  anchor: HTMLElement; icon?: string; color: string; close: () => void; pick: (icon: string, color: string) => void;
}) {
  const pop = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);
  useDismiss(pop, close);
  useLayoutEffect(() => {
    const r = anchor.getBoundingClientRect(), el = pop.current;
    if (!el) return;
    const w = el.offsetWidth, h = el.offsetHeight;
    const top = r.bottom + 8 + h > innerHeight - 8 ? Math.max(8, r.top - 8 - h) : r.bottom + 8;
    setAt({ left: Math.max(8, Math.min(r.left, innerWidth - w - 8)), top });
  }, [anchor]);
  return html`<div class="look-pop" ref=${pop} role="dialog" aria-label=${tr("图标和颜色")}
      style=${at ? `left:${at.left}px;top:${at.top}px` : "visibility:hidden;left:0;top:0"}>
    ${icon !== undefined && html`<div class="look-icons">${KIND_ICONS.map(([k, C, label]) => html`<button class=${"look-icon" + (k === icon ? " on" : "")}
      style=${paint(k === icon ? color : "gray")} title=${label} aria-label=${label} onClick=${() => pick(k, color)}><${Icon} of=${C} /></button>`)}</div>`}
    <div class="look-colors">${Object.entries(COLORS).map(([k, label]) => html`<button class=${"swatch" + (k === color ? " on" : "")}
      style=${paint(k)} title=${label} aria-label=${label} onClick=${() => pick(icon || "", k)}></button>`)}</div>
  </div>`;
}

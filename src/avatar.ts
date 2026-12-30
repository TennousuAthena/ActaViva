// Avatars (DESIGN.md › 头像): Notionists faces by Zoish (CC0) through
// DiceBear, an initial, or a photo, on one of a dozen soft colors. "我" starts
// as a Notion-style portrait; others start as a simple face, which guesses
// nothing about how they look. Everything can be changed in AvatarEditor.
import { html } from "htm/preact";
import { useMemo, useState } from "preact/hooks";
import { colors, defaultAvatar, defaultColor, drawn, inkOn, letterOf, lipsOf, parseAvatar, type AvatarCfg, type AvatarStyle } from "./portrait";
export { defaultAvatar, defaultColor, drawn, inkOn, letterOf, parseAvatar, type AvatarCfg, type AvatarStyle } from "./portrait";
import * as notionists from "@dicebear/notionists";
import * as faces from "@dicebear/notionists-neutral";
import { Library } from "./mygo";
import { I, Icon } from "./icons";
import { fail, loadPeople, mediaBase, Modal, ownerName, personOf, toast, usePeople } from "./ui";
import { tr } from "./i18n";

const colorNames = [tr("天蓝"), tr("湖水"), tr("薄荷"), tr("嫩芽"), tr("奶油"), tr("杏子"), tr("蔷薇"), tr("樱花"), tr("丁香"), tr("雾紫"), tr("燕麦"), tr("云灰")];
export const PALETTE: [string, string][] = colors.map((c, i) => [c, colorNames[i]!]);

/** The avatar someone has: theirs, or the default. */
export function avatarOf(name: string): AvatarCfg {
  const p = personOf(name);
  const me = p ? p.me : name === ownerName();
  return { ...defaultAvatar(name, me), ...(parseAvatar(p?.avatar) || {}) };
}

// MARK: - Drawing

type Part = { key: string; label: string; optional?: boolean };
export const NOTION_PARTS: Part[] = [
  { key: "hair", label: tr("发型") }, { key: "brows", label: tr("眉毛") }, { key: "eyes", label: tr("眼睛") },
  { key: "glasses", label: tr("眼镜"), optional: true }, { key: "nose", label: tr("鼻子") }, { key: "lips", label: tr("嘴巴") },
  { key: "beard", label: tr("胡子"), optional: true }, { key: "body", label: tr("衣服") },
  { key: "bodyIcon", label: tr("衣服图案"), optional: true }, { key: "gesture", label: tr("手势"), optional: true },
];
export const FACE_PARTS: Part[] = NOTION_PARTS.filter((p) => ["brows", "eyes", "glasses", "nose", "lips"].includes(p.key));

type Schema = { properties?: Record<string, { items?: { enum?: string[] } }> };
/** The choices for a part, variant01 first. */
export function variants(style: AvatarStyle, part: string): string[] {
  const schema = (style === "notion" ? notionists.schema : faces.schema) as Schema;
  const all = schema.properties?.[part]?.items?.enum || [];
  return [...all].sort((a, b) => (a.startsWith("variant") && b.startsWith("variant") ? a.localeCompare(b) : a.startsWith("variant") ? -1 : 1));
}

// The mouths a talking face swaps to, a little open and wide open
// (src/talk.ts): the first of each that isn't the face's own.
const HALF = ["variant13", "variant29", "variant01"], WIDE = ["variant25", "variant07", "variant27"];

/**
 * Someone's avatar, size px across. cfg draws that instead of theirs. With
 * talk, it moves while they speak: a face of 32px or more opens its mouth,
 * a smaller one or one without a drawn mouth gets a ring.
 */
export function Avatar({ name, size = 40, cfg, talk }: { name: string; size?: number; cfg?: AvatarCfg; talk?: boolean }) {
  usePeople();
  const a = cfg || avatarOf(name);
  const color = a.color || defaultColor(name);
  const style = `--s:${size}px;background:${color}`;
  const talker = talk ? name : undefined;
  if (a.style === "photo" && a.photo && mediaBase()) {
    return html`<span class="avatar" data-talker=${talker} style=${style} aria-hidden="true"><img src=${mediaBase() + "avatars/" + a.photo} alt="" draggable=${false} /></span>`;
  }
  if (a.style === "initial") {
    return html`<span class="avatar letter" data-talker=${talker} style=${style + `;color:${inkOn(color)}`} aria-hidden="true">${letterOf(name)}</span>`;
  }
  const look = a.style === "notion" ? "notion" : "face", seed = a.seed || name;
  const svg = drawn(look, seed, a.parts);
  if (talk && size >= 32) {
    const own = lipsOf(look, seed, a.parts);
    const [half, wide] = [HALF, WIDE].map((ms) => drawn(look, seed, { ...(a.parts || {}), lips: ms.find((m) => m !== own)! }));
    return html`<span class="avatar talks" data-talker=${name} style=${style} aria-hidden="true">
      <span class="mouth" dangerouslySetInnerHTML=${{ __html: svg }}></span>
      <span class="mouth m1" dangerouslySetInnerHTML=${{ __html: half! }}></span>
      <span class="mouth m2" dangerouslySetInnerHTML=${{ __html: wide! }}></span></span>`;
  }
  return html`<span class="avatar" data-talker=${talker} style=${style} aria-hidden="true" dangerouslySetInnerHTML=${{ __html: svg }}></span>`;
}

// MARK: - Editor

const STYLES: [AvatarStyle, string][] = [["notion", tr("插画")], ["face", tr("简笔")], ["initial", tr("首字")], ["photo", tr("照片")]];

export function AvatarEditor({ name, close }: { name: string; close: () => void }) {
  const me = personOf(name)?.me ?? name === ownerName();
  const [a, setA] = useState<AvatarCfg>(() => avatarOf(name));
  const style = a.style || "face";
  const parts = style === "notion" ? NOTION_PARTS : FACE_PARTS;
  const [part, setPart] = useState(parts[0]!.key);
  const cur = parts.find((p) => p.key === part) || parts[0]!;
  const [busy, setBusy] = useState(false);
  const set = (x: Partial<AvatarCfg>) => setA({ ...a, ...x });
  const setStyle = (s: AvatarStyle) => {
    setA({ ...a, style: s, parts: s === a.style ? a.parts : {} });
    if (s === "notion" || s === "face") setPart((s === "notion" ? NOTION_PARTS : FACE_PARTS)[0]!.key);
  };
  const choices = useMemo(() => (style === "notion" || style === "face" ? variants(style, cur.key) : []), [style, cur.key]);
  const pick = (v: string) => set({ parts: { ...(a.parts || {}), [cur.key]: v } });
  const shuffle = () => set({ seed: Math.random().toString(36).slice(2, 10), parts: {} });
  const photo = async () => {
    try { const f = await Library.chooseAvatarPhoto(); if (f) set({ style: "photo", photo: f }); } catch (e) { fail(e); }
  };
  const save = async (cfg: AvatarCfg | null) => {
    setBusy(true);
    try {
      await Library.setAvatar(name, cfg ? JSON.stringify(cfg) : "");
      await loadPeople();
      toast(tr("头像已更新"));
      close();
    } catch (e) { fail(e); }
    setBusy(false);
  };
  const thumb = (v: string) => ({ ...a, parts: { ...(a.parts || {}), [cur.key]: v } });
  const picked = a.parts?.[cur.key];
  return html`<${Modal} title=${tr("头像")} wide onClose=${close}>
    <div class="av-edit">
      <div class="av-preview"><${Avatar} name=${name} size=${80} cfg=${a} /></div>
      <div class="av-side">
        <div class="row">
          <div class="seg" role="tablist">${STYLES.map(([k, l]) => html`<button class=${"chip" + (style === k ? " on" : "")} role="tab"
            aria-selected=${style === k} onClick=${() => (k === "photo" && !a.photo ? photo() : setStyle(k))}>${l}</button>`)}</div>
          <span class="grow"></span>
          ${(style === "notion" || style === "face") && html`<button class="btn sm quiet" onClick=${shuffle}><${Icon} of=${I.shuffle} />${tr("随机更换")}</button>`}
        </div>
        <div class="swatches" role="radiogroup" aria-label=${tr("颜色")}>
          ${PALETTE.map(([c, l]) => html`<button class=${"swatch" + (a.color === c ? " on" : "")} role="radio" aria-checked=${a.color === c}
            title=${l} style=${`background:${c}`} onClick=${() => set({ color: c })}></button>`)}
          <label class=${"swatch any" + (a.color && !PALETTE.some(([c]) => c === a.color) ? " on" : "")} title=${tr("其他颜色")}>
            <${Icon} of=${I.color} /><input type="color" value=${a.color || "#D4E2F7"} onInput=${(e: Event) => set({ color: (e.target as HTMLInputElement).value })} /></label>
        </div>
      </div>
    </div>
    ${(style === "notion" || style === "face") && html`<div class="av-parts">
      <div class="seg wrap">${parts.map((p) => html`<button class=${"chip" + (p.key === cur.key ? " on" : "")} onClick=${() => setPart(p.key)}>${p.label}</button>`)}</div>
      <div class="av-grid" role="radiogroup" aria-label=${cur.label}>
        ${cur.optional && html`<button class=${"av-cell none" + (picked === "none" ? " on" : "")} role="radio" aria-checked=${picked === "none"} title=${tr("无")}
          onClick=${() => pick("none")}><${Avatar} name=${name} size=${48} cfg=${thumb("none")} /></button>`}
        ${choices.map((v, i) => html`<button class=${"av-cell" + (picked === v ? " on" : "")} role="radio" aria-checked=${picked === v}
          title=${`${cur.label} ${i + 1}`} onClick=${() => pick(v)}><${Avatar} name=${name} size=${48} cfg=${thumb(v)} /></button>`)}
      </div>
    </div>`}
    ${style === "photo" && html`<div class="av-parts"><button class="btn" onClick=${photo}><${Icon} of=${I.photo} />${a.photo ? tr("更换照片…") : tr("选择照片…")}</button></div>`}
    <div class="acts">
      <button class="btn quiet" disabled=${busy} onClick=${() => save(null)} title=${me ? tr("插画头像") : tr("简笔头像")}>${tr("恢复默认")}</button>
      <span class="grow"></span>
      <button class="btn" onClick=${close}>${tr("取消")}</button>
      <button class="btn primary" disabled=${busy} onClick=${() => save(a)}>${tr("保存")}</button>
    </div>
  </${Modal}>`;
}

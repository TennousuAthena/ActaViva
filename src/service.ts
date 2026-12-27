// What the settings of both kinds of service share: where a service's content
// goes, said before it is used (Reach in internal/core/providers.go), and the
// list a model is picked from.
import { html } from "htm/preact";
import { useState } from "preact/hooks";
import type { ModelInfo, Reach } from "./mygo";
import { I, Icon } from "./icons";
import { value } from "./ui";
import { sentences, tr } from "./i18n";

export type What = "asr" | "llm";
export type Models = { list: ModelInfo[]; error: string } | null;
export const HERE: Reach = { where: "here", host: "", plain: false };

// MARK: - Where it goes

/** Where what a service gets goes, in a few words. */
export function Where({ what, reach: r }: { what: What; reach: Reach }) {
  const text = r.where === "here" && r.host ? tr`本机 · ${r.host}` : r.where === "here" ? (what === "asr" ? tr("录音不离开本机") : tr("内容不离开本机")) : r.where === "relay" ? tr`经 ${r.host} 上传` : tr`上传到 ${r.host}`;
  return html`<span class=${"where" + (r.where === "here" ? "" : " out")}><${Icon} of=${r.where === "here" ? I.local : I.cloud} />${text}</span>`;
}

/** Tells, before a service is used, who will have the recordings. */
export function Privacy({ what, reach: r, name }: { what: What; reach: Reach; name: string }) {
  const asr = what === "asr";
  if (r.where === "here") {
    return r.host ? html`<div class="privacy" role="note"><${Icon} of=${I.local} /><div><b>${tr("此服务运行在本机")}</b>
      <p>${asr ? tr("如果它会转发到其他服务，录音也会上传，对方可以读取。") : tr("如果它会转发到其他服务，原文和纪要也会上传，对方可以读取。")}</p></div></div>` : null;
  }
  const title = r.where === "device" ? (asr ? tr("录音会发送到另一台设备") : tr("原文和纪要会发送到另一台设备"))
    : asr ? tr`录音会上传到 ${name}` : r.where === "relay" && r.host === "magpie" ? tr`原文和纪要会经 ${r.host} 上传` : tr`原文和纪要会上传到 ${name}`;
  const what_ = asr ? tr`转写时，整段录音会发送到 ${r.host}。` : r.where === "relay" ? tr`${r.host === "magpie" ? "magpie" : name} 会把录音的全部原文和纪要转发给所选模型的服务方。` : tr`生成纪要和问答时，录音的全部原文和纪要会发送到 ${r.host}。`;
  const read = r.where === "device" ? tr("能管理该设备的人可以读取这些内容。") : tr("服务方可以读取这些内容。");
  return html`<div class="privacy" role="note"><${Icon} of=${I.cloud} /><div>
    <b>${title}</b>
    <p>${sentences(what_, read, r.plain && r.where !== "relay" && tr("连接未加密，同一网络中的其他人也可能看到。"))}</p>
    <p>${asr ? tr("涉及他人隐私或机密的录音，建议使用本机转写。") : tr("涉及他人隐私或机密的录音，建议使用本机的模型。")}</p></div></div>`;
}

// MARK: - Its models

/** A service's models, one of them chosen; a long list narrows as one types. */
export function PickModel({ models, value: v, set, fallback }: { models: Models; value: string; set: (id: string) => void; fallback: boolean }) {
  const [q, setQ] = useState("");
  if (models === null) return html`<div class="mdls-wait"><${Icon} of=${I.loader} spin />${tr("正在获取模型")}</div>`;
  const all = v && !models.list.some((m) => m.id === v) ? [{ id: v }, ...models.list] : models.list;
  const k = q.trim().toLowerCase();
  const shown = all.filter((m) => !k || m.id.toLowerCase().includes(k) || (m.label || "").toLowerCase().includes(k));
  const row = (id: string, label: string) => html`<button class=${"mdl" + (v === id ? " on" : "")} role="radio" aria-checked=${v === id ? "true" : "false"} key=${id} onClick=${() => set(id)}>
    <${Icon} of=${v === id ? I.done : I.open} filled=${v === id} /><span class="grow trim">${label}</span></button>`;
  return html`<div>
    ${(all.length > 6 || !all.length) && html`<input class="input mdls-find" placeholder=${all.length ? tr("搜索模型") : tr("输入模型名")} aria-label=${tr("模型")} value=${all.length ? q : v}
      onInput=${(e: Event) => (all.length ? setQ(value(e)) : set(value(e).trim()))} />`}
    ${all.length > 0 && html`<div class="mdls" role="radiogroup" aria-label=${tr("模型")}>
      ${fallback && !k && row("", tr("默认模型"))}
      ${shown.slice(0, 60).map((m) => row(m.id, m.label && m.label !== m.id ? `${m.label} · ${m.id}` : m.id))}
      ${k && !all.some((m) => m.id.toLowerCase() === k) && row(q.trim(), tr`使用「${q.trim()}」`)}</div>`}
    ${models.error && html`<p class="mdls-note dim">${models.error}</p>`}</div>`;
}

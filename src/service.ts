// What the settings of both kinds of service share: where a service's content
// goes, said before it is used (Reach in internal/core/providers.go), and the
// list a model is picked from.
import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import type { ModelInfo, Reach } from "./mygo";
import { I, Icon } from "./icons";
import { value } from "./ui";
import { sentences, tr } from "./i18n";

export type What = "asr" | "llm";
export type Models = { list: ModelInfo[]; error: string } | null;

// The built-in catalog records the actual precision in the repository ID.
// Leave custom models alone and keep the original ID for requests.
export function builtinModelLabel(id: string): string {
  const m = /^aufklarer\/Qwen3-ASR-(0\.6|1\.7)B-MLX-([48])bit$/i.exec(id);
  if (m) return "Qwen3-ASR " + m[1] + "B (" + m[2] + "-bit)";
  return id;
}

// Keep the field visible while an optional-key service is being corrected.
export function useKeyPrompt(models: Models, supplied: boolean) {
  const rejected = models?.error === tr("API Key 无效");
  const [prompt, setPrompt] = useState(false);
  useEffect(() => { if (rejected) setPrompt(true); }, [rejected]);
  const message = supplied ? tr("API Key 无效") : tr("请填写 API Key");
  return { keyBad: rejected, promptKey: prompt || rejected, keyError: message };
}

// MARK: - Where it goes

export type Tone = "good" | "info" | "error";
export const toneIcon = { good: I.done, info: I.info, error: I.error };
export const reachTone = (r: Reach): Tone => r.where === "invalid" ? "error" : r.where === "here" && !r.host ? "good" : "info";

export function Signal({ tone, text }: { tone: Tone; text: string }) {
  return html`<span class="signal" data-tone=${tone}><${Icon} of=${toneIcon[tone]} /><span>${text}</span></span>`;
}

// Show one short state. The editor retains the recipient and full disclosure.
export function Where({ what, reach: r, error, review }: { what: What; reach: Reach; error?: string; review?: boolean }) {
  const text = r.where === "invalid" ? tr("地址无效") : r.where === "here" && r.host ? tr`本机接口 · ${r.host}`
    : r.where === "here" ? (what === "asr" ? tr("本机转写") : tr("本机处理"))
    : r.where === "relay" ? tr`经 ${r.host} 上传` : tr`上传到 ${r.host}`;
  const label = r.where === "invalid" ? text : review ? tr("待确认") : r.where === "cloud" || r.where === "relay" ? tr("云端") : text;
  return html`<span class="where" title=${error || text}>
    ${error ? html`<${Signal} tone="error" text=${error} />` : html`<${Signal} tone=${review && r.where !== "invalid" ? "info" : reachTone(r)} text=${label} />`}
    ${!error && r.plain && html`<${Signal} tone="error" text=${tr("连接未加密")} />`}
  </span>`;
}

/** Describe this service only. Local transcription does not imply local notes. */
export function Privacy({ what, reach: r, accepted }: { what: What; reach: Reach; accepted?: boolean }) {
  const [expanded, expand] = useState(false);
  const tone = reachTone(r);
  if (tone === "error") return html`<div class="svc-err" role="alert"><${Signal} tone="error" text=${tr("地址无效")} /></div>`;
  const audio = what === "asr", local = tone === "good", gateway = r.where === "here" && !!r.host;
  const title = local ? (audio ? tr("录音仅在本机转写") : tr("此模型仅在本机处理文字"))
    : gateway ? tr`本机接口 · ${r.host}` : audio ? (r.where === "relay" ? tr`录音会经 ${r.host} 上传` : tr`录音会上传至 ${r.host}`)
    : r.where === "relay" ? tr`原文和纪要会经 ${r.host} 上传` : tr`原文和纪要会发送至 ${r.host}`;
  const who = local ? "" : gateway ? (audio ? tr("如果它会转发到其他服务，录音也会上传，对方可以读取。") : tr("如果此服务转发文字，接收方也可以读取。"))
    : r.where === "device" ? tr("能管理该设备的人可以读取这些内容。") : tr("服务方可以读取这些内容。");
  const body = audio ? sentences(!local && tr("转写服务会收到整段录音。"), who)
    : sentences(tr("开启实时转写后，纪要模型会分批接收转写文字，自动生成实时总结，不接收音频。"),
        tr("生成纪要、问答和洞察时，模型会接收相关原文和纪要。"), who);
  return html`${accepted && html`<button class="privacy-toggle" data-tone=${tone} aria-expanded=${expanded} onClick=${() => expand(!expanded)}>
    <${Icon} of=${toneIcon[tone]} />${tr("使用范围")}<${Icon} of=${expanded ? I.up : I.down} /></button>`}
  ${(!accepted || expanded) && html`<div class="privacy" role="note" data-tone=${tone}>
    <${Icon} of=${toneIcon[tone]} /><div><b>${title}</b>${body && html`<p>${body}</p>`}</div>
  </div>`}${r.plain && html`<div class="svc-err" role="alert"><${Signal} tone="error" text=${tr("连接未加密，同一网络中的其他人也可能看到。")} /></div>`}`;
}

// MARK: - Its models

/** A service's models, one of them chosen; a long list narrows as one types. */
export function PickModel({ models, value: v, set, fallback }: { models: Models; value: string; set: (id: string) => void; fallback: boolean }) {
  const [q, setQ] = useState("");
  if (models === null) return html`<div class="mdls-wait"><${Icon} of=${I.loader} spin />${tr("正在获取模型")}</div>`;
  const all = models.list.length && v && !models.list.some((m) => m.id === v) ? [{ id: v }, ...models.list] : models.list;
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
    ${models.error && html`<p class="mdls-note" role="alert"><${Signal} tone="error" text=${models.error} /></p>`}</div>`;
}

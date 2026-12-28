import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import { Library, type ProjectInfo, type UpdateResult } from "./mygo";
import { I, Icon } from "./icons";
import { lang, tr } from "./i18n";
import { copyText, fail, md, Modal, toast } from "./ui";
import { Signal } from "./service";
import appIcon from "../resources/icon.svg";

// Bundled locally. Only load a document when the user opens it.
const documents = {
  license: { title: tr("开源协议"), icon: I.note, read: () => import("../LICENSE?raw") },
  notices: { title: tr("第三方许可"), icon: I.words, read: () => import("../resources/licenses.txt?raw") },
  privacy: { title: tr("隐私政策"), icon: I.privacy, read: () => lang === "en" ? import("../docs/privacy.md?raw")
    : lang === "zh-Hant" ? import("../docs/privacy.zh-TW.md?raw") : import("../docs/privacy.zh-CN.md?raw") },
};
type DocumentKey = keyof typeof documents;

function Reader({ name, close }: { name: DocumentKey; close: () => void }) {
  const [body, setBody] = useState("");
  useEffect(() => {
    let active = true;
    documents[name].read().then(r => { if (active) setBody(r.default); }).catch(() => { if (active) setBody(tr("无法读取文档")); });
    return () => { active = false; };
  }, [name]);
  return html`<${Modal} wide onClose=${close}>
    <div class="row about-reader-head"><h3 class="grow">${documents[name].title}</h3>
      <button class="ibtn" aria-label=${tr("关闭")} onClick=${close} autofocus><${Icon} of=${I.close} /></button></div>
    <div class="about-reader selectable" tabindex="0">${!body ? html`<${Icon} of=${I.loader} spin />` : name === "privacy"
      ? html`<div class="md" dangerouslySetInnerHTML=${{ __html: md(body.replace(/^# .*\n/, "")) }}></div>`
      : html`<pre>${body}</pre>`}</div>
  </${Modal}>`;
}

export function AboutPanel() {
  const [info, setInfo] = useState<ProjectInfo | null>(null);
  const [reading, read] = useState<DocumentKey | null>(null);
  const [busy, setBusy] = useState(false);
  const [update, setUpdate] = useState<UpdateResult | null>(null);
  useEffect(() => { Library.project().then(setInfo).catch(fail); }, []);
  const open = (page: "website" | "github" | "releases" | "latest") => Library.openProject(page).catch(() => toast(tr("无法打开网页"), { bad: true }));
  const check = async () => {
    if (busy) return;
    setBusy(true);
    setUpdate(null);
    try { setUpdate(await Library.checkUpdate()); }
    catch { setUpdate({ state: "failed", text: tr("无法检查更新，请稍后重试") }); }
    finally { setBusy(false); }
  };
  const available = update?.state === "available";
  return html`<section class="about-panel">
    <header class="row about-app">
      <img src=${appIcon} width="64" height="64" alt="" />
      <div class="grow">
        <h2 class="sec-h">${tr("记得")}${info?.development && html`<span class="about-dev">${tr("开发版")}</span>`}</h2>
        ${info && html`<button class="about-version dim" title=${tr("复制版本信息") + " · " + info.build} onClick=${() => copyText(info.build)}>
          <span>${tr`版本 ${info.version}`}</span>${info.commit && html`<span class="about-commit">${info.commit}</span>`}
        </button>`}
      </div>
      <button class="btn" disabled=${busy} onClick=${available ? () => open("latest") : check}>
        ${busy && html`<${Icon} of=${I.loader} spin />`}${busy ? tr("正在检查") : available ? tr("查看新版") : tr("检查更新")}
        ${available && html`<${Icon} of=${I.external} />`}</button>
    </header>
    <div class="about-status" role="status" aria-live="polite">${update && html`<${Signal} text=${update.text}
      tone=${update.state === "failed" ? "error" : available || update.state === "current" ? "good" : "info"} />`}</div>
    <div class="about-links">
      ${(["website", "github"] as const).map(page => {
        const label = page === "website" ? tr("官网") : "GitHub";
        return html`<div class="row" key=${page}>
          <button class="about-link grow" onClick=${() => open(page)}><${Icon} of=${I[page]} />
            <span class="about-url"><span>${label}</span><span>${info?.[page]}</span></span><${Icon} of=${I.external} /></button>
          <button class="ibtn" title=${tr("复制网址")} aria-label=${tr("复制网址") + " · " + label} disabled=${!info}
            onClick=${() => info && copyText(info[page])}><${Icon} of=${I.copy} /></button>
        </div>`;
      })}
      <button class="about-link" onClick=${() => open("releases")}><${Icon} of=${I.releases} /><span class="grow">${tr("版本历史")}</span><${Icon} of=${I.external} /></button>
      ${(Object.keys(documents) as DocumentKey[]).map(k => html`<button class="about-link" key=${k} onClick=${() => read(k)}>
        <${Icon} of=${documents[k].icon} /><span class="grow">${documents[k].title}</span>${k === "license" && html`<span class="dim">MIT</span>`}${k === "notices" && html`<span class="dim">Qwen3-ASR · Apache-2.0</span>`}<${Icon} of=${I.sub} /></button>`)}
    </div>
    <p class="dim about-copyright">© 2026 TennousuAthena</p>
    ${reading && html`<${Reader} name=${reading} close=${() => read(null)} />`}
  </section>`;
}

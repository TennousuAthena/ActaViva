import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import { Library, type ProjectInfo } from "./mygo";
import { updates } from "./updates";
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
  const status = updates.use();
  const [saving, setSaving] = useState(false);
  const [checkedHere, setCheckedHere] = useState(false);
  useEffect(() => { Library.project().then(setInfo).catch(fail); }, []);
  const open = (page: "website" | "github" | "releases" | "latest") => Library.openProject(page).catch(() => toast(tr("无法打开网页"), { bad: true }));
  const setChecks = (enabled: boolean) => {
    setSaving(true);
    Library.setUpdateChecks(enabled).catch(fail).finally(() => setSaving(false));
  };
  const check = () => { setCheckedHere(true); Library.checkUpdate().catch(fail); };
  const { result, phase, percent = 0, problem, can_install } = status || {};
  const available = result?.state === "available" && problem !== "check" && problem !== "rollback";
  const busy = phase === "checking" || phase === "installing";
  const ready = phase === "ready";
  const action = ready ? () => Library.restartForUpdate().catch(fail)
    : !available ? check : can_install ? () => Library.installUpdate(result.version).catch(fail) : () => open("latest");
  const label = phase === "checking" ? tr("正在检查") : phase === "installing" ? (percent === 100 ? tr("正在验证并安装") : tr`下载中 · ${percent}%`)
    : ready ? tr("重启生效") : !available ? tr("检查更新") : problem === "install" ? tr("重试") : can_install ? tr("立即更新") : tr("查看新版");
  const problemText = problem === "check" ? tr("无法检查更新，请稍后重试") : problem === "install" ? tr("更新失败，已保留当前版本")
    : problem === "rollback" ? tr("新版启动失败，已恢复上一版本") : "";
  const message = ready ? tr`版本 ${result?.version} 已就绪` : busy ? ""
    : available ? tr`新版本 ${result.version}` : checkedHere && !problem ? result?.text : "";
  return html`<section class="about-panel">
    <header class="row about-app">
      <img src=${appIcon} width="64" height="64" alt="" />
      <div class="grow">
        <h2 class="sec-h">${tr("记得")}${info?.development && html`<span class="about-dev">${tr("开发版")}</span>`}</h2>
        ${info && html`<button class="about-version dim" title=${tr("复制版本信息") + " · " + info.build} onClick=${() => copyText(info.build)}>
          <span>${tr`版本 ${info.version}`}</span>${info.commit && html`<span class="about-commit">${info.commit}</span>`}
        </button>`}
      </div>
      <div class="about-updater intent">
        <div class="row">
          ${available && !busy && !ready && html`<button class=${problem ? "ibtn" : "ibtn reveal"} title=${tr("重新检查")} aria-label=${tr("重新检查")} onClick=${check}><${Icon} of=${I.redo} /></button>`}
          <button class=${"btn" + (available && can_install && !busy ? " primary" : "")} aria-busy=${busy} disabled=${!status || busy} onClick=${action}>
            ${busy && html`<${Icon} of=${I.loader} spin />`}${label}
            ${available && !can_install && !busy && html`<${Icon} of=${I.external} />`}</button>
        </div>
        <div class="about-status dim" role="status" aria-live="polite">${message}${phase === "installing" && html`<span class="bar" role="progressbar" aria-label=${tr("下载进度")} aria-valuenow=${percent} aria-valuemin="0" aria-valuemax="100"><i style=${{ width: `${percent}%` }}></i></span>`}</div>
      </div>
    </header>
    ${problemText && !busy && html`<div class="about-error" role="alert"><${Signal} text=${problemText} tone="error" /></div>`}
    <div class="about-links">
      <label class="about-link" id="set-updates">
        <${Icon} of=${I.redo} /><span class="grow">${tr("自动检查更新")}</span>
        <input type="checkbox" class="toggle" checked=${!!status?.preference.enabled} disabled=${!status || saving}
          onChange=${(e: Event) => setChecks((e.currentTarget as HTMLInputElement).checked)} />
      </label>
      ${(["website", "github"] as const).map(page => {
        const label = page === "website" ? tr("官网") : "GitHub";
        return html`<div class="about-site intent" key=${page}>
          <button class="about-link" title=${info?.[page]} onClick=${() => open(page)}><${Icon} of=${I[page]} />
            <span class="grow">${label}</span><${Icon} of=${I.external} /></button>
          ${info && html`<button class="ibtn reveal" title=${tr("复制网址")} aria-label=${tr("复制网址") + " · " + label}
            onClick=${() => copyText(info[page])}><${Icon} of=${I.copy} /></button>`}
        </div>`;
      })}
      <button class="about-link" onClick=${() => open("releases")}><${Icon} of=${I.releases} /><span class="grow">${tr("版本历史")}</span><${Icon} of=${I.external} /></button>
      ${(Object.keys(documents) as DocumentKey[]).map(k => html`<button class="about-link" key=${k} onClick=${() => read(k)}>
        <${Icon} of=${documents[k].icon} /><span class="grow">${documents[k].title}</span>${k === "license" && html`<span class="dim">MIT</span>`}<${Icon} of=${I.sub} /></button>`)}
    </div>
    <p class="dim about-copyright">© 2026 TennousuAthena</p>
    ${reading && html`<${Reader} name=${reading} close=${() => read(null)} />`}
  </section>`;
}

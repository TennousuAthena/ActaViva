// Settings tabs share the same navigation as the app menu.
import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import { Library, type PublicSettings } from "./mygo";
import { I, Icon, type IconType } from "./icons";
import { ModelsPanel, NO_ENGINE } from "./models";
import { AgentPanel } from "./agent";
import { AboutPanel } from "./about";
import { useUpdateBadge } from "./updates";
import { fail, listed, loadPeople, loadStatus, nav, onMac, onWindows, status as statusStore, toast, value } from "./ui";
import { KindsPanel, TagsPanel, VocabPanel } from "./words";
import { lang, tr } from "./i18n";

const folderLabel = () => onMac ? tr("在访达中显示") : onWindows ? tr("在文件资源管理器中显示") : tr("打开文件夹");

/** The languages of the app, each in its own. */
const LANGS = [["zh-Hans", "简体中文"], ["zh-Hant", "繁體中文"], ["en", "English"]]; // i18n:off

type Form = PublicSettings & { aliases_text: string };
const TABS: [string, string, IconType][] = [["general", tr("通用"), I.settings], ["models", tr("模型"), I.models], ["words", tr("词表"), I.words], ["kinds", tr("分类"), I.kinds], ["agent", "Agent", I.agent], ["about", tr("关于"), I.info]];

const Head = ({ icon, children }: { icon: IconType; children: unknown }) => html`<h2 class="sec-h"><${Icon} of=${icon} />${children}</h2>`;

/** A folder as people read it: ~ for the home folder. */
const homeShort = (p: string) => p.replace(/^\/Users\/[^/]+/, "~");

export function SettingsPage({ tab = "general" }: { tab?: string }) {
  if (tab === "ai") tab = "models";
  const hasUpdate = useUpdateBadge();
  const st = statusStore.use();
  const [s, setS] = useState<Form | null>(null);
  const fromPublic = (p: PublicSettings): Form => ({ ...p, aliases_text: listed(p.owner_aliases) });
  const load = () => Library.settings().then((p) => setS(fromPublic(p))).catch(fail);
  useEffect(() => { load(); }, []);
  const tabs = html`<div class="tabs settings-tabs" role="tablist">${TABS.map(([k, l, icon]) => html`<button class=${"chip" + (tab === k ? " on" : "")} role="tab"
    aria-selected=${tab === k} onClick=${() => nav(k === "general" ? "#/settings" : `#/settings?tab=${k}`, { replace: true })}><${Icon} of=${icon} />${l}
    ${k === "about" && tab !== k && hasUpdate && html`<span class="update-dot" role="img" aria-label=${tr("有新版本")}></span>`}</button>`)}</div>`;
  if (!s) return html`<div class="page narrow"><header class="head"><h1>${tr("设置")}</h1></header>${tabs}<div class="empty"><${Icon} of=${I.loader} spin /></div></div>`;
  // Every change here is kept as it's made: no save buttons.
  const save = async (patch: Partial<Form>, done = tr("已保存")) => {
    const f = { ...s, ...patch };
    try {
      const p = await Library.saveSettings({
        changed: Object.keys(patch).map((k) => k === "aliases_text" ? "owner_aliases" : k),
        owner_name: f.owner_name, owner_aliases: f.aliases_text.split(lang === "en" ? /[,，、]/ : /[,，、\s]+/).map((x) => x.trim()).filter(Boolean), language: f.language,
        export_folder: f.export_folder, watch_folders: f.watch_folders,
      });
      setS(fromPublic(p));
      if (done) toast(done);
      loadStatus();
      loadPeople();
    } catch (e) { fail(e); load(); }
  };
  // A field is kept when it's left (or on return) and has changed.
  const keepOnLeave = (field: "owner_name" | "aliases_text", saved: string) => ({
    onBlur: (e: Event) => { const v = value(e).trim(); if (v !== saved && (field !== "owner_name" || v)) save({ [field]: v }); },
    onKeyDown: (e: KeyboardEvent) => { if (e.key === "Enter") (e.target as HTMLInputElement).blur(); },
  });
  const addWatch = async () => {
    const f = await Library.chooseFolder(tr("自动导入")).catch(fail);
    if (f && !s.watch_folders.includes(f)) save({ watch_folders: [...s.watch_folders, f] }, tr("已添加"));
  };
  const pickExport = async () => {
    const f = await Library.chooseFolder(tr("导出 Markdown")).catch(fail);
    if (f) save({ export_folder: f });
  };
  const setAutofix = async (on: boolean) => {
    try { await Library.setVocabAutofix(on); setS({ ...s, vocab_autofix: on }); } catch (e) { fail(e); }
  };
  const setAppearance = async (appearance: string) => {
    try {
      await Library.setAppearance(appearance);
      setS((current) => current && { ...current, appearance });
    } catch (e) { fail(e); load(); }
  };
  const folderRow = (path: string, label: string, tip: string, remove?: () => void) => html`<div class="folder-row intent" key=${path}>
    <${Icon} of=${label ? I.inbox : I.folder} /><span class="grow" title=${tip}>${label && html`<b>${label}</b>`}<span class="path">${homeShort(path)}</span></span>
    <button class="btn sm quiet reveal" onClick=${() => Library.openFolder(path).catch(fail)}>${folderLabel()}</button>
    ${remove && html`<button class="ibtn reveal" aria-label=${tr("停止自动导入")} title=${tr("停止自动导入")} onClick=${remove}><${Icon} of=${I.close} /></button>`}
  </div>`;
  return html`<div class="page narrow">
    <header class="head"><h1>${tr("设置")}</h1></header>
    ${tabs}
    ${tab === "general" && html`
      <section class="set">
        <${Head} icon=${I.local}>${tr("本机")}<//>
        <div class="form">
          <label class="lbl" for="app-lang">${tr("语言")}</label><select id="app-lang" class="input" value=${s.shown} onChange=${(e: Event) => Library.setLanguage(value(e)).catch(fail)}>
            <option value="">${tr("跟随系统")}</option>${LANGS.map(([v, n]) => html`<option value=${v} lang=${v}>${n}</option>`)}</select>
          <label class="lbl" for="app-appearance">${tr("外观")}</label>
          <select id="app-appearance" class="input" value=${s.appearance} onChange=${(e: Event) => setAppearance(value(e))}>
            <option value="system">${tr("跟随系统")}</option>
            <option value="light">${tr("浅色")}</option>
            <option value="dark">${tr("深色")}</option>
          </select>
          ${!s.portable && html`<label class="lbl" for="mac-login">${tr("登录时打开")}</label>
          <div><input id="mac-login" type="checkbox" class="toggle" checked=${s.open_at_login} title=${tr("登录后自动处理新录音")}
            onChange=${async (e: Event) => { const on = (e.target as HTMLInputElement).checked; try { await Library.setOpenAtLogin(on); setS({ ...s, open_at_login: on }); } catch (x) { fail(x); load(); } }} /></div>`}
          ${st && !st.speech && html`<span class="lbl">${tr("区分说话人")}</span><span class="signal" data-tone="error" title=${NO_ENGINE}><${Icon} of=${I.error} />${tr("不可用")}</span>`}
          <span class="lbl">${tr("录音库")}</span><div class="row wrap"><span class="path grow">${homeShort(s.home)}</span>
            <button class="btn sm quiet" onClick=${() => Library.openLibraryFolder().catch(fail)}><${Icon} of=${I.folder} />${folderLabel()}</button></div>
        </div>
      </section>
      <section class="set">
        <${Head} icon=${I.user}>${tr("我")}<//>
        <div class="form">
          <label class="lbl" for="me-name">${tr("名字")}</label><input id="me-name" class="input" value=${s.owner_name} key=${"n" + s.owner_name} ...${keepOnLeave("owner_name", s.owner_name)} />
          <label class="lbl" for="me-alias">${tr("别名")}</label><input id="me-alias" class="input" placeholder=${tr("昵称、英文名")} value=${s.aliases_text} key=${"a" + s.aliases_text} ...${keepOnLeave("aliases_text", s.aliases_text)} />
        </div>
      </section>
      <section class="set">
        <${Head} icon=${I.inbox}>${tr("自动导入")}<//>
        <div class="folders">
          ${folderRow(s.inbox, tr("收件箱"), tr("放入的文件会移到录音库"))}
          ${s.watch_folders.map((f) => folderRow(f, "", tr("自动导入新文件，原文件保留"), () => save({ watch_folders: s.watch_folders.filter((x) => x !== f) }, tr("已停止自动导入"))))}
        </div>
        <div class="row"><button class="btn" onClick=${addWatch}><${Icon} of=${I.add} />${tr("文件夹…")}</button></div>
      </section>
      <section class="set">
        <${Head} icon=${I.export}>${tr("自动导出 Markdown")}<//>
        ${s.export_folder ? html`<div class="folders">${folderRow(s.export_folder, "", tr("纪要生成或修改后自动导出"))}</div>
          <div class="row"><button class="btn" onClick=${pickExport}>${tr("更改文件夹…")}</button>
            <button class="btn" onClick=${async () => { try { const n = await Library.exportAll(s.export_folder); toast(tr`已导出 ${n} 条`); } catch (e) { fail(e); } }}><${Icon} of=${I.export} />${tr("立即全部导出")}</button>
            <button class="btn quiet" onClick=${() => save({ export_folder: "" }, tr("已停止导出"))}>${tr("停止导出")}</button></div>`
          : html`<div class="row"><button class="btn" title=${tr("纪要生成或修改后自动导出")} onClick=${pickExport}><${Icon} of=${I.folder} />${tr("选择文件夹…")}</button></div>`}
      </section>`}
    ${tab === "models" && html`<${ModelsPanel} s=${s} saved=${(p: PublicSettings) => setS(fromPublic(p))} />`}
    ${tab === "words" && html`<${VocabPanel} autofix=${s.vocab_autofix} setAutofix=${setAutofix} />`}
    ${tab === "kinds" && html`<${KindsPanel} /><${TagsPanel} />`}
    ${tab === "about" && html`<${AboutPanel} />`}
    ${tab === "agent" && html`<${AgentPanel} mode=${s.agent} saved=${(agent: string) => setS({ ...s, agent })} />`}
  </div>`;
}

// 设置: 通用, 模型, 词表 and 分类, one tab each.
import { html } from "htm/preact";
import { useEffect, useState } from "preact/hooks";
import { Library, type PublicSettings } from "./mygo";
import { I, Icon, type IconType } from "./icons";
import { ModelsPanel } from "./models";
import { fail, loadPeople, loadStatus, nav, status as statusStore, toast, value } from "./ui";
import { KindsPanel, TagsPanel, VocabPanel } from "./words";

type Form = PublicSettings & { aliases_text: string };
const TABS: [string, string, IconType][] = [["general", "通用", I.settings], ["models", "模型", I.models], ["words", "词表", I.words], ["kinds", "分类", I.kinds]];

const Head = ({ icon, children }: { icon: IconType; children: unknown }) => html`<h2 class="sec-h"><${Icon} of=${icon} />${children}</h2>`;

/** A folder as people read it: ~ for the home folder. */
const homeShort = (p: string) => p.replace(/^\/Users\/[^/]+/, "~");

export function SettingsPage({ tab = "general" }: { tab?: string }) {
  if (tab === "ai") tab = "models";
  const st = statusStore.use();
  const [s, setS] = useState<Form | null>(null);
  const fromPublic = (p: PublicSettings): Form => ({ ...p, aliases_text: p.owner_aliases.join("，") });
  const load = () => Library.settings().then((p) => setS(fromPublic(p))).catch(fail);
  useEffect(() => { load(); }, []);
  const tabs = html`<div class="tabs" role="tablist">${TABS.map(([k, l, icon]) => html`<button class=${"chip" + (tab === k ? " on" : "")} role="tab"
    aria-selected=${tab === k} onClick=${() => nav(k === "general" ? "#/settings" : `#/settings?tab=${k}`, { replace: true })}><${Icon} of=${icon} />${l}</button>`)}</div>`;
  if (!s) return html`<div class="page narrow"><header class="head"><h1>设置</h1></header>${tabs}<div class="empty"><${Icon} of=${I.loader} spin /></div></div>`;
  // Every change here is kept as it's made: no save buttons.
  const save = async (patch: Partial<Form>, done = "存好了") => {
    const f = { ...s, ...patch };
    try {
      const p = await Library.saveSettings({
        owner_name: f.owner_name, owner_aliases: f.aliases_text.split(/[,，、\s]+/).filter(Boolean), language: f.language,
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
    const f = await Library.chooseFolder("自动导入").catch(fail);
    if (f && !s.watch_folders.includes(f)) save({ watch_folders: [...s.watch_folders, f] }, "加好了");
  };
  const pickExport = async () => {
    const f = await Library.chooseFolder("存到这里").catch(fail);
    if (f) save({ export_folder: f });
  };
  const setAutofix = async (on: boolean) => {
    try { await Library.setVocabAutofix(on); setS({ ...s, vocab_autofix: on }); } catch (e) { fail(e); }
  };
  const folderRow = (path: string, label: string, tip: string, remove?: () => void) => html`<div class="folder-row intent" key=${path}>
    <${Icon} of=${label ? I.inbox : I.folder} /><span class="grow" title=${tip}>${label && html`<b>${label}</b>`}<span class="path">${homeShort(path)}</span></span>
    <button class="btn sm quiet reveal" onClick=${() => Library.openFolder(path).catch(fail)}>在访达中显示</button>
    ${remove && html`<button class="ibtn reveal" aria-label="不再自动导入" title="不再自动导入" onClick=${remove}><${Icon} of=${I.close} /></button>`}
  </div>`;
  return html`<div class="page narrow">
    <header class="head"><h1>设置</h1></header>
    ${tabs}
    ${tab === "general" && html`
      <section class="set">
        <${Head} icon=${I.user}>我<//>
        <div class="form">
          <label class="lbl" for="me-name">名字</label><input id="me-name" class="input" value=${s.owner_name} key=${"n" + s.owner_name} ...${keepOnLeave("owner_name", s.owner_name)} />
          <label class="lbl" for="me-alias">别名</label><input id="me-alias" class="input" placeholder="小名、英文名" value=${s.aliases_text} key=${"a" + s.aliases_text} ...${keepOnLeave("aliases_text", s.aliases_text)} />
        </div>
      </section>
      <section class="set">
        <${Head} icon=${I.inbox}>自动导入<//>
        <div class="folders">
          ${folderRow(s.inbox, "收件箱", "放进来的会移进录音库")}
          ${s.watch_folders.map((f) => folderRow(f, "", "新放进去的会导入，原文件不动", () => save({ watch_folders: s.watch_folders.filter((x) => x !== f) }, "不再导入")))}
        </div>
        <div class="row"><button class="btn" onClick=${addWatch}><${Icon} of=${I.add} />文件夹…</button></div>
      </section>
      <section class="set">
        <${Head} icon=${I.export}>自动存成 Markdown<//>
        ${s.export_folder ? html`<div class="folders">${folderRow(s.export_folder, "", "每条写好、改过的纪要都会存到这里")}</div>
          <div class="row"><button class="btn" onClick=${pickExport}>换文件夹…</button>
            <button class="btn" onClick=${async () => { try { const n = await Library.exportAll(s.export_folder); toast(`存了 ${n} 条`); } catch (e) { fail(e); } }}><${Icon} of=${I.export} />现在全部存一遍</button>
            <button class="btn quiet" onClick=${() => save({ export_folder: "" }, "不存了")}>不存了</button></div>`
          : html`<div class="row"><button class="btn" title="每条写好、改过的纪要都会存到这里" onClick=${pickExport}><${Icon} of=${I.folder} />选文件夹…</button></div>`}
      </section>
      <section class="set">
        <${Head} icon=${I.local}>这台 Mac<//>
        <div class="form">
          <label class="lbl" for="mac-login">登录时打开</label>
          <div><input id="mac-login" type="checkbox" class="toggle" checked=${s.open_at_login} title="开机后自动处理新录音"
            onChange=${async (e: Event) => { const on = (e.target as HTMLInputElement).checked; try { await Library.setOpenAtLogin(on); setS({ ...s, open_at_login: on }); } catch (x) { fail(x); load(); } }} /></div>
          ${st && !st.speech && html`<span class="lbl">区分说话人</span><span class="warn" title="speech 命令行没找到，重装 mlx-audio-transcription 技能"><${Icon} of=${I.alert} />分不了说话人</span>`}
          <span class="lbl">录音库</span><div class="row"><span class="path grow">${homeShort(s.home)}</span>
            <button class="btn sm quiet" onClick=${() => Library.openLibraryFolder().catch(fail)}><${Icon} of=${I.folder} />在访达中显示</button></div>
        </div>
      </section>`}
    ${tab === "models" && html`<${ModelsPanel} s=${s} saved=${(p: PublicSettings) => setS(fromPublic(p))} />`}
    ${tab === "words" && html`<${VocabPanel} autofix=${s.vocab_autofix} setAutofix=${setAutofix} />`}
    ${tab === "kinds" && html`<${KindsPanel} /><${TagsPanel} />`}
  </div>`;
}

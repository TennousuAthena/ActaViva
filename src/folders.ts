// Folders (DESIGN.md › 文件夹): the sidebar's list, which takes recordings
// dragged onto it, and what puts a recording in one. A recording is in one
// folder or in none; taking a folder away leaves its recordings.
import { html } from "htm/preact";
import { useEffect, useMemo, useState } from "preact/hooks";
import { Library, type Brief, type FolderInfo } from "./mygo";
import { I, Icon } from "./icons";
import type { MenuItem } from "./menu";
import { fail, minutes, Modal, nav, openContext, parseHash, shortDate, store, toast, value } from "./ui";

const folders = store<FolderInfo[]>([]);
export const useFolders = () => folders.use() || [];
export const loadFolders = () => Library.folders().then((f) => folders.set(f)).catch(() => {});
export const folderHash = (name: string) => "#/?folder=" + encodeURIComponent(name);
/** The folder the window shows, "" for none: what's imported goes there. */
export const openFolder = () => { const r = parseHash(location.hash); return (r.page === "library" && r.params.folder) || ""; };

async function move(ids: string[], from: string, to: string, reload?: () => void) {
  try {
    await Library.moveToFolder(ids, to);
    toast(to ? `已移到「${to}」` : "已移出文件夹", { action: { label: "撤销", fn: async () => { try { await Library.moveToFolder(ids, from); reload?.(); } catch (e) { fail(e); } } } });
    loadFolders();
    reload?.();
  } catch (e) { fail(e); }
}

/** The folders as a menu, for recordings that are in now (or in none). */
export function folderItems(ids: string[], now: string, create: () => void, reload?: () => void): MenuItem[] {
  const all = folders.get() || [];
  return [
    ...all.map((f): MenuItem => ({ label: f.name, icon: I.folder, checked: f.name === now, run: () => { if (f.name !== now) move(ids, now, f.name, reload); } })),
    { label: "新建文件夹…", icon: I.newFolder, gap: all.length > 0, run: create },
    ...(now ? [{ label: "移出文件夹", icon: I.unfile, run: () => move(ids, now, "", reload) }] : []),
  ];
}

function NameFolder({ title, ok, start = "", close, apply }: { title: string; ok: string; start?: string; close: () => void; apply: (name: string) => Promise<void> }) {
  const [v, setV] = useState(start);
  const go = async () => { if (!v.trim()) return; try { await apply(v.trim()); close(); } catch (e) { fail(e); } };
  return html`<${Modal} title=${title} onClose=${close}>
    <input class="input" autofocus placeholder="项目、课程、客户…" aria-label="文件夹名称" maxLength=${24} value=${v} onInput=${(e: Event) => setV(value(e))}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && !e.isComposing && go()} />
    <div class="acts"><button class="btn" onClick=${close}>取消</button><button class="btn primary" disabled=${!v.trim() || v.trim() === start} onClick=${go}>${ok}</button></div>
  </${Modal}>`;
}

/** Makes a folder, and puts ids in it when given; without, opens it. */
export function NewFolder({ ids, close, done }: { ids: string[]; close: () => void; done?: () => void }) {
  return html`<${NameFolder} title="新建文件夹" ok="新建" close=${close} apply=${async (name: string) => {
    const kept = await Library.addFolder(name);
    if (ids.length) { await Library.moveToFolder(ids, kept); toast(`已移到「${kept}」`); } else nav(folderHash(kept), { root: true });
    await loadFolders();
    done?.();
  }} />`;
}

/** The sidebar's folders. */
export function FolderList({ on }: { on: string }) {
  const list = useFolders();
  const [adding, setAdding] = useState(false);
  const [renaming, setRenaming] = useState("");
  const [over, setOver] = useState("");
  const remove = async (f: FolderInfo) => {
    try {
      const ids = await Library.deleteFolder(f.name);
      if (on === f.name) nav("#/", { root: true });
      await loadFolders();
      toast(`已删除文件夹「${f.name}」${ids.length ? "，录音已保留" : ""}`, { action: { label: "撤销", fn: async () => {
        try { await Library.restoreFolder(f.name, ids); await loadFolders(); } catch (e) { fail(e); }
      } } });
    } catch (e) { fail(e); }
  };
  const items = (f: FolderInfo): MenuItem[] => [
    { label: "打开", icon: I.folder, run: () => nav(folderHash(f.name), { root: true }) },
    { label: "改名…", icon: I.rename, run: () => setRenaming(f.name) },
    { label: "删除文件夹", icon: I.trash, gap: true, run: () => remove(f) },
  ];
  // A recording dragged from the library lights the folder it is over.
  const isRec = (e: DragEvent) => !!e.dataTransfer?.types.includes("text/x-actaviva-rec");
  const drop = (e: DragEvent, name: string) => {
    if (!isRec(e)) return;
    e.preventDefault();
    e.stopPropagation();
    setOver("");
    const id = e.dataTransfer!.getData("text/x-actaviva-rec");
    if (id && openFolder() !== name) Library.recording(id).then((r) => { if (r.folder !== name) move([id], r.folder, name); }).catch(fail);
  };
  return html`<section class="folds intent" aria-label="文件夹">
    <div class="folds-h"><span class="grow">文件夹</span>
      <button class=${"ibtn reveal" + (list.length ? "" : " keep")} aria-label="新建文件夹" title="新建文件夹" onClick=${() => setAdding(true)}><${Icon} of=${I.add} /></button></div>
    <div class="folds-l">
      ${list.map((f) => html`<button key=${f.name} class=${"nav fold" + (on === f.name ? " on" : "") + (over === f.name ? " over" : "")} aria-current=${on === f.name ? "page" : undefined}
        onClick=${() => nav(folderHash(f.name), { root: true })} onContextMenu=${(e: MouseEvent) => openContext(e, items(f))}
        onDragOver=${(e: DragEvent) => { if (isRec(e)) { e.preventDefault(); e.dataTransfer!.dropEffect = "move"; if (over !== f.name) setOver(f.name); } }}
        onDragLeave=${() => setOver((o) => (o === f.name ? "" : o))} onDrop=${(e: DragEvent) => drop(e, f.name)}>
        <${Icon} of=${I.folder} /><span class="grow trim">${f.name}</span>${f.count > 0 && html`<span class="count">${f.count}</span>`}</button>`)}
    </div>
    ${adding && html`<${NewFolder} ids=${[]} close=${() => setAdding(false)} />`}
    ${renaming && html`<${NameFolder} title="改名" ok="改名" start=${renaming} close=${() => setRenaming("")} apply=${async (name: string) => {
      const kept = await Library.renameFolder(renaming, name);
      await loadFolders();
      if (on === renaming) nav(folderHash(kept), { replace: true });
    }} />`}
  </section>`;
}

/** Picks recordings of the library to put in a folder. */
export function AddToFolder({ folder, close, done }: { folder: string; close: () => void; done: () => void }) {
  const [recs, setRecs] = useState<Brief[] | null>(null);
  const [q, setQ] = useState("");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  useEffect(() => { Library.recordings("", "", "", "").then((r) => setRecs(r.filter((x) => x.folder !== folder))).catch(fail); }, [folder]);
  const shown = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    return (recs || []).filter((r) => { const t = [r.title, r.summary, r.folder, ...r.people, ...r.tags].join(" ").toLowerCase(); return words.every((w) => t.includes(w)); });
  }, [recs, q]);
  const toggle = (id: string) => setPicked((p) => { const s = new Set(p); if (!s.delete(id)) s.add(id); return s; });
  const add = async () => {
    try { await Library.moveToFolder([...picked], folder); toast(`已添加 ${picked.size} 条`); loadFolders(); done(); close(); } catch (e) { fail(e); }
  };
  return html`<${Modal} wide title=${`添加到「${folder}」`} onClose=${close}>
    <div class="search sm"><${Icon} of=${I.search} /><input class="input" autofocus placeholder="标题、人物、标签" aria-label="筛选录音" value=${q} onInput=${(e: Event) => setQ(value(e))} /></div>
    <div class="add-list">
      ${recs && !shown.length && html`<div class="empty sm">${recs.length ? "无符合条件的录音" : "暂无可添加的录音"}</div>`}
      ${shown.map((r) => html`<button class=${"add-row" + (picked.has(r.id) ? " on" : "")} key=${r.id} role="checkbox" aria-checked=${picked.has(r.id) ? "true" : "false"} onClick=${() => toggle(r.id)}>
        <${Icon} of=${picked.has(r.id) ? I.done : I.open} filled=${picked.has(r.id)} />
        <span class="grow trim">${r.title || r.source_name}</span>
        ${r.folder && html`<span class="in-folder"><${Icon} of=${I.folder} />${r.folder}</span>`}
        <span class="dim">${[shortDate(r.recorded_at), minutes(r.duration)].filter(Boolean).join(" · ")}</span></button>`)}
    </div>
    <div class="acts"><button class="btn" onClick=${close}>取消</button><button class="btn primary" disabled=${!picked.size} onClick=${add}>${picked.size ? `添加 ${picked.size} 条` : "添加"}</button></div>
  </${Modal}>`;
}

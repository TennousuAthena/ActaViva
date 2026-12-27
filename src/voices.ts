// 声纹: the people of the library, the voices it can recognize, and
// everything done to them: remember a voice, add clips to it, merge two
// people, delete a voiceprint, and look for them again in old recordings.
import { html } from "htm/preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Library, events, type Person, type PersonDetail, type Sample, type SpeakerRow, type Suggestion, type VoiceJob } from "./mygo";
import { I, Icon } from "./icons";
import { Menu, type MenuItem } from "./menu";
import { Avatar, AvatarEditor } from "./avatar";
import { loudness, talkWith } from "./talk";
import {
  back, backLabel, confirmBox, errText, fail, loadPeople, mediaBase, minutes, Modal, monthShort, nav, openContext, personHash,
  kindName, likeness, seconds, score, status as statusStore, shortDate, toast, trunc, usePeople, value, parseDate,
} from "./ui";
import { tr, UNNAMED } from "./i18n";

// MARK: - The job of 识别旧录音

const jobSubs = new Set<(j: VoiceJob) => void>();
let jobNow: VoiceJob | null = null;
/** Follows 认人 for the whole window: started once by the app. */
export function watchVoiceJob() {
  Library.voiceJob().then((j) => { jobNow = j; jobSubs.forEach((f) => f(j)); }).catch(() => {});
  return events.voicesJob.on((j) => {
    const was = jobNow?.running;
    jobNow = j;
    jobSubs.forEach((f) => f(j));
    if (was && !j.running) {
      if (j.error) toast(tr`识别未完成：${j.error}`, { bad: true });
      else toast(j.found ? tr`已识别 ${j.found} 位说话人` : tr("未识别到新的说话人"));
      loadPeople();
    }
  });
}
function useVoiceJob() {
  const [j, setJ] = useState<VoiceJob | null>(jobNow);
  useEffect(() => { jobSubs.add(setJ); return () => { jobSubs.delete(setJ); }; }, []);
  return j;
}
export async function reidentify(ids: string[] = []) {
  try { await Library.reidentify(ids); } catch (e) { fail(e); }
}

// MARK: - What can be done to someone

/** Merges one person into another once the user agrees; says whether it did. */
export async function mergeInto(from: string, into: string, onDone?: () => void): Promise<boolean> {
  const ok = await confirmBox(tr`将「${from}」合并到「${into}」？`, tr("合并"),
    tr`录音、纪要和待办将统一改为「${into}」，合并后无法拆分`, true);
  if (!ok) return false;
  try {
    const r = await Library.mergePeople(from, into);
    toast(r.recordings ? tr`已合并 · ${r.recordings} 条录音` : tr("已合并"));
    await loadPeople();
    onDone?.();
    return true;
  } catch (e) { fail(e); return false; }
}

export async function deleteVoice(name: string) {
  const ok = await confirmBox(tr`删除「${name}」的声纹？`, tr("删除"), tr("将不再自动识别此人，已有名字不变。"), true);
  if (!ok) return;
  try {
    const token = await Library.deleteVoice(name);
    await loadPeople();
    toast(tr`已删除「${name}」的声纹`, { action: { label: tr("撤销"), fn: async () => { try { await Library.restoreVoice(token); await loadPeople(); } catch (e) { fail(e); } } } });
  } catch (e) { fail(e); }
}

async function renamePerson(old: string, to: string, all: Map<string, Person>) {
  to = to.trim();
  if (!to || to === old) return false;
  if (all.has(to)) return mergeInto(old, to);
  try {
    const n = await Library.renamePerson(old, to);
    toast(n ? tr`已更新 · ${n} 条录音` : tr("已更新"));
    await loadPeople();
    return true;
  } catch (e) { fail(e); return false; }
}

type Act = { open?: () => void; rename: () => void; avatar: () => void; remember: () => void; file: () => void; merged?: (into: string) => void };
function personItems(p: Person, all: Map<string, Person>, act: Act): MenuItem[] {
  const others = [...all.values()].filter((o) => o.name !== p.name);
  const items: MenuItem[] = [];
  if (act.open) items.push({ label: tr("打开"), icon: I.person, run: act.open });
  items.push({ label: tr("改名…"), icon: I.rename, run: act.rename }, { label: tr("更换头像…"), icon: I.face, run: act.avatar });
  items.push(p.voiceprint
    ? { label: tr("添加声音样本"), icon: I.newVoice, items: [{ label: tr("从录音中选择…"), run: act.remember }, { label: tr("从音频文件…"), run: act.file }] }
    : { label: tr("录入声纹"), icon: I.newVoice, items: [{ label: tr("从录音中选择…"), run: act.remember }, { label: tr("从音频文件…"), run: act.file }] });
  if (others.length) {
    items.push({ label: tr("合并到"), icon: I.merge, items: others.map((o) => ({ label: o.name, run: () => mergeInto(p.name, o.name, () => act.merged?.(o.name)) })) });
  }
  if (p.voiceprint) items.push({ label: tr("删除声纹…"), icon: I.trash, gap: true, run: () => deleteVoice(p.name) });
  return items;
}

async function rememberFile(name: string) {
  try {
    const r = await Library.rememberVoiceFile(name);
    if (r.voice) { toast(r.created ? tr`已录入「${name}」的声纹` : tr`已为「${name}」添加 ${seconds(r.seconds)}声音样本`); await loadPeople(); }
  } catch (e) { fail(e); }
}

// MARK: - The page

export function VoicesPage() {
  const all = usePeople();
  const [sugg, setSugg] = useState<Suggestion[]>([]);
  const [remember, setRemember] = useState<string | null>(null);
  const [avatar, setAvatar] = useState<string | null>(null);
  const [rename, setRename] = useState<string | null>(null);
  const [menuAt, setMenuAt] = useState<{ el: HTMLElement; p: Person } | null>(null);
  const job = useVoiceJob();
  const loadSugg = () => Library.mergeSuggestions().then(setSugg).catch(() => {});
  useEffect(() => { loadPeople(); loadSugg(); return events.peopleChanged.on(loadSugg); }, []);
  const list = [...all.values()];
  const voiced = list.filter((p) => p.voiceprint), plain = list.filter((p) => !p.voiceprint);
  const act = (p: Person): Act => ({
    open: () => nav(personHash(p.name)), rename: () => setRename(p.name), avatar: () => setAvatar(p.name),
    remember: () => setRemember(p.name), file: () => rememberFile(p.name),
  });
  const dismiss = async (s: Suggestion) => { try { await Library.dismissMerge(s.a, s.b); loadSugg(); } catch (e) { fail(e); } };
  const tile = (p: Person) => html`<div class="person intent" role="button" tabIndex=${0} key=${p.name}
      onClick=${() => nav(personHash(p.name))} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && nav(personHash(p.name))}
      onContextMenu=${(e: MouseEvent) => openContext(e, personItems(p, all, act(p)))}>
    <${Avatar} name=${p.name} size=${48} />
    <div class="grow">
      <div class="person-name"><span>${p.name}</span>${p.me && p.name !== tr("我") && html`<span class="dim">${tr("我")}</span>`}</div>
      <div class="dim">${p.recordings ? [tr`${p.recordings} 条录音`, p.seconds >= 30 ? tr`发言 ${minutes(p.seconds)}` : ""].filter(Boolean).join(" · ") : tr("暂无录音")}</div>
    </div>
    <button class=${"ibtn reveal" + (menuAt?.p.name === p.name ? " keep" : "")} aria-label=${tr("更多")} aria-haspopup="menu"
      onClick=${(e: MouseEvent) => { e.stopPropagation(); setMenuAt({ el: e.currentTarget as HTMLElement, p }); }}><${Icon} of=${I.more} /></button>
  </div>`;
  return html`<div class="page">
    <header class="head"><h1>${tr("声纹")}</h1>
      <div class="row">
        ${voiced.length > 0 && html`<button class="btn" disabled=${!!job?.running} title=${tr("为旧录音中未命名的说话人匹配声纹")}
          onClick=${() => reidentify()}><${Icon} of=${I.scan} />${tr("识别旧录音")}</button>`}
        <button class="btn primary" onClick=${() => setRemember("")}><${Icon} of=${I.newVoice} />${tr("录入声纹")}</button>
      </div>
    </header>
    ${job?.running && html`<div class="job"><${Icon} of=${I.loader} spin /><span class="grow">${tr`正在识别 ${job.done}/${job.total}${job.current ? ` · ${trunc(job.current, 20)}` : ""}`}</span>
      <button class="btn sm quiet" onClick=${() => Library.stopReidentify()}>${tr("停止")}</button></div>`}
    ${sugg.length > 0 && html`<section class="sec">
      <h2 class="sec-h">${tr("可能为同一人")}</h2>
      ${sugg.map((s) => html`<div class="merge-row intent" key=${s.a + s.b}>
        <span class="pair"><${Avatar} name=${s.a} size=${32} /><${Avatar} name=${s.b} size=${32} /></span>
        <span class="grow"><b>${s.b}</b> ${tr("与")} <b>${s.a}</b><span class="dim sep" title=${s.why === "voice" ? tr`相似度 ${score(s.score)}` : ""}>${s.why === "voice" ? tr`声音${likeness(s.score)}` : tr("名字相近")}</span></span>
        <button class="btn sm quiet" onClick=${() => dismiss(s)}>${tr("忽略")}</button>
        <button class="btn sm" onClick=${() => mergeInto(s.b, s.a)}><${Icon} of=${I.merge} />${tr`合并到 ${s.a}`}</button>
      </div>`)}
    </section>`}
    ${!list.length ? html`<div class="empty">${tr("暂无说话人")}</div>` : html`
      ${voiced.length > 0 && html`<section class="sec"><h2 class="sec-h">${tr("已录入声纹")}<span class="n">${voiced.length}</span></h2><div class="people">${voiced.map(tile)}</div></section>`}
      ${plain.length > 0 && html`<section class="sec"><h2 class="sec-h">${tr("未录入声纹")}<span class="n">${plain.length}</span></h2><div class="people">${plain.map(tile)}</div></section>`}`}
    ${menuAt && html`<${Menu} anchor=${menuAt.el} items=${personItems(menuAt.p, all, act(menuAt.p))} onClose=${() => setMenuAt(null)} />`}
    ${remember !== null && html`<${RememberModal} name=${remember} close=${() => setRemember(null)} />`}
    ${avatar && html`<${AvatarEditor} name=${avatar} close=${() => setAvatar(null)} />`}
    ${rename && html`<${RenameModal} name=${rename} close=${() => setRename(null)} apply=${async (to: string) => { if (await renamePerson(rename, to, all)) setRename(null); }} />`}
  </div>`;
}

export function RenameModal({ name, close, apply }: { name: string; close: () => void; apply: (to: string) => void }) {
  const [v, setV] = useState(name);
  const all = usePeople();
  const merge = v.trim() !== name && all.has(v.trim());
  return html`<${Modal} title=${tr("改名")} onClose=${close}>
    <input class="input" autofocus value=${v} aria-label=${tr("名字")} list="all-people" onInput=${(e: Event) => setV(value(e))}
      onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && v.trim() && apply(v.trim())} />
    <datalist id="all-people">${[...all.keys()].filter((n) => n !== name).map((n) => html`<option value=${n} />`)}</datalist>
    <div class="acts"><button class="btn" onClick=${close}>${tr("取消")}</button>
      <button class="btn primary" disabled=${!v.trim() || v.trim() === name} onClick=${() => apply(v.trim())}>${merge ? tr("合并") : tr("改名")}</button></div>
  </${Modal}>`;
}

// MARK: - Remembering a voice

/** Picks a voice of a recording to remember as name's ("" asks for a name). */
export function RememberModal({ name: initial, close, onDone }: { name: string; close: () => void; onDone?: () => void }) {
  const all = usePeople();
  const [name, setName] = useState(initial);
  const [rows, setRows] = useState<SpeakerRow[] | null>(null);
  const [pick, setPick] = useState<SpeakerRow | null>(null);
  const [busy, setBusy] = useState(false);
  const nameBox = useRef<HTMLInputElement>(null);
  useEffect(() => { Library.speakers().then(setRows).catch(fail); }, []);
  const who = name.trim();
  // Picking a voice that has a name, with none written yet, writes it.
  const choose = (r: SpeakerRow) => { setPick(r); if (!initial && !who && !UNNAMED.test(r.name)) setName(r.name); };
  const has = !!all.get(who)?.voiceprint;
  // The recordings this person speaks in come first, their own voice picked.
  const groups = useMemo(() => {
    const g = new Map<string, SpeakerRow[]>();
    for (const r of rows || []) g.set(r.rec_id, [...(g.get(r.rec_id) || []), r]);
    const list = [...g.values()];
    return list.sort((a, b) => Number(b.some((r) => r.name === who)) - Number(a.some((r) => r.name === who)));
  }, [rows, who]);
  useEffect(() => {
    if (pick || !rows) return;
    const mine = rows.filter((r) => r.name === who).sort((a, b) => b.seconds - a.seconds)[0];
    if (mine) setPick(mine);
  }, [rows, who]);
  const go = async () => {
    if (!who || !pick) return;
    setBusy(true);
    try {
      const r = await Library.rememberVoice(pick.rec_id, pick.speaker, who);
      if (r.voice) {
        toast(r.created ? tr`已录入「${who}」的声纹` : tr`已为「${who}」添加 ${seconds(r.seconds)}声音样本`);
        await loadPeople();
        close();
        onDone?.();
      }
    } catch (e) { fail(e); }
    setBusy(false);
  };
  const file = async () => {
    if (!who) { nameBox.current?.focus(); return; }
    close();
    await rememberFile(who);
    onDone?.();
  };
  const title = initial ? (has ? tr`为「${initial}」添加声音样本` : tr`录入「${initial}」的声纹`) : tr("录入声纹");
  return html`<${Modal} title=${title} wide onClose=${close}>
    ${!initial && html`<input class="input" ref=${nameBox} autofocus placeholder=${tr("名字")} aria-label=${tr("名字")} list="no-voice" value=${name} onInput=${(e: Event) => setName(value(e))} />
      <datalist id="no-voice">${[...all.values()].filter((p) => !p.voiceprint).map((p) => html`<option value=${p.name} />`)}</datalist>`}
    <div class="pick-list">
      ${rows === null ? html`<div class="empty sm"><${Icon} of=${I.loader} spin /></div>`
        : !groups.length ? html`<div class="empty sm">${tr("无可用录音")}</div>`
        : groups.map((g) => html`<div class="pick-rec" key=${g[0]!.rec_id}>
          <div class="pick-title"><span class="dim">${shortDate(g[0]!.recorded_at)}</span><span>${g[0]!.title}</span></div>
          <div class="row wrap">${g.map((r) => html`<button class=${"chip who" + (pick === r ? " on" : "")} aria-pressed=${pick === r}
            onClick=${() => choose(r)}><${Avatar} name=${r.name} size=${20} />${r.name}<span class="dim">${minutes(r.seconds)}</span></button>`)}</div>
        </div>`)}
    </div>
    <div class="acts">
      <button class="btn quiet" disabled=${busy} onClick=${file}><${Icon} of=${I.library} />${tr("从音频文件…")}</button>
      <span class="grow"></span>
      <button class="btn" onClick=${close}>${tr("取消")}</button>
      <button class="btn primary" disabled=${!who || !pick || busy} onClick=${go}>${busy && html`<${Icon} of=${I.loader} spin />`}${tr("记住声音")}</button>
    </div>
  </${Modal}>`;
}

// MARK: - One person

export function PersonPage({ name }: { name: string }) {
  const all = usePeople();
  const status = statusStore.use();
  const [p, setP] = useState<PersonDetail | null>(null);
  const [err, setErr] = useState("");
  const [avatar, setAvatar] = useState(false);
  const [remember, setRemember] = useState(false);
  const [checking, setChecking] = useState(false);
  const [playing, setPlaying] = useState<string | null>(null);
  const [menuAt, setMenuAt] = useState<HTMLElement | null>(null);
  const [addAt, setAddAt] = useState<HTMLElement | null>(null);
  const audio = useRef<HTMLAudioElement>(null);
  const titleRef = useRef<HTMLInputElement>(null);
  // Playing one of their clips, the big avatar talks along (src/talk.ts).
  const loud = useRef<Uint8Array | null>(null);
  useEffect(() => {
    const el = audio.current;
    return el && p ? talkWith(el, () => loud.current, () => p.name) : undefined;
  }, [p?.name]);
  const load = () => Library.person(name).then((d) => { setP(d); setErr(""); }).catch((e) => setErr(errText(e)));
  useEffect(() => { load(); return events.peopleChanged.on(load); }, [name]);
  useEffect(() => () => audio.current?.pause(), []);
  if (err) return html`<div class="page"><button class="back" onClick=${back}><${Icon} of=${I.back} />${backLabel(tr("声纹"))}</button><div class="empty">${err}</div></div>`;
  if (!p) return html`<div class="page"><div class="empty"><${Icon} of=${I.loader} spin /></div></div>`;
  const v = p.voice;
  const play = (s: Sample) => {
    const a = audio.current;
    if (!a) return;
    const key = s.id || "voice";
    if (playing === key) { a.pause(); setPlaying(null); return; }
    a.src = mediaBase() + (s.id ? `samples/${s.id}.wav` : `voices/${v!.id}.wav`);
    a.currentTime = 0;
    loud.current = null;
    loudness(s.id ? "sample" : "voice", s.id || v!.id).then((l) => { loud.current = l; });
    a.play().then(() => setPlaying(key)).catch(fail);
  };
  const removeSample = async (s: Sample) => {
    if (!(await confirmBox(tr`删除此声音样本？`, tr("删除"), tr`「${s.label}」，${seconds(s.seconds)}。声纹将由其余样本重新生成。`, true))) return;
    try { await Library.removeSample(s.id); toast(tr("已删除")); load(); loadPeople(); } catch (e) { fail(e); }
  };
  const check = async () => {
    setChecking(true);
    try { await Library.checkVoice(p.name); await load(); } catch (e) { fail(e); }
    setChecking(false);
  };
  const act: Act = {
    rename: () => { titleRef.current?.focus(); titleRef.current?.select(); }, avatar: () => setAvatar(true),
    remember: () => setRemember(true), file: () => rememberFile(p.name).then(load),
    merged: (into) => nav(personHash(into), { replace: true }),
  };
  const c = v?.check;
  // Whether others get taken for this person, in words; the numbers go in the tooltip.
  const verdict = !c ? "" : c.self >= 0.7 && c.score <= 0.55 ? tr("辨识度高")
    : c.score > 0.6 && c.nearest ? tr`易与 ${c.nearest} 混淆`
    : c.self < 0.6 ? tr("样本不一致，建议补充")
    : c.nearest ? tr`偶尔与 ${c.nearest} 混淆` : tr("偶有误识");
  const near = v?.similar[0] && v.similar[0].score >= 0.5 ? v.similar[0] : null;
  const meta = [p.recordings ? tr`${p.recordings} 条录音` : "", p.seconds ? tr`发言 ${minutes(p.seconds)}` : "", p.last ? tr`最近 ${shortDate(p.last)}` : ""].filter(Boolean).join(" · ");
  return html`<div class="page narrow">
    <header class="rec-head intent">
      <button class="back" onClick=${back}><${Icon} of=${I.back} />${backLabel(tr("声纹"))}</button>
      <div class="person-head">
        <button class="av-btn" aria-label=${tr("更换头像")} title=${tr("更换头像")} onClick=${() => setAvatar(true)}><${Avatar} name=${p.name} size=${80} talk /></button>
        <div class="grow">
          <div class="title-row">
            <input class="title-edit" ref=${titleRef} value=${p.name} aria-label=${tr("名字")}
              onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
              onBlur=${async (e: Event) => {
                const to = value(e).trim();
                if (!to || to === p.name) { (e.target as HTMLInputElement).value = p.name; return; }
                if (await renamePerson(p.name, to, all)) nav(personHash(to), { replace: true });
                else (e.target as HTMLInputElement).value = p.name;
              }} />
            <button class=${"ibtn reveal" + (menuAt ? " keep" : "")} aria-label=${tr("更多")} aria-haspopup="menu"
              onClick=${(e: MouseEvent) => setMenuAt(menuAt ? null : (e.currentTarget as HTMLElement))}><${Icon} of=${I.more} /></button>
          </div>
          <div class="meta">${p.me && p.name !== tr("我") && html`<span class="me-tag">${tr("我")}</span>`}${meta}</div>
        </div>
      </div>
    </header>
    <section class="sec">
      <div class="sec-row"><h2 class="sec-h">${tr("声纹")}</h2>
        ${v && html`<button class=${"btn sm" + (addAt ? " on" : "")} aria-haspopup="menu" onClick=${(e: MouseEvent) => setAddAt(addAt ? null : (e.currentTarget as HTMLElement))}>
          <${Icon} of=${I.add} />${tr("添加声音样本")}</button>`}</div>
      ${!v ? html`<div class="row">${(status?.total || 0) > 0 && html`<button class="btn primary" onClick=${() => setRemember(true)}><${Icon} of=${I.newVoice} />${tr("从录音中选择…")}</button>`}
          <button class=${"btn" + ((status?.total || 0) > 0 ? " quiet" : " primary")} onClick=${act.file}>${tr("从音频文件…")}</button></div>`
        : html`
        <div class="vcheck intent">
          ${c ? html`<span class=${"verdict" + (verdict === tr("辨识度高") ? " good" : "")} title=${tr`样本一致性 ${score(c.self)}${c.nearest ? tr` · 最接近 ${c.nearest} ${score(c.score)}` : ""}`}>${verdict}</span>`
            : html`<span class="dim" title=${near ? tr`相似度 ${score(near.score)}` : ""}>${tr`${seconds(v.seconds)}声音${near ? tr` · 与 ${near.name} ${likeness(near.score)}` : ""}`}</span>`}
          <button class=${"btn sm quiet" + (c ? " reveal" : "")} disabled=${checking} onClick=${check}>
            ${checking ? html`<${Icon} of=${I.loader} spin />` : html`<${Icon} of=${I.target} />`}${c ? tr("重新检查") : tr("检查辨识度")}</button>
        </div>
        <div class="samples">${v.samples.map((s) => html`<div class="sample intent" key=${s.id || "voice"}>
          <button class="ibtn" aria-label=${playing === (s.id || "voice") ? tr("停止") : tr("试听")} onClick=${() => play(s)}>
            <${Icon} of=${playing === (s.id || "voice") ? I.pause : I.play} filled /></button>
          <span class="grow">${s.rec_id ? html`<button class="link" onClick=${() => nav("#/r/" + s.rec_id)}>${s.label}</button>` : html`<span>${s.label}</span>`}
            <span class="dim sep">${seconds(s.seconds)}${s.created_at ? ` · ${shortDate(s.created_at)}` : ""}</span></span>
          ${s.id && v.samples.length > 1 && html`<button class="ibtn reveal" aria-label=${tr("删除声音样本")} title=${tr("删除声音样本")} onClick=${() => removeSample(s)}><${Icon} of=${I.trash} /></button>`}
        </div>`)}</div>`}
    </section>
    ${p.recs.length > 0 && html`<section class="sec"><h2 class="sec-h">${tr("录音")}<span class="n">${p.recs.length}</span></h2>
      ${p.recs.map((r) => { const d = parseDate(r.recorded_at); return html`<div class="item" role="link" tabIndex=${0} key=${r.id + r.speaker}
          onClick=${() => nav("#/r/" + r.id)} onKeyDown=${(e: KeyboardEvent) => e.key === "Enter" && nav("#/r/" + r.id)}>
        <div class="day">${d ? html`<b>${d.getDate()}</b><span>${monthShort(d)}</span>` : html`<b>—</b>`}</div>
        <div><div class="item-title">${r.title}</div><div class="item-meta">${[kindName(r.kind), tr`发言 ${minutes(r.seconds)}`].filter(Boolean).join(" · ")}</div></div>
        <div class="item-side">${r.by_voice && html`<span class="state" title=${tr("由声纹识别")}>${tr`声纹 ${score(r.score)}`}</span>`}</div>
      </div>`; })}</section>`}
    <audio ref=${audio} onEnded=${() => setPlaying(null)} onPause=${() => setPlaying(null)} />
    ${menuAt && html`<${Menu} anchor=${menuAt} items=${personItems(p, all, act)} onClose=${() => setMenuAt(null)} />`}
    ${addAt && html`<${Menu} anchor=${addAt} items=${[{ label: tr("从录音中选择…"), run: act.remember }, { label: tr("从音频文件…"), run: act.file }]} onClose=${() => setAddAt(null)} />`}
    ${avatar && html`<${AvatarEditor} name=${p.name} close=${() => setAvatar(false)} />`}
    ${remember && html`<${RememberModal} name=${p.name} close=${() => setRemember(false)} onDone=${load} />`}
  </div>`;
}

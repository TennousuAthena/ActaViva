// 设置 › 模型: which service transcribes, which writes notes and answers. The
// page shows the ones in use; choosing is a sheet that goes step by step: a
// service, its key, one of its models, then a test that puts it to use.
// Whatever leaves this computer is said before that, and stays on the page
// (Reach in internal/core/providers.go). 内置, the transcription in the app,
// has no address or key: its models show their size, and download from here.
import { html } from "htm/preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { events, Library, type Found, type ModelInfo, type Provider, type PublicSettings, type Reach, type SpeechModel, type SpeechModels } from "./mygo";
import { I, Icon } from "./icons";
import { Logo } from "./logos";
import { debounce, errText, fail, loadStatus, Modal, pct, toast, value } from "./ui";
import { sentences, tr } from "./i18n";

type What = "asr" | "llm";
type Scan = Record<string, Found> | null;

/** What the speech engine in the app needs, where it can't run. */
export const NO_ENGINE = tr("需要 Apple 芯片和 macOS 15");

/** A model's size as Finder writes it: 713 MB, 2.5 GB. */
const size = (n: number) => (!n ? "" : n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : `${Math.max(1, Math.round(n / 1e6))} MB`);
/** A built-in model the settings name, by its name or its repository. */
const isModel = (m: SpeechModel, name: string) => m.name.toLowerCase() === name.trim().toLowerCase() || m.id === name.trim();
const Mark = ({ p }: { p: Provider }) => (p.where === "builtin" ? html`<${Icon} of=${I.builtin} />` : html`<${Logo} id=${p.id} />`);
const HERE: Reach = { where: "here", host: "", plain: false };

export function ModelsPanel({ s, saved }: { s: PublicSettings; saved: (p: PublicSettings) => void }) {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [found, setFound] = useState<Scan>(null);
  const [engine, setEngine] = useState<SpeechModels | null>(null);
  const [choosing, setChoosing] = useState<What | null>(null);
  const scan = () => {
    setFound(null);
    Library.detectServices().then((fs) => setFound(Object.fromEntries(fs.map((f) => [f.provider, f])))).catch(() => setFound({}));
  };
  const loadEngine = () => Library.speechModels().then(setEngine).catch((e) => { fail(e); setEngine({ available: false, default: "", models: [] }); });
  useEffect(() => {
    Library.providers().then(setProviders).catch(fail);
    loadEngine();
    scan();
    // A download goes on with this page closed too; once one is done, the
    // models are read again for where they are and how big.
    return events.speechDownload.on((d) => {
      if (d.state === "done") { loadEngine(); return; }
      setEngine((e) => e && { ...e, models: e.models.map((m) => (m.id === d.id ? { ...m, download: d } : m)) });
    });
  }, []);
  if (!providers.length || !engine) return html`<div class="empty"><${Icon} of=${I.loader} spin /></div>`;
  const setLanguage = async (language: string) => {
    try {
      saved(await Library.saveSettings({ owner_name: s.owner_name, owner_aliases: s.owner_aliases, language, export_folder: s.export_folder, watch_folders: s.watch_folders }));
      toast(tr("已保存"));
    } catch (e) { fail(e); }
  };
  const using = (what: What) => html`<${Using} what=${what} s=${s} providers=${providers} engine=${engine} found=${found} open=${() => setChoosing(what)} />`;
  return html`
    <section class="set" id="set-asr">
      <h2 class="sec-h"><${Icon} of=${I.asr} />${tr("转写@@标题")}</h2>
      ${using("asr")}
      <div class="form using-more"><label class="lbl" for="asr-lang">${tr("录音语言")}</label>
        <select id="asr-lang" class="input" value=${s.language} onChange=${(e: Event) => setLanguage(value(e))}>
          ${LANGUAGES.map(([v, l]) => html`<option value=${v}>${l}</option>`)}</select></div>
    </section>
    <section class="set" id="set-llm">
      <h2 class="sec-h"><${Icon} of=${I.ai} />${tr("大模型")}</h2>
      ${using("llm")}
    </section>
    ${choosing && html`<${Choose} what=${choosing} s=${s} providers=${providers} engine=${engine} found=${found} scan=${scan} saved=${saved} close=${() => setChoosing(null)} />`}`;
}

const LANGUAGES: [string, string][] = [["Chinese", tr("中文")], ["English", tr("英文")], ["Cantonese", tr("粤语")], ["Japanese", tr("日语")], ["Korean", tr("韩语")], ["auto", tr("自动识别")]];

// MARK: - Where it goes

/** Where what a service gets goes, in a few words. */
function Where({ what, reach: r }: { what: What; reach: Reach }) {
  const text = r.where === "here" && r.host ? tr`本机 · ${r.host}` : r.where === "here" ? (what === "asr" ? tr("录音不离开本机") : tr("内容不离开本机")) : r.where === "relay" ? tr`经 ${r.host} 上传` : tr`上传到 ${r.host}`;
  return html`<span class=${"where" + (r.where === "here" ? "" : " out")}><${Icon} of=${r.where === "here" ? I.local : I.cloud} />${text}</span>`;
}

/** Tells, before a service is used, who will have the recordings. */
function Privacy({ what, reach: r, name }: { what: What; reach: Reach; name: string }) {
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

// MARK: - What is in use

function Using({ what, s, providers, engine, found, open }: { what: What; s: PublicSettings; providers: Provider[]; engine: SpeechModels; found: Scan; open: () => void }) {
  const cur = what === "asr" ? s.asr : s.llm;
  const p = providers.find((x) => x.id === cur.provider && (what === "asr" ? x.asr : x.chat));
  if (!p) {
    return html`<button class="using none" onClick=${open}><${Icon} of=${I.add} /><span class="grow"><b>${tr("选择服务")}</b>
      <span class="dim">${what === "asr" ? tr("将录音转为文字") : tr("生成纪要、回答提问")}</span></span><${Icon} of=${I.sub} /></button>`;
  }
  const m = p.where === "builtin" ? engine.models.find((x) => isModel(x, cur.model || engine.default)) : undefined;
  const f = found?.[p.id];
  const note = m ? (m.present ? m.label || m.name : m.download.state === "downloading" ? tr`${m.label || m.name} · 正在下载 ${pct(m.download.fraction)}%` : tr`${m.label || m.name} · 首次转写时下载`) : cur.model || tr("默认模型");
  const down = (p.where === "local" || p.where === "cli") && f && !f.up && cur.reach.where !== "device" ? tr("未运行") : p.where === "builtin" && !engine.available ? tr("不可用") : p.need_key && !cur.has_key ? tr("未填写 API Key") : "";
  return html`<button class="using" aria-label=${tr`${p.name}，更改`} onClick=${open}><${Mark} p=${p} />
    <span class="grow"><b>${p.name}</b><span class="dim trim">${note}</span></span>
    ${down ? html`<span class="warn"><${Icon} of=${I.alert} />${down}</span>` : html`<${Where} what=${what} reach=${cur.reach} />`}
    <${Icon} of=${I.sub} /></button>`;
}

// MARK: - Choosing one

type ChooseProps = { what: What; s: PublicSettings; providers: Provider[]; engine: SpeechModels; found: Scan; scan: () => void; saved: (p: PublicSettings) => void; close: () => void };

function Choose({ what, s, providers, engine, found, scan, saved, close }: ChooseProps) {
  const cur = what === "asr" ? s.asr : s.llm;
  const list = providers.filter((p) => (what === "asr" ? p.asr : p.chat));
  const [pid, setPid] = useState(list.some((p) => p.id === cur.provider) ? cur.provider : "");
  const [key, setKey] = useState(""); // one pasted for another service comes along
  const p = list.find((x) => x.id === pid);
  if (p) {
    return html`<${Modal} wide onClose=${close}><${Connect} key=${pid} what=${what} p=${p} s=${s} list=${list} engine=${engine} found=${found?.[pid]} scanning=${found === null} scan=${scan}
      pasted=${key} back=${() => { setKey(""); setPid(""); }} pick=${(id: string, k: string) => { setKey(k); setPid(id); }} saved=${saved} close=${close} /></${Modal}>`;
  }
  const tile = (x: Provider) => {
    const f = found?.[x.id], off = x.where === "builtin" && !engine.available;
    const n = (what === "asr" ? f?.models.asr : f?.models.chat)?.length || 0;
    const note = off ? tr("不可用") : x.where === "builtin" ? tr("无需安装") : x.where === "local" || x.where === "cli" ? (found === null ? tr("检测中") : f?.up ? (x.where === "local" && n ? tr`运行中 · ${n} 个模型` : tr("可用")) : x.where === "cli" ? tr("未安装") : tr("未运行"))
      : s.keys[x.id] ? tr("已填写 API Key") : "";
    const dim = off || ((x.where === "local" || x.where === "cli") && found !== null && !f?.up);
    return html`<button class=${"svc" + (x.id === cur.provider ? " on" : "") + (dim ? " off" : "")} aria-disabled=${off || undefined} title=${off ? NO_ENGINE : ""} onClick=${() => { if (!off) setPid(x.id); }}>
      <${Mark} p=${x} /><span class="grow"><b>${x.name}</b>${note && html`<span class="dim">${note}</span>`}</span>${x.id === cur.provider && html`<${Icon} of=${I.check} />`}</button>`;
  };
  const near = list.filter((x) => x.where === "builtin" || x.where === "local" || x.where === "cli"), far = list.filter((x) => x.where === "cloud" || x.where === "custom");
  // What runs comes before what doesn't.
  const up = (x: Provider) => (x.where === "builtin" ? engine.available : !!found?.[x.id]?.up);
  near.sort((a, b) => Number(up(b)) - Number(up(a)));
  return html`<${Modal} wide title=${what === "asr" ? tr("选择转写服务") : tr("选择大模型服务")} onClose=${close}>
    <div class="svc-h"><${Icon} of=${I.local} /><b>${tr("本机")}</b><span class="dim grow">${what === "asr" ? tr("录音不离开本机") : tr("内容不离开本机")}</span>
      <button class="ibtn" aria-label=${tr("重新检测")} title=${tr("重新检测")} disabled=${found === null} onClick=${scan}><${Icon} of=${found === null ? I.loader : I.redo} spin=${found === null} /></button></div>
    <div class="svcs">${near.filter((x) => !x.relay).map(tile)}</div>
    <div class="svc-h"><${Icon} of=${I.cloud} /><b>${tr("云端")}</b><span class="dim grow">${what === "asr" ? tr("录音会上传，服务方可以读取") : tr("原文和纪要会上传，服务方可以读取")}</span></div>
    <div class="svcs">${near.filter((x) => x.relay && up(x)).map(tile)}${far.map(tile)}</div>
  </${Modal}>`;
}

type ConnectProps = {
  what: What; p: Provider; s: PublicSettings; list: Provider[]; engine: SpeechModels; found?: Found; scanning: boolean; scan: () => void;
  pasted: string; back: () => void; pick: (id: string, key: string) => void; saved: (p: PublicSettings) => void; close: () => void;
};

/** One service: what it needs, its models, and the button that tries and uses it. */
function Connect({ what, p, s, list, engine, found, scanning, scan, pasted, back, pick, saved, close }: ConnectProps) {
  const cur = what === "asr" ? s.asr : s.llm;
  const mine = cur.provider === p.id;
  const builtin = p.where === "builtin";
  const [base, setBase] = useState(mine ? cur.base_url || p.base_url : p.base_url);
  const [model, setModel] = useState(mine ? cur.model : "");
  const [key, setKey] = useState(pasted);
  const [effort, setEffort] = useState(what === "llm" ? s.llm.reasoning_effort : "");
  const [models, setModels] = useState<{ list: ModelInfo[]; error: string } | null>(null);
  const [guess, setGuess] = useState<{ key: string; ids: string[] }>({ key: "", ids: [] });
  const [reach, setReach] = useState<Reach>(mine ? cur.reach : HERE);
  const [more, setMore] = useState(false);
  const [test, setTest] = useState<{ busy?: boolean; ok?: string; error?: string }>({});
  const typed = key.trim(), savedKey = s.keys[p.id];
  // A typed key is tried here only once its shape is known to fit: one that
  // is another service's is never sent.
  const known = guess.key === typed, fits = known && (guess.ids.length === 0 || guess.ids.includes(p.id));
  useEffect(() => {
    if (typed.length < 16) { setGuess({ key: typed, ids: [] }); return; }
    let on = true;
    const done = (ids: string[]) => { if (on) setGuess({ key: typed, ids }); };
    Library.guessKey(typed).then((g) => done(g.filter((x) => list.some((y) => y.id === x)))).catch(() => done([]));
    return () => { on = false; };
  }, [typed]);
  const turn = useRef(0), trying = useRef(0);
  const fetchModels = useMemo(() => debounce((b: string, k: string) => {
    const n = ++turn.current;
    const done = (l: ModelInfo[], error: string) => { if (n === turn.current) setModels({ list: l, error }); };
    Library.listModels(p.id, b, k).then((r) => done(what === "asr" ? r.asr : r.chat, r.error)).catch((e) => done([], errText(e)));
  }, 350), []);
  const ready = p.need_key ? !!(typed ? fits : savedKey) : p.where === "custom" ? /^https?:\/\/[^/]/.test(base.trim()) : true;
  const running = p.where !== "local" && p.where !== "cli" || !!found?.up || base !== p.base_url;
  useEffect(() => {
    if (builtin || !ready || !running || scanning) { turn.current++; setModels(null); return; }
    setModels(null);
    fetchModels(base, fits ? typed : "");
  }, [base, typed, fits, ready, running, scanning]);
  useEffect(() => { if (models && !model && !mine && models.list[0]) setModel(models.list[0].id); }, [models]);
  const ask = useMemo(() => debounce((b: string, m: string) => { Library.reachOf(p.id, b, m).then(setReach).catch(() => {}); }, 120), []);
  useEffect(() => ask(base, model), [base, model]);
  // An address of a service the settings know is that service's.
  const [known2, setKnown2] = useState("");
  useEffect(() => { if (p.where === "custom") Library.guessURL(base).then((g) => setKnown2(list.some((x) => x.id === g) ? g : "")).catch(() => {}); }, [base]);

  const input = () => ({ provider: p.id, base_url: base, model, api_key: key, clear_key: false, reasoning_effort: effort });
  const same = (a: string, b: string) => (builtin ? (a.trim() || engine.default).toLowerCase() === (b.trim() || engine.default).toLowerCase() : a === b);
  const dirty = !mine || (base !== cur.base_url && base !== p.base_url) || (mine && !!cur.base_url && base !== cur.base_url) || !same(model, cur.model) || !!typed || (what === "llm" && effort !== s.llm.reasoning_effort);
  const save = async () => {
    try {
      saved(what === "asr" ? await Library.saveASR(input()) : await Library.saveLLM(input()));
      loadStatus();
      toast(mine ? tr("已保存") : tr`已改用 ${p.where === "custom" ? reach.host : p.name}`);
      close();
    } catch (e) { fail(e); }
  };
  const run = async () => {
    if (builtin) { // it needs no trying; its model comes down behind
      const m = engine.models.find((x) => isModel(x, model || engine.default));
      if (m && !m.present && m.download.state !== "downloading") Library.downloadSpeechModel(m.name).catch(fail);
      await save();
      return;
    }
    // Another model or key picked meanwhile makes this answer no one's.
    const n = ++trying.current, mineStill = () => n === trying.current;
    setTest({ busy: true });
    try {
      const r = what === "asr" ? await Library.testASR(input()) : await Library.testLLM(input());
      if (!mineStill()) return;
      if (!r.ok) { setTest({ error: r.error }); return; }
      if (dirty) { setTest({}); await save(); } else setTest({ ok: tr`测试通过 · ${r.seconds} 秒` });
    } catch (e) { if (mineStill()) setTest({ error: errText(e) }); }
  };
  useEffect(() => { trying.current++; setTest({}); }, [base, model, typed, effort]);
  const keyBad = !!typed && fits && models?.error === tr("API Key 无效");
  const can = builtin ? engine.available && (dirty || !mine) : ready && running && !keyBad && (!!model.trim() || p.id === "omlx" || p.id === "whispercpp" || mine);
  const others = known && !fits ? guess.ids : [];
  const serverName = p.where === "custom" ? reach.host : p.where === "cli" ? "Anthropic" : p.name;

  const url = (label: string) => html`<label class="lbl" for="svc-url">${label}</label>
    <input id="svc-url" class="input" placeholder="https://example.com/v1" spellcheck=${false} autofocus=${p.where === "custom"} value=${base} onInput=${(e: Event) => setBase(value(e))} />`;
  return html`<header class="svc-top"><button class="back" onClick=${back}><${Icon} of=${I.back} />${tr("其他服务")}</button>
      <h3><${Mark} p=${p} />${p.name}</h3></header>
    ${(p.where === "local" || p.where === "cli") && !running && !scanning ? html`<div class="svc-off"><b>${p.where === "cli" ? tr`未找到 ${p.name}` : tr`${p.name} 未运行`}</b>
        <span class="dim">${p.where === "cli" ? tr`请先安装 ${p.name}` : tr`请打开 ${p.name}，然后重新检测`}</span>
        <button class="btn" onClick=${scan}><${Icon} of=${I.redo} />${tr("重新检测")}</button></div>`
      : html`<div class="form svc-form">
      ${p.where === "custom" && html`${url(tr("地址"))}${known2 && html`<span></span><div class="guess"><span class="dim">${tr("此地址属于")}</span><button class="btn sm" onClick=${() => pick(known2, key)}><${Logo} id=${known2} />${list.find((x) => x.id === known2)?.name}</button></div>`}`}
      ${(p.need_key || p.where === "custom") && html`
        <label class="lbl" for="svc-key">API Key</label>
        <div class="row"><input id="svc-key" class=${"input grow" + (keyBad ? " bad" : "")} type="password" autofocus=${p.need_key && !savedKey} placeholder=${savedKey || (p.need_key ? tr("粘贴 API Key") : tr("可不填"))} value=${key} onInput=${(e: Event) => setKey(value(e))} />
          ${p.key_url && html`<button class="btn quiet" title=${tr`在浏览器中打开 ${p.name} 的 API Key 页面`} onClick=${() => Library.openKeyPage(p.id).catch(fail)}><${Icon} of=${I.external} />${tr("获取")}</button>`}</div>
        ${(keyBad || others.length > 0) && html`<span></span><div class="guess">${others.length ? html`<span class="dim">${tr("此 Key 可能属于")}</span>${others.map((g) => html`<button class="btn sm" onClick=${() => pick(g, key)}><${Logo} id=${g} />${list.find((x) => x.id === g)?.name}</button>`)}`
          : html`<span class="warn"><${Icon} of=${I.alert} />${tr("API Key 无效")}</span>`}</div>`}`}
      ${builtin ? html`<span class="lbl lbl-top">${tr("模型")}</span><div class="mdls" role="radiogroup" aria-label=${tr("模型")}>${engine.models.map((m) => html`<${BuiltinModel} m=${m} on=${isModel(m, model || engine.default)} pick=${() => setModel(m.name)} />`)}</div>
          ${more && html`<label class="lbl" for="asr-hub">${tr("下载源")}</label>
            <select id="asr-hub" class="input" value=${s.model_hub} onChange=${async (e: Event) => { try { saved(await Library.saveModelHub(value(e))); } catch (x) { fail(x); } }}>
              <option value="">${tr("自动")}</option><option value="huggingface">Hugging Face</option><option value="mirror">${tr("国内镜像")}</option></select>`}`
        : ready && !keyBad && !others.length && html`<span class="lbl lbl-top">${tr("模型")}</span><${PickModel} models=${models} value=${model} set=${setModel} fallback=${mine && !cur.model} />`}
      ${more && !builtin && html`
        ${p.where !== "custom" && p.api !== "claude-cli" && url(tr("地址"))}
        ${what === "llm" && p.api === "openai" && html`<label class="lbl" for="llm-effort">${tr("思考深度")}</label>
          <select id="llm-effort" class="input" value=${effort} title=${tr("越高越细致，耗时越长")} onChange=${(e: Event) => setEffort(value(e))}>
            <option value="">${tr("默认")}</option><option value="low">${tr("低")}</option><option value="high">${tr("高")}</option><option value="max">${tr("最高")}</option></select>`}`}
      ${!more && p.api !== "claude-cli" && !(p.where === "custom" && what === "asr") && html`<span></span><div><button class="btn sm quiet svc-more" onClick=${() => setMore(true)}>${tr("更多选项")}<${Icon} of=${I.down} /></button></div>`}
    </div>`}
    ${running && (p.where !== "custom" || ready) && html`<${Privacy} what=${what} reach=${reach} name=${serverName} />`}
    ${test.error && html`<p class="svc-err"><${Icon} of=${I.alert} /><span class="grow">${test.error}</span>${dirty && html`<button class="btn sm quiet" onClick=${save}>${tr("仍然使用")}</button>`}</p>`}
    <div class="acts">${test.ok && html`<span class="ok"><${Icon} of=${I.check} />${test.ok}</span>`}
      <button class="btn" onClick=${close}>${dirty ? tr("取消") : tr("完成")}</button>
      ${running && !(builtin && !dirty) && html`<button class="btn primary" disabled=${!can || !!test.busy} onClick=${run}>${test.busy && html`<${Icon} of=${I.loader} spin />`}${test.busy ? tr("正在测试") : !dirty ? tr("测试") : mine ? tr("保存") : p.where === "custom" ? tr("使用此服务") : tr`使用 ${p.name}`}</button>`}</div>`;
}

/** A service's models, one of them chosen; a long list narrows as one types. */
function PickModel({ models, value: v, set, fallback }: { models: { list: ModelInfo[]; error: string } | null; value: string; set: (id: string) => void; fallback: boolean }) {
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

/** A built-in model: what it takes, and whether it is on this Mac, or how its download goes. */
function BuiltinModel({ m, on, pick }: { m: SpeechModel; on: boolean; pick: () => void }) {
  const d = m.download;
  return html`<div class=${"mdl intent" + (on ? " on" : "")} key=${m.id}>
    <button class="mdl-main" role="radio" aria-checked=${on ? "true" : "false"} onClick=${pick}><${Icon} of=${on ? I.done : I.open} filled=${on} />
      <span><b>${m.label || m.name}</b><span class="dim">${m.label ? m.name + " · " : ""}${size(m.size)}</span></span></button>
    ${m.present ? html`<span class="dim">${tr("已下载")}</span>`
      : d.state === "downloading" ? html`<span class="bar" role="progressbar" aria-valuenow=${pct(d.fraction)} aria-valuemin="0" aria-valuemax="100"><i style=${{ width: `${pct(d.fraction)}%` }}></i></span>
          <b class="mdl-pct">${d.fraction > 0 ? `${pct(d.fraction)}%` : tr("连接中")}</b>
          ${d.stoppable && html`<button class="ibtn reveal" aria-label=${tr("停止下载")} title=${tr("停止下载")} onClick=${() => Library.stopSpeechDownload(m.name).catch(fail)}><${Icon} of=${I.close} /></button>`}`
      : html`${d.state === "failed" && html`<span class="warn"><${Icon} of=${I.alert} />${tr("下载失败")}</span>`}
          <button class="ibtn" aria-label=${tr("下载")} title=${tr("下载")} onClick=${() => Library.downloadSpeechModel(m.name).catch(fail)}><${Icon} of=${I.download} /></button>`}
  </div>`;
}

// 设置 › 模型: which service transcribes, and the ones that write notes and
// answers (llms.ts). The page shows what is in use; choosing is a sheet that
// goes step by step: a service, its key, one of its models, then a test that
// puts it to use. Whatever leaves this computer is said before that, and
// remains available under Data sharing (service.ts). 内置, the transcription in the app,
// has no address or key: its models show their size, and download from here.
import { html } from "htm/preact";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { events, Library, type Found, type Provider, type PublicSettings, type ModelNotice, type RecognitionLanguage, type SpeechModel, type SpeechModels } from "./mygo";
import { I, Icon } from "./icons";
import { Logo } from "./logos";
import { confirmBox, debounce, errText, fail, loadStatus, Modal, pct, toast, value } from "./ui";
import { tr } from "./i18n";
import { LLMSection } from "./llms";
import { builtinModelLabel, PickModel, Privacy, Signal, Where, useKeyPrompt, type Models } from "./service";

export type Scan = Record<string, Found> | null;

/** What the speech engine in the app needs, where it can't run. */
export const NO_ENGINE = tr("需要 Apple 芯片和 macOS 15");

/** A model's size as Finder writes it: 713 MB, 2.5 GB. */
const size = (n: number) => (!n ? "" : n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : `${Math.max(1, Math.round(n / 1e6))} MB`);
/** A built-in model the settings name, by its name or its repository. */
const isModel = (m: SpeechModel, name: string) => m.name.toLowerCase() === name.trim().toLowerCase() || m.id === name.trim();
const Mark = ({ p }: { p: Provider }) => (p.where === "builtin" ? html`<${Icon} of=${I.builtin} />` : html`<${Logo} id=${p.id} />`);

export function ModelsPanel({ s, saved }: { s: PublicSettings; saved: (p: PublicSettings) => void }) {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [languages, setLanguages] = useState<RecognitionLanguage[]>([]);
  const [found, setFound] = useState<Scan>(null);
  const [engine, setEngine] = useState<SpeechModels | null>(null);
  const [systemReady, setSystemReady] = useState(false);
  const [choosing, setChoosing] = useState(false);
  const scan = () => {
    setFound(null);
    Library.detectServices().then((fs) => setFound(Object.fromEntries(fs.map((f) => [f.provider, f])))).catch(() => setFound({}));
  };
  const loadEngine = () => Library.speechModels().then(setEngine).catch((e) => { fail(e); setEngine({ available: false, default: "", models: [], packs: [], suggested: "" }); });
  useEffect(() => {
    Library.providers().then(setProviders).catch(fail);
    Library.recognitionLanguages().then(setLanguages).catch(fail);
    loadEngine();
    scan();
    // A download goes on with this page closed too; once one is done, the
    // models are read again for where they are and how big.
    return events.speechDownload.on((d) => {
      if (d.state === "done" || (!d.state && d.id.endsWith(".tzf.gz"))) { loadEngine(); return; }
      const update = (m: SpeechModel) => m.id === d.id || m.download.id === d.id ? { ...m, download: d } : m;
      setEngine((e) => e && { ...e, models: e.models.map(update), packs: e.packs.map(update) });
    });
  }, []);
  if (!providers.length || !languages.length || !engine) return html`<div class="empty"><${Icon} of=${I.loader} spin /></div>`;
  const setLanguage = async (language: string) => {
    try {
      saved(await Library.saveSettings({ owner_name: s.owner_name, owner_aliases: s.owner_aliases, language, export_folder: s.export_folder, watch_folders: s.watch_folders }));
      loadEngine();
      toast(tr("已保存"));
    } catch (e) { fail(e); }
  };
  const currentLang = s.language || "auto";
  const langOptions = languages.some((l) => l.id === currentLang) ? languages : [...languages, { id: currentLang, name: currentLang }];
  const langNote = s.asr.language_support && !s.asr.language_support.supported ? s.asr.language_support.note : "";
  const audio = s.asr.provider ? s.asr.provider !== "builtin" || engine.available : s.asr.system_asr && systemReady;
  const offline = (v: PublicSettings["asr"] | PublicSettings["llms"][number]) => {
    const f = found?.[v.provider];
    return f && !f.up && (!v.base_url || v.base_url === f.base_url);
  };
  const selected = new Set(["notes", "ask", "insight"].map(use => s.llm_uses[use] || s.llms[0]?.id));
  const unavailable = offline(s.asr) || s.llms.some(v => selected.has(v.id) && offline(v));
  return html`
    ${s.secrets_unavailable && html`<div class="processing-note" role="alert" data-tone="info">
      <${Signal} tone="info" text=${tr("已保存的 API Key 无法在此电脑解密，请重新填写。原加密文件已保留。")} /></div>`}
    ${audio && s.privacy.text && (s.privacy.local ? !unavailable : s.llm_backup && s.llms.length > 1) && html`<div class="processing-note" role="status" data-tone=${s.privacy.local ? "good" : "info"}>
      <${Signal} tone=${s.privacy.local ? "good" : "info"} text=${s.privacy.text} /></div>`}
    <section class="set" id="set-asr">
      <h2 class="sec-h"><${Icon} of=${I.asr} />${tr("转写@@标题")}</h2>
      <${Using} s=${s} providers=${providers} engine=${engine} found=${found} open=${() => setChoosing(true)} />
      <div class="form using-more"><label class=${langNote ? "lbl lbl-top" : "lbl"} for="asr-lang">${tr("识别语言")}</label>
        <div class="lang-field"><select id="asr-lang" class="input" value=${currentLang} onChange=${(e: Event) => setLanguage(value(e))}>
          ${langOptions.map((l) => html`<option value=${l.id}>${l.name}</option>`)}</select>
          ${langNote && html`<span role="status"><${Signal} tone="info" text=${langNote} /></span>`}</div>
        ${s.asr.provider === "builtin" && s.asr.model === "TinyASR" && engine.packs.length > 0 && html`<${LanguagePacks} engine=${engine} reload=${loadEngine} key=${currentLang} />`}
        <${SystemBackup} ready=${setSystemReady} key=${currentLang} s=${s} saved=${saved} />
      </div>
    </section>
    <${LLMSection} s=${s} providers=${providers} found=${found} scan=${scan} saved=${saved} />
    ${choosing && html`<${Choose} s=${s} providers=${providers} engine=${engine} found=${found} scan=${scan} saved=${saved} close=${() => setChoosing(false)} />`}`;
}

function SystemBackup({ s, saved, ready }: { ready: (ok: boolean) => void; s: PublicSettings; saved: (p: PublicSettings) => void }) {
  const enabled = s.asr.system_asr;
  const [state, setState] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    let current = true;
    setState("");
    Library.systemASRStatus(s.language, false).then((v) => { if (current) setState(v); })
      .catch(() => { if (current) setState("failed"); });
    return () => { current = false; };
  }, [enabled, s.language]);
  useEffect(() => ready(enabled && state === "ready"), [enabled, state]);
  const toggle = async () => {
    setBusy(true);
    try { saved(await Library.setSystemASR(!enabled)); toast(tr("已保存")); }
    catch (e) { fail(e); }
    finally { setBusy(false); }
  };
  const prepare = async () => {
    setBusy(true);
    try {
      const result = await Library.systemASRStatus(s.language, true);
      if (result !== "ready") toast(tr("系统转写尚未就绪"));
      setState(result === "failed" ? state : result);
    } catch (e) { fail(e); }
    finally { setBusy(false); }
  };
  const auto = !s.language || s.language === "auto";
  const note = !enabled ? ""
    : !state ? tr("检测中")
    : state === "download" || state === "missing" ? tr("缺少离线语音包")
    : state === "permission" ? tr("需要语音识别权限")
    : state === "denied" ? tr("请在系统设置中允许语音识别")
    : state === "english" ? tr("PocketSphinx 仅支持英文转写")
    : state === "pocketsphinx" ? tr("未安装 PocketSphinx 或英文语音包")
    : state === "unsupported" ? tr("系统转写不支持此语言")
    : state !== "ready" ? tr("系统转写不可用")
    : !s.asr.provider ? (auto ? tr("本机离线转写 · 系统语言") : tr("本机离线转写"))
    : auto ? tr("离线备用 · 系统语言") : tr("离线备用");
  return html`<label class="lbl" for="system-asr">${tr("系统转写")}</label>
    <div class="row"><input id="system-asr" type="checkbox" class="toggle" checked=${enabled} disabled=${busy} onChange=${toggle} />
      <div class="form-acts grow"><span class="dim" role="status">${enabled && state && state !== "ready"
        ? html`<${Signal} tone=${["permission", "download", "english", "unsupported"].includes(state) ? "info" : "error"} text=${note} />`
        : enabled && state === "ready" && !s.asr.provider ? html`<${Signal} tone="good" text=${note} />` : note}</span>
      ${enabled && (state === "download" || state === "permission") && html`<button class="btn sm" disabled=${busy} onClick=${prepare}>
        ${busy && html`<${Icon} of=${I.loader} spin />`}${state === "download" ? tr("下载语音包") : tr("授权")}</button>`}</div>
    </div>`;
}

// MARK: - What is in use

function Using({ s, providers, engine, found, open }: { s: PublicSettings; providers: Provider[]; engine: SpeechModels; found: Scan; open: () => void }) {
  const cur = s.asr;
  const p = providers.find((x) => x.id === cur.provider && x.asr);
  if (!p) {
    return html`<button class="using none" onClick=${open}><${Icon} of=${I.add} /><span class="grow"><b>${tr("选择服务")}</b></span><${Icon} of=${I.sub} /></button>`;
  }
  const m = p.where === "builtin" ? engine.models.find((x) => isModel(x, cur.model || engine.default)) : undefined;
  const f = found?.[p.id];
  const model = m ? builtinModelLabel(m.id) : cur.model || tr("默认模型");
  const note = m?.name === "TinyASR" ? tr("轻量 · TinyASR") : !m || m.present ? model : m.download.state === "downloading" ? tr`${model} · 正在下载 ${pct(m.download.fraction)}%` : tr`${model} · 首次转写时下载`;
  const down = (p.where === "local") && f && !f.up && (!cur.base_url || cur.base_url === p.base_url) ? tr("未运行") : p.where === "builtin" && !engine.available ? tr("不可用") : p.need_key && !cur.has_key ? tr("未填写 API Key") : "";
  return html`<button class="using" aria-label=${tr`${p.name}，更改`} onClick=${open}><${Mark} p=${p} />
    <span class="grow"><b>${p.name}</b><span class=${m ? "dim" : "dim trim"} title=${m?.id}>${note}</span></span>
    <${Where} what="asr" reach=${cur.reach} review=${!cur.consent && (cur.reach.where !== "here" || !!cur.reach.host)} error=${down} />
    <${Icon} of=${I.sub} /></button>`;
}

// MARK: - Choosing one

type ChooseProps = { s: PublicSettings; providers: Provider[]; engine: SpeechModels; found: Scan; scan: () => void; saved: (p: PublicSettings) => void; close: () => void };

function Choose({ s, providers, engine, found, scan, saved, close }: ChooseProps) {
  const cur = s.asr;
  const list = providers.filter((p) => p.asr);
  const [pid, setPid] = useState(list.some((p) => p.id === cur.provider) ? cur.provider : "");
  const [key, setKey] = useState(""); // one pasted for another service comes along
  const p = list.find((x) => x.id === pid);
  if (p) {
    return html`<${Modal} wide onClose=${close}><${Connect} key=${pid} p=${p} s=${s} list=${list} engine=${engine} found=${found?.[pid]} scanning=${found === null} scan=${scan}
      pasted=${key} back=${() => { setKey(""); setPid(""); }} pick=${(id: string, k: string) => { setKey(k); setPid(id); }} saved=${saved} close=${close} /></${Modal}>`;
  }
  // A local preset can point at a server on another computer.
  const remote = (x: Provider) => x.where === "local" && x.id === cur.provider && !cur.local;
  const tile = (x: Provider) => {
    const f = found?.[x.id], off = x.where === "builtin" && !engine.available;
    const n = f?.models.asr.length || 0;
    const note = remote(x) ? cur.reach.host : off ? tr("不可用") : x.where === "builtin" ? tr("可用")
      : x.where === "local" ? (found === null ? "" : !f?.up ? tr("未运行") : n && x.id !== "whispercpp" ? tr`运行中 · ${n} 个模型` : tr("可用"))
      : s.keys[x.id] || (x.id === cur.provider && cur.has_key) ? tr("已填写 API Key") : "";
    const dim = off || (x.where === "local" && !remote(x) && found !== null && !f?.up);
    return html`<button class=${"svc" + (x.id === cur.provider ? " on" : "") + (dim ? " off" : "")} aria-disabled=${off || undefined} title=${off ? tr("此电脑不支持内置转写") : ""} onClick=${() => { if (!off) setPid(x.id); }}>
      <${Mark} p=${x} /><span class="grow"><b>${x.name}</b>${note && html`<span class="dim">${note}</span>`}</span>${x.id === cur.provider && html`<${Icon} of=${I.check} />`}</button>`;
  };
  const near = list.filter((x) => x.where === "builtin" || (x.where === "local" && !remote(x)));
  const far = list.filter((x) => x.where === "cloud" || x.where === "custom" || remote(x));
  // What runs comes before what doesn't.
  const up = (x: Provider) => (x.where === "builtin" ? engine.available : !!found?.[x.id]?.up);
  near.sort((a, b) => Number(up(b)) - Number(up(a)));
  return html`<${Modal} wide title=${tr("选择转写服务")} onClose=${close}>
    <div class="svc-h"><${Icon} of=${I.local} /><b>${tr("本机")}</b><span class="grow"><${Signal} tone="good" text=${tr("录音不离开本机")} /></span>
      <button class="ibtn" aria-label=${tr("重新检测")} title=${tr("重新检测")} disabled=${found === null} onClick=${scan}><${Icon} of=${found === null ? I.loader : I.redo} spin=${found === null} /></button></div>
    <div class="svcs">${near.filter((x) => !x.relay).map(tile)}</div>
    <div class="svc-h"><${Icon} of=${I.cloud} /><b>${tr("云端")}</b><span class="grow"><${Signal} tone="info" text=${tr("录音会上传，服务方可以读取")} /></span></div>
    <div class="svcs">${near.filter((x) => x.relay && up(x)).map(tile)}${far.map(tile)}</div>
  </${Modal}>`;
}

type ConnectProps = {
  p: Provider; s: PublicSettings; list: Provider[]; engine: SpeechModels; found?: Found; scanning: boolean; scan: () => void;
  pasted: string; back: () => void; pick: (id: string, key: string) => void; saved: (p: PublicSettings) => void; close: () => void;
};

/** One service: what it needs, its models, and the button that tries and uses it. */
function Connect({ p, s, list, engine, found, scanning, scan, pasted, back, pick, saved, close }: ConnectProps) {
  const cur = s.asr;
  const mine = cur.provider === p.id;
  const builtin = p.where === "builtin";
  const [base, setBase] = useState(mine ? cur.base_url || p.base_url : p.base_url);
  const [model, setModel] = useState(mine ? cur.model : builtin && engine.packs.length ? "TinyASR" : p.manual_asr || "");
  const [key, setKey] = useState(pasted);
  const [models, setModels] = useState<Models>(null);
  const [guess, setGuess] = useState<{ key: string; ids: string[] }>({ key: "", ids: [] });
  const [shown, setShown] = useState<(ModelNotice & { base: string; model: string }) | null>(null);
  const notice = shown?.base === base && shown.model === model ? shown : null;
  const [warning, setWarning] = useState<{ model: string; language: string; note: string } | null>(null);
  const checkLanguage = !!model.trim() || (mine && !cur.model) || builtin;
  const langNote = checkLanguage && warning?.model === model && warning.language === s.language && warning.note;
  useEffect(() => {
    if (!checkLanguage) return;
    let current = true;
    Library.asrLanguageNote(p.id, model, s.language).then(note => {
      if (current) setWarning({ model, language: s.language, note });
    }).catch(e => { if (current) fail(e); });
    return () => { current = false; };
  }, [p.id, model, s.language, checkLanguage]);
  const reach = notice?.reach;
  const agree = !!notice?.scope && (!mine || notice.scope !== cur.consent);
  const [more, setMore] = useState(false);
  const [test, setTest] = useState<{ busy?: boolean; ok?: string; error?: string }>({});
  const address = (v: string) => (v.trim() || p.base_url || "").replace(/\/+$/, "");
  const typed = key.trim(), endpoint = address(base);
  const savedKey = mine ? (endpoint && endpoint === address(cur.base_url) ? cur.key_hint : "") : p.base_url && endpoint === address(p.base_url) ? s.keys[p.id] : "";
  // Check key shapes for presets. Custom gateways can use any format.
  const known = guess.key === typed, fits = known && (p.where === "custom" || guess.ids.length === 0 || guess.ids.includes(p.id));
  useEffect(() => {
    if (typed.length < 16) { setGuess({ key: typed, ids: [] }); return; }
    let on = true;
    const done = (ids: string[]) => { if (on) setGuess({ key: typed, ids }); };
    Library.guessKey(typed).then((g) => {
      // Ling has no unique key prefix. A shared shape alone can't rule it out.
      done(p.id === "ling" && g.length > 1 ? [] : g.filter((x) => list.some((y) => y.id === x)));
    }).catch(() => done([]));
    return () => { on = false; };
  }, [typed]);
  const turn = useRef(0), trying = useRef(0);
  const fetchModels = useMemo(() => debounce((b: string, k: string, n: number) => {
    if (n !== turn.current) return;
    const done = (m: Models) => { if (n === turn.current) setModels(m); };
    Library.listModels(p.id, b, k).then((r) => done({ list: r.asr, error: r.error })).catch((e) => done({ list: [], error: errText(e) }));
  }, 350), []);
  const invalid = !!base.trim() && shown?.base === base && shown.reach.where === "invalid";
  const ready = shown?.base === base && !invalid && (p.need_key ? !!(typed ? fits : savedKey) : p.where !== "custom" || !!base.trim());
  const running = p.where !== "local" || !!found?.up || base !== p.base_url;
  const manual = !!p.manual_asr && endpoint === address(p.base_url);
  const [attempt, retry] = useState(0);
  useEffect(() => {
    const n = ++turn.current;
    setModels(null);
    if (!builtin && !manual && ready && running && !scanning && known && fits) fetchModels(base, fits ? typed : "", n);
    return () => { turn.current++; };
  }, [base, typed, known, fits, ready, running, scanning, manual, attempt]);
  useEffect(() => { if (p.id === "whispercpp" && !mine && !model && models?.list[0]) setModel(models.list[0].id); }, [models]);
  // Do not show the old destination or enable save while the new one is pending.
  useEffect(() => {
    let current = true;
    Library.asrNotice(p.id, base, model).then(r => {
      if (current) setShown({ base, model, ...r });
    }).catch(e => { if (current) fail(e); });
    return () => { current = false; };
  }, [base, model]);
  // An address of a service the settings know is that service's.
  const [known2, setKnown2] = useState("");
  useEffect(() => { if (p.where === "custom") Library.guessURL(base).then((g) => setKnown2(list.some((x) => x.id === g) ? g : "")).catch(() => {}); }, [base]);

  const input = () => ({ consent: notice?.scope || "", provider: p.id, base_url: base, model, api_key: key, clear_key: false });
  const same = (a: string, b: string) => (builtin ? (a.trim() || engine.default).toLowerCase() === (b.trim() || engine.default).toLowerCase() : a === b);
  const changed = !mine || (base !== cur.base_url && base !== p.base_url) || (mine && !!cur.base_url && base !== cur.base_url) || !same(model, cur.model) || !!typed;
  const dirty = changed || agree;
  const save = async () => {
    if (!reach || reach.where === "invalid") return;
    try {
      saved(await Library.saveASR(input()));
      loadStatus();
      toast(mine ? tr("已保存") : tr`已改用 ${p.where === "custom" ? reach.host : p.name}`);
      close();
    } catch (e) { fail(e); }
  };
  const run = async () => {
    if (agree && !changed) { await save(); return; }
    if (builtin) { // Only Qwen can download on save. Packs require an explicit click.
      const m = engine.models.find((x) => isModel(x, model || engine.default));
      if (m && m.name !== "TinyASR" && !m.present && m.download.state !== "downloading") Library.downloadSpeechModel(m.name).catch(fail);
      await save();
      return;
    }
    // Another model or key picked meanwhile makes this answer no one's.
    const n = ++trying.current, mineStill = () => n === trying.current;
    setTest({ busy: true });
    try {
      const r = await Library.testASR(input());
      if (!mineStill()) return;
      if (!r.ok) { setTest({ error: r.error }); return; }
      if (dirty) { setTest({}); await save(); } else setTest({ ok: tr`测试通过 · ${r.seconds} 秒` });
    } catch (e) { if (mineStill()) setTest({ error: errText(e) }); }
  };
  useEffect(() => { setTest({}); return () => { trying.current++; }; }, [base, model, typed]);
  const { keyBad, promptKey, keyError } = useKeyPrompt(models, !!typed || !!savedKey);
  const others = known && !fits ? guess.ids : [];
  const missingKey = p.need_key && !typed && !savedKey;
  const hint = manual ? tr("此服务未提供模型列表") : missingKey ? tr("请填写 API Key") : !running && !scanning ? tr`${p.name} 未运行` : "";
  const can = !!reach && ready && (builtin ? engine.models.some(m => isModel(m, model || engine.default)) && (dirty || !mine) : running && !keyBad && !others.length && (!!model.trim() || (mine && !cur.model && endpoint === address(cur.base_url))));

  const url = (label: string) => html`<label class="lbl" for="svc-url">${label}</label>
    <input id="svc-url" class="input" aria-invalid=${invalid} placeholder="https://example.com/v1" spellcheck=${false} autofocus=${p.where === "custom"} value=${base} onInput=${(e: Event) => {
      const next = value(e);
      if (address(next) !== endpoint) { setKey(""); if (!mine && manual && model === p.manual_asr) setModel(""); }
      setBase(next);
    }} />`;
  return html`<header class="svc-top"><button class="back" onClick=${back}><${Icon} of=${I.back} />${tr("其他服务")}</button>
      <h3><${Mark} p=${p} />${p.name}</h3></header>
    <div class="form svc-form">
      ${p.where === "custom" && html`${url(tr("地址"))}${known2 && html`<span></span><div class="guess"><span class="dim">${tr("此地址属于")}</span><button class="btn sm" onClick=${() => pick(known2, key)}><${Logo} id=${known2} />${list.find((x) => x.id === known2)?.name}</button></div>`}`}
      ${(p.need_key || p.where === "custom" || (p.where === "local" && (more || !!typed || !!savedKey || promptKey || endpoint !== address(p.base_url)))) && html`
        <label class="lbl" for="svc-key">API Key</label>
        <div class="row"><input id="svc-key" class="input grow" type="password" aria-invalid=${keyBad || others.length > 0} autofocus=${p.need_key && !savedKey} placeholder=${savedKey || (p.need_key || promptKey ? tr("粘贴 API Key") : tr("可不填"))} value=${key} onInput=${(e: Event) => setKey(value(e))} />
          ${p.key_url && html`<button class="btn quiet" title=${tr`在浏览器中打开 ${p.name} 的 API Key 页面`} onClick=${() => Library.openKeyPage(p.id).catch(fail)}><${Icon} of=${I.external} />${tr("获取")}</button>`}</div>
        ${others.length > 0 && html`<span></span><div class="guess"><${Signal} tone="error" text=${tr("此 Key 可能属于")} />${others.map((g) => html`<button class="btn sm" onClick=${() => pick(g, key)}><${Logo} id=${g} />${list.find((x) => x.id === g)?.name}</button>`)}</div>`}`}
      ${builtin ? html`<span class="lbl lbl-top">${tr("模型")}</span><div class="mdls" role="radiogroup" aria-label=${tr("模型")}>${engine.models.map((m) => html`<${BuiltinModel} m=${m} on=${isModel(m, model || engine.default)} pick=${() => setModel(m.name)} />`)}</div>
          ${(model || engine.default) === "TinyASR" && engine.packs.length > 0 && html`<${LanguagePacks} engine=${engine} key=${s.language} />`}
          ${more && html`<label class="lbl" for="asr-hub">${tr("下载源")}</label>
            <select id="asr-hub" class="input" value=${s.model_hub} onChange=${async (e: Event) => { try { saved(await Library.saveModelHub(value(e))); } catch (x) { fail(x); } }}>
              <option value="">${tr("自动")}</option><option value="huggingface">Hugging Face</option><option value="mirror">${tr("国内镜像")}</option></select>`}`
        : !invalid && !others.length && (ready || hint || model) && html`<span class="lbl lbl-top">${tr("模型")}</span><${PickModel} models=${keyBad ? { list: [], error: keyError } : models}
            value=${model} set=${setModel} fallback=${mine && !cur.model} hint=${hint} fixed=${p.id === "whispercpp" && !!models?.list.length && (!mine || models.list.some(m => m.id === model))}
            retry=${manual || missingKey ? undefined : !running ? scan : () => retry(attempt + 1)} />`}
      ${langNote && html`<span></span><span role="status"><${Signal} tone="info" text=${langNote} /></span>`}
      ${more && !builtin && p.where !== "custom" && url(tr("地址"))}
      ${!more && p.where !== "custom" && html`<span></span><div><button class="btn sm quiet svc-more" onClick=${() => setMore(true)}>${tr("更多选项")}<${Icon} of=${I.down} /></button></div>`}
    </div>
    ${running && reach && (p.where !== "custom" || !!base.trim()) && html`<${Privacy} key=${notice?.scope} what="asr" reach=${reach} accepted=${mine && !agree} />`}
    ${test.error && html`<p class="svc-err" data-tone="error" role="alert"><${Icon} of=${I.error} /><span class="grow">${test.error}</span>${dirty && html`<button class="btn sm quiet" onClick=${save}>${agree ? tr("同意并保存") : tr("仍然使用")}</button>`}</p>`}
    <div class="acts">${test.ok && html`<${Signal} tone="good" text=${test.ok} />`}
      <button class="btn" onClick=${close}>${dirty ? tr("取消") : tr("完成")}</button>
      ${running && !(builtin && !dirty) && html`<button class="btn primary" disabled=${!can || !!test.busy} onClick=${run}>${test.busy && html`<${Icon} of=${I.loader} spin />`}${test.busy ? tr("正在测试") : !dirty ? tr("测试") : agree ? tr("同意并保存") : mine ? tr("保存") : p.where === "custom" ? tr("使用此服务") : tr`使用 ${p.name}`}</button>`}</div>`;
}

/** A built-in model: what it takes, and whether it is on this Mac, or how its download goes. */
function BuiltinModel({ m, on, pick }: { m: SpeechModel; on: boolean; pick: () => void }) {
  return html`<div class=${"mdl intent" + (on ? " on" : "")} key=${m.id}>
    <button class="mdl-main" role="radio" aria-checked=${on ? "true" : "false"} onClick=${pick}><${Icon} of=${on ? I.done : I.open} filled=${on} />
      <span class="trim" title=${m.id}><b>${builtinModelLabel(m.id)}</b><span class="dim">${m.label}${m.size > 0 && " · " + size(m.size)}</span></span></button>
    ${m.name === "TinyASR" ? html`<span class="dim">${tr("录音后转写")}</span>` : html`<${PackAction} m=${m} />`}
  </div>`;
}

function LanguagePacks({ engine, reload }: { engine: SpeechModels; reload?: () => void }) {
  const [chosen, choose] = useState("");
  const pack = engine.packs.find(x => x.id === (chosen || engine.suggested)) || engine.packs[0];
  if (!pack) return null;
  const installed = engine.packs.filter(x => x.present);
  const remove = async (m: SpeechModel) => {
    if (!await confirmBox(tr`删除「${m.label}」语言包？`, tr("删除"), tr("已保存的录音和原文会保留"), true)) return;
    try { await Library.deleteTinyPack(m.id); reload?.(); } catch (e) { fail(e); }
  };
  return html`<label class="lbl lbl-top" for=${reload ? "packs" : "packs-sheet"}>${tr("语言包")}</label>
    <div class="tiny-packs">
      <div class="row"><select id=${reload ? "packs" : "packs-sheet"} class="input grow" value=${pack.id} onChange=${(e: Event) => choose(value(e))}>
        ${engine.packs.map(m => html`<option value=${m.id}>${m.label}${m.present ? " ✓" : ""}</option>`)}
      </select><span class="dim">${size(pack.size)}</span><${PackAction} m=${pack} /></div>
      ${reload && installed.map(m => html`<div class="row" key=${m.id}><span class="grow trim">${m.label}</span><span class="dim">${size(m.size)}</span>
        <button class="ibtn" aria-label=${tr`删除「${m.label}」语言包`} title=${tr("删除")} onClick=${() => remove(m)}><${Icon} of=${I.trash} /></button></div>`)}
    </div>`;
}

function PackAction({ m }: { m: SpeechModel }) {
  const d = m.download;
  return m.present ? html`<span class="dim">${tr("已下载")}</span>`
      : d.state === "downloading" ? html`<span class="bar" role="progressbar" aria-valuenow=${pct(d.fraction)} aria-valuemin="0" aria-valuemax="100"><i style=${{ width: `${pct(d.fraction)}%` }}></i></span>
          <b class="mdl-pct">${d.fraction > 0 ? `${pct(d.fraction)}%` : tr("连接中")}</b>
          ${d.stoppable && html`<button class="ibtn" aria-label=${tr("停止下载")} title=${tr("停止下载")} onClick=${() => Library.stopSpeechDownload(m.name).catch(fail)}><${Icon} of=${I.close} /></button>`}`
      : html`${d.state === "failed" && html`<${Signal} tone="error" text=${tr("下载失败")} />`}
          <button class=${m.name.endsWith(".tzf.gz") ? "btn sm" : "ibtn"} aria-label=${tr("下载")} title=${tr("下载")} onClick=${() => Library.downloadSpeechModel(m.name).catch(fail)}><${Icon} of=${I.download} />${m.name.endsWith(".tzf.gz") && tr("下载")}</button>`;
}

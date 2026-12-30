import { render } from 'preact';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Icon, type IconType } from '../src/icons';
import Add from 'reicon-preact/icons/Add';
import ArrowUpRight from 'reicon-preact/icons/ArrowUpRight';
import ChatRoundDots from 'reicon-preact/icons/ChatRoundDots';
import Checklist from 'reicon-preact/icons/Checklist';
import ChevronDown from 'reicon-preact/icons/ChevronDown';
import Github from 'reicon-preact/icons/Github';
import Globe from 'reicon-preact/icons/Globe';
import Hierarchy2 from 'reicon-preact/icons/Hierarchy2';
import Maximize from 'reicon-preact/icons/Maximize';
import X from 'reicon-preact/icons/X';
import Menu from 'reicon-preact/icons/Menu';
import { faq, github, lang, languages, links, tr } from './site';
import mark from '../resources/icon.svg';
import meeting from '../docs/images/recording.png';
import meetingEn from '../docs/images/recording.en.png';
import live from '../docs/images/recording-live.png';
import liveEn from '../docs/images/recording-live.en.png';
import { Accent } from './accent';
import { Headline } from './headline';
import { Models } from './models';
import { useDownloads } from './downloads';
import { Voices } from './voices';
import { Integrations } from './integrations';

const download = tr('下载记得', '下載記得', 'Download ActaViva');
const models = tr('模型选择', '模型選擇', 'Models');
const features = tr('功能概览', '功能概覽', 'Features');
const voices = tr('声纹识别', '聲紋辨識', 'Speakers');
const integrations = tr('工具接入', '工具整合', 'Integrations');
const questions = tr('常见问题', '常見問題', 'FAQ');
const docs = tr('使用文档', '使用文件', 'Docs');
const close = tr('关闭', '關閉', 'Close');
const intro = tr('用端侧模型离线转写、提炼要点，\n或自带 API Key 接入云端。', '用裝置端模型離線轉錄、整理重點，\n或自備 API Key 連接雲端。', 'Run models on your device,\nor use your own API key in the cloud.');
document.documentElement.lang = lang;
document.title = tr('记得 ActaViva · 开源的跨平台录音整理工具', '記得 ActaViva · 開源的跨平台錄音整理工具', 'ActaViva · Open-source, cross-platform audio notes');
document.querySelector<HTMLMetaElement>('meta[name="description"]')!.content = intro.replace('\n', lang === 'en' ? ' ' : '') + tr(
  '记得 ActaViva 支持 macOS、Windows、Linux 和 HarmonyOS，采用 MIT 许可。',
  '記得 ActaViva 支援 macOS、Windows、Linux 和 HarmonyOS，採用 MIT 授權。',
  ' Available on macOS, Windows, Linux and HarmonyOS under the MIT license.',
);

// Keep the phrases together on narrow screens, without adding spaces between Chinese words.
function Lines({ text }: { text: string }) {
  const [first = '', second] = text.split('\n');
  return <>{first}{lang === 'en' && ' '}<span>{second}</span></>;
}

function Brand() {
  return <a class="brand" href="#top"><img src={mark} alt="" width="36" height="36" />ActaViva</a>;
}

function Language() {
  return <label class="language">
    <Icon of={Globe} /><span>{languages[lang]}</span><Icon of={ChevronDown} />
    <select aria-label={tr('语言', '語言', 'Language')} value={lang} onChange={e => {
      const url = new URL(location.href);
      url.searchParams.set('lang', e.currentTarget.value);
      location.assign(url);
    }}>
      {Object.entries(languages).map(([code, name]) => <option key={code} value={code}>{name}</option>)}
    </select>
  </label>;
}

function Header() {
  const [open, setOpen] = useState(false);
  const menu = useRef<HTMLButtonElement>(null);
  return <header class="header wrap" onKeyDown={e => {
    if (e.key === 'Escape' && open) { setOpen(false); menu.current?.focus(); }
  }} onFocusOut={e => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOpen(false); }}>
    <Brand />
    <button class="menu" aria-expanded={open} aria-controls="links" ref={menu} onClick={() => setOpen(!open)}
      aria-label={tr('导航', '導覽', 'Navigation')}><Icon of={open ? X : Menu} /></button>
    <nav id="links" class={open ? 'opened' : ''} onClick={() => setOpen(false)}>
      <a href="#models">{models}</a>
      <a href="#features">{features}</a>
      <a href="#voices">{voices}</a>
      <a href="#integrations">{integrations}</a>
      <a href="#faq">{questions}</a>
      <a href={links.readme}>{docs}<Icon of={ArrowUpRight} /></a>
    </nav>
    <div class="actions">
      <Language />
      <a class="repo" href={github} aria-label="GitHub"><Icon of={Github} /></a>
    </div>
  </header>;
}

function Screenshot({ recording = false }: { recording?: boolean }) {
  const image = recording ? (lang === 'en' ? meetingEn : meeting) : (lang === 'en' ? liveEn : live);
  const alt = recording ? tr('官网上线周会的纪要与原文', '官網上線週會的會議紀錄與逐字稿', 'Notes and transcript for a website launch meeting') :
    tr('实时转写与思维导图', '即時轉錄與心智圖', 'Live transcript and mind map');
  const modal = useRef<HTMLDialogElement>(null);
  return <>
    <button class={'window ' + (recording ? 'meeting' : 'live')} onClick={() => modal.current?.showModal()}
      aria-haspopup="dialog" aria-label={tr('放大查看', '放大檢視', 'Enlarge screenshot') + ' · ' + alt}>
      {recording && <span aria-hidden="true" class="lights"><i /><i /><i /></span>}
      <img src={image} width="1800" height={recording ? 1209 : 675} alt={alt} loading={recording ? 'eager' : 'lazy'} />
      <span class="enlarge"><Icon of={Maximize} /></span>
    </button>
    <dialog ref={modal} class="viewer" aria-label={alt} onClick={e => { if (e.target === modal.current) modal.current?.close(); }}>
      <button class="dismiss" aria-label={close} onClick={() => modal.current?.close()}><Icon of={X} /></button>
      <div class="full-image"><img alt={alt} src={image} loading="lazy" /></div>
    </dialog>
  </>;
}

function Feature({ icon, name, text }: { icon: IconType; name: string; text: string }) {
  return <div><h3><Icon of={icon} />{name}</h3><p>{text}</p></div>;
}

function Features() {
  return <section class="features" id="features">
    <div class="content">
      <h2><Accent text={tr('边录音，边[整理]。', '邊錄音，邊[整理]。', 'Take notes [as you record].')} /></h2>
      <Screenshot />
      <div class="highlights">
        <Feature icon={Hierarchy2} name={tr('实时导图', '即時心智圖', 'Live mind map')}
          text={tr('在 Mac 或 HarmonyOS 上边录边转写，决定、待办和问题同步出现在导图里。', '在 Mac 或 HarmonyOS 上同步錄音與轉錄，決定、待辦與問題隨即出現在心智圖中。', 'On Mac and HarmonyOS, follow live transcripts, decisions, tasks and open questions as you record.')} />
        <Feature icon={ChatRoundDots} name={tr('跨录音问答', '跨錄音問答', 'Ask across recordings')}
          text={tr('上周的课讲了什么？几次访谈有哪些共同观点？向录音库提问，点回答里的时间就能回听原话。', '上週的課講了什麼？幾次訪談有哪些共同觀點？向錄音庫提問，點選回答中的時間就能回聽原話。', 'Review last week’s classes or find common themes across interviews. Select a timestamp in the answer to hear the original words.')} />
        <Feature icon={Checklist} name={tr('集中跟进待办', '集中追蹤待辦', 'Track action items')}
          text={tr('汇总会议、通话和语音速记里的待办，查看负责人和截止日期，逐项标记完成。', '彙整會議、通話與語音速記中的待辦事項，查看負責人與截止日期，逐項標記完成。', 'Collect tasks from meetings, calls and voice memos with owners and due dates. Check them off as you go.')} />
      </div>
    </div>
  </section>;
}

function App() {
  const downloads = useDownloads();
  const main = useRef<HTMLElement>(null);
  const faqSection = useRef<HTMLElement>(null);
  useEffect(() => {
    if (location.hash) document.getElementById(location.hash.slice(1))?.scrollIntoView({ behavior: 'instant' });
  }, []);
  useLayoutEffect(() => {
    const root = main.current, section = faqSection.current;
    if (!root || !section) return;
    let lastWidth = -1;
    const sync = (force = false) => {
      const width = Math.round(section.getBoundingClientRect().width);
      if (!force && width === lastWidth) return;
      lastWidth = width;
      let opened = 0;
      for (const item of section.querySelectorAll<HTMLDetailsElement>('details[open]')) {
        const summary = item.querySelector('summary');
        if (!summary) continue;
        const border = parseFloat(getComputedStyle(item).borderBottomWidth) || 0;
        opened += item.getBoundingClientRect().height - summary.getBoundingClientRect().height - border;
      }
      root.style.setProperty('--faq-base', `${Math.round(section.getBoundingClientRect().height - opened)}px`);
    };
    sync(true);
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(() => sync()) : null;
    observer?.observe(section);
    let active = true;
    document.fonts?.ready.then(() => { if (active) sync(true); });
    return () => { active = false; observer?.disconnect(); };
  }, []);
  return <div id="top">
    <Header />
    <main ref={main}>
      <section class="hero">
        <div class="headline">
          <Headline />
          <p><Lines text={intro} /></p>
          {downloads.actions}
          {downloads.platforms}
        </div>
        <div class="stage">
          <div class="landscape" aria-hidden="true" />
          <Screenshot recording />
        </div>
      </section>
      <Models />
      <Features />
      <Voices />
      <Integrations />
      <section class="faq content" id="faq" ref={faqSection}>
        <h2>{questions}</h2>
        <div>{faq.map(([q, a]) => <details key={q}>
          <summary>{q}<Icon of={Add} /></summary><p>{a}</p>
        </details>)}</div>
      </section>
      <section class="get" aria-label={download}>
        <img src={mark} alt="" width="64" height="64" />
        <h2>{tr('记得 ActaViva', '記得 ActaViva', 'ActaViva')}</h2>
        {downloads.actions}
      </section>
    </main>
    <footer class="wrap">
      <Brand />
      <div>
        <a href={links.cli}>CLI &amp; MCP</a>
        <a href={links.privacy}>{tr('隐私政策', '隱私權政策', 'Privacy')}</a>
        <a href={links.notices}>{tr('第三方声明', '第三方聲明', 'Third-party notices')}</a>
        <a href={links.license}>{tr('MIT 许可', 'MIT 授權', 'MIT license')}</a>
      </div>
    </footer>
    {downloads.picker}
  </div>;
}

render(<App />, document.getElementById('site')!);

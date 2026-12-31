import { useEffect, useRef, useState } from 'preact/hooks';
import { Icon } from '../src/icons';
import ArrowUpRight from 'reicon-preact/icons/ArrowUpRight';
import DownloadIcon from 'reicon-preact/icons/Download';
import Github from 'reicon-preact/icons/Github';
import Monitor from 'reicon-preact/icons/Monitor';
import Refresh from 'reicon-preact/icons/Refresh';
import X from 'reicon-preact/icons/X';
import { github, platforms, systems, tr, type Platform } from './site';
import { detectTarget, latestStable, preferredDownload, type Download, type Release, type Target } from './release';
import { PlatformMark } from './platform-mark';

const choosePlatform = tr('选择平台', '選擇平台', 'Choose platform');
const support = tr('支持平台', '支援平台', 'Platforms');
const retry = tr('重试', '重試', 'Retry');
const signing = tr('未签名 HAP，安装前需自行签名。', '未簽署的 HAP，安裝前需自行簽署。', 'Sign the unsigned HAP before installing it.');
const stores = { mac: 'Mac App Store', windows: 'Microsoft Store', harmony: 'AppGallery' };
const formatOrder = ['store', 'MSI', 'ZIP', 'EXE', 'DEB', 'RPM', 'AppImage', 'tar.gz', 'DMG', 'HAP'];

function packageOrder(a: Download, b: Download) {
  const format = formatOrder.indexOf(a.format) - formatOrder.indexOf(b.format);
  if (format || a.format === 'store' || b.format === 'store') return format;
  return Number(a.arch === 'arm64') - Number(b.arch === 'arm64');
}

function Platforms({ select, selected, inDialog }: { select: (id: Platform) => void; selected?: Platform; inDialog?: boolean }) {
  return <div class="platforms" role="group" aria-label={choosePlatform}>
    {systems.map(id => <button key={id} aria-haspopup={inDialog ? undefined : 'dialog'} aria-pressed={inDialog ? id === selected : undefined} onClick={() => select(id)}>
      <PlatformMark id={id} />{platforms[id].name}
    </button>)}
  </div>;
}

function packageLabel(file: Download) {
  if (file.format === 'store') return stores[file.platform];
  if (file.format === 'HAP') return tr('未签名 HAP', '未簽署的 HAP', 'Unsigned HAP');
  const chip = file.platform === 'mac' ? tr('Apple 芯片', 'Apple 晶片', 'Apple silicon') : file.arch === 'arm64' ? 'ARM64' : 'x64';
  const format = file.format === 'ZIP' ? tr('绿色版 ZIP', '可攜版 ZIP', 'Portable ZIP') : file.format;
  return chip + ' · ' + format;
}

function DownloadLink({ file, primary = false }: { file: Download; primary?: boolean }) {
  const store = file.format === 'store';
  const os = platforms[file.platform].name;
  const label = primary && !store ? tr('下载 ' + os, '下載 ' + os, 'Download for ' + os) : packageLabel(file);
  return <a class={primary ? 'button primary' : 'package-link'} href={file.url} target="_blank" rel="noopener noreferrer">
    <Icon of={store ? ArrowUpRight : DownloadIcon} />{label}
  </a>;
}

// A single request drives both calls to action and the manual platform picker.
export function useDownloads() {
  const dialog = useRef<HTMLDialogElement>(null);
  const [selected, select] = useState<Platform>();
  const [target, setTarget] = useState<Target>({});
  const [state, setState] = useState<Release | null | 'loading' | 'error'>('loading');
  const [attempt, setAttempt] = useState(0);
  useEffect(() => { void detectTarget(navigator).then(setTarget); }, []);
  useEffect(() => {
    const request = new AbortController();
    const timeout = window.setTimeout(() => request.abort(), 8000);
    let active = true;
    latestStable(request.signal).then(result => { if (active) setState(result); })
      .catch(() => { if (active) setState('error'); })
      .finally(() => clearTimeout(timeout));
    return () => { active = false; clearTimeout(timeout); request.abort(); };
  }, [attempt]);

  function reload() {
    setState('loading');
    setAttempt(n => n + 1);
  }
  function open(platform?: Platform) {
    select(platform);
    dialog.current?.showModal();
    dialog.current?.scrollTo(0, 0);
  }
  const release = typeof state === 'object' ? state : null;
  const direct = release && preferredDownload(release, target);
  const files = release?.downloads.filter(file => file.platform === selected).sort(packageOrder) ?? [];
  const status = state === 'loading' ? tr('正在获取正式版…', '正在取得正式版…', 'Checking for a release…')
    : state === 'error' ? tr('暂时无法获取版本信息', '暫時無法取得版本資訊', 'Release information unavailable')
    : state === null ? tr('正式版尚未发布', '正式版尚未發布', 'No stable release yet')
    : state.tag;
  const actions = <>
    <div class="buttons">
      {direct ? <DownloadLink file={direct} primary /> : state === 'error' ?
        <button class="button primary" onClick={reload}><Icon of={Refresh} />{retry}</button> :
        <button class="button primary" aria-haspopup="dialog" onClick={() => open(target.platform)}>
          <Icon of={release ? DownloadIcon : Monitor} />{release ? choosePlatform : support}
        </button>}
      <a class="button secondary" href={github}><Icon of={Github} />GitHub<Icon of={ArrowUpRight} /></a>
    </div>
    <div class="release-status" role="status">{status}{direct && direct.format !== 'store' && <> · {direct.format === 'HAP' ? signing : packageLabel(direct)}</>}</div>
  </>;
  const picker = <dialog class="installer" aria-labelledby="download-title" ref={dialog} onClick={e => {
    if (e.target === dialog.current) dialog.current?.close();
  }}>
    <button class="dismiss" aria-label={tr('关闭', '關閉', 'Close')} onClick={() => dialog.current?.close()}><Icon of={X} /></button>
    <div class="download">
      <h2 id="download-title">{release ? choosePlatform : support}</h2>
      <Platforms inDialog selected={selected} select={select} />
      {selected && <>
        <h3>{platforms[selected].name}</h3>
        <p>{platforms[selected].detail}</p>
        {files.some(file => file.format === 'HAP') && <p class="hap-notice">{signing}</p>}
      </>}
      <div class="release-status" role="status">{status}{release && selected && !files.length && <> · {tr('该平台暂无下载', '此平台暫無下載項目', 'No download for this platform')}</>}</div>
      {state === 'error' && <button class="button primary" onClick={reload}><Icon of={Refresh} />{retry}</button>}
      {files.length > 0 && <div class="packages">{files.map(file => <DownloadLink key={file.url} file={file} />)}</div>}
    </div>
  </dialog>;
  return { actions, platforms: <Platforms select={open} />, picker };
}

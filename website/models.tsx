import { useEffect, useState } from 'preact/hooks';
import Cpu from 'reicon-preact/icons/Cpu';
import Key from 'reicon-preact/icons/Key';
import Laptop from 'reicon-preact/icons/Laptop';
import Cloud from 'reicon-preact/icons/Cloud';
import Shuffle from 'reicon-preact/icons/Shuffle';
import ArrowUpRight from 'reicon-preact/icons/ArrowUpRight';
import DocumentText from 'reicon-preact/icons/DocumentText';
import { Icon } from '../src/icons';
import { Accent } from './accent';
import { platforms, systems, links, tr } from './site';
import { Providers } from './providers';
import { PlatformMark } from './platform-mark';

const modes = {
  local: {
    icon: Cpu, label: tr('全程本地', '全程本機', 'On device'),
    title: tr('从录音到笔记，都在本机。', '從錄音到筆記，都在本機。', 'Keep it all on your device.'),
    copy: tr('用端侧模型或系统语音识别离线转写，再让本地大模型整理结论、提取待办。提前备好模型，断网也能用。',
      '用裝置端模型或系統語音辨識離線轉錄，再讓本機的大型語言模型整理結論與待辦事項。事先備妥模型，離線也能用。',
      'Transcribe with an on-device model or system speech recognition. Let a local language model summarize decisions and list action items. Once the models are ready, you can work offline.'),
  },
  hybrid: {
    icon: Shuffle, label: tr('混合处理', '混合處理', 'Hybrid'),
    title: tr('音频留在本机。', '音訊留在本機。', 'Keep audio local.'),
    copy: tr('在本机完成转写，只把相关文字发给你选的云端模型来整理笔记。发送前，可在设置里查看哪些内容会发给谁。',
      '在本機完成轉錄，只將相關文字傳給你選擇的雲端模型來整理筆記。傳送前，可在設定中查看內容和接收對象。',
      'Transcribe on your device, then send just the relevant text to your chosen cloud model for notes. Review the recipient and what will be sent in Settings.'),
  },
  byok: {
    icon: Key, label: tr('自带 API Key', '自備 API Key', 'Bring your own key'),
    title: tr('接入你常用的模型。', '連接你常用的模型。', 'Bring your own key.'),
    copy: tr('用自己的 API Key，分别选择转写和整理笔记的服务商。云端转写会上传已保存的录音，整理笔记的模型收到的是文字。也可以通过兼容 OpenAI 的接口接入自托管模型。',
      '用自己的 API Key，分別選擇轉錄和整理筆記的服務商。雲端轉錄會上傳已儲存的錄音，整理筆記的模型收到的是文字。也能透過與 OpenAI 相容的介面連接自行架設的模型。',
      'Choose providers for transcription and notes independently. Cloud transcription uploads saved audio. The notes model receives text. You can also connect self-hosted models through an OpenAI-compatible endpoint.'),
  },
};

type Mode = keyof typeof modes;
const names = Object.keys(modes) as Mode[];
const linkedMode = () => names.find(id => location.hash === '#' + id);

function Hybrid() {
  return <ol class="hybrid">
    <li><Icon of={Laptop} />{tr('本地转写', '本機轉錄', 'Transcribe locally')}</li>
    <li><Icon of={DocumentText} />{tr('只发送文字', '只傳送文字', 'Send only text')}</li>
    <li><Icon of={Cloud} />{tr('云端整理笔记', '雲端整理筆記', 'Get cloud notes')}</li>
  </ol>;
}

export function Models() {
  const [mode, setMode] = useState<Mode>(linkedMode() ?? 'local');
  useEffect(() => {
    const followLink = () => {
      const id = linkedMode();
      if (id) setMode(id);
    };
    window.addEventListener('hashchange', followLink);
    return () => window.removeEventListener('hashchange', followLink);
  }, []);
  function select(id: Mode) {
    setMode(id);
    history.replaceState(history.state, '', '#' + id);
  }
  const current = modes[mode];
  return <section class="models content" id="models">
    <h2><Accent text={tr('本地或云端，由[你]决定。', '本機或雲端，由[你]決定。', 'Local or cloud? [You] decide.')} /></h2>
    <div class="choices" role="group" aria-label={tr('处理方式', '處理方式', 'Processing options')}>
      {names.map(id => <button key={id} id={id} aria-pressed={mode === id} onClick={() => select(id)}>
        <Icon of={modes[id].icon} />{modes[id].label}
      </button>)}
    </div>
    <div class="model-panel" aria-live="polite">
      <div key={mode}>
        <h3>{current.title}</h3>
        <p>{current.copy}</p>
        <a class="more" href={links.models}>{tr('模型设置', '模型設定', 'Model setup')}<Icon of={ArrowUpRight} /></a>
      </div>
      {mode === 'local' ? <dl class="engines">{systems.map(id => <div key={id}>
        <dt><PlatformMark id={id} />{platforms[id].name}</dt><dd>{platforms[id].engine}</dd>
      </div>)}</dl> : mode === 'hybrid' ? <Hybrid /> : <Providers />}
    </div>
  </section>;
}

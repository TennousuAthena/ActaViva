import { useState } from 'preact/hooks';
import { Icon } from '../src/icons';
import ShieldCheck from 'reicon-preact/icons/ShieldCheck';
import { Accent } from './accent';
import { links, tr } from './site';

const speakers = [
  { name: tr('嘉慧', '嘉慧', 'Mia'), label: tr('说话人 1', '說話者 1', 'Speaker 1') },
  { name: tr('浩然', '浩然', 'Noah'), label: tr('说话人 2', '說話者 2', 'Speaker 2') },
] as const;
const turns = [
  { speaker: 0, time: '00:08', text: tr('手机版的排版已经调好了。', '手機版的排版已經調好了。', 'The mobile layout is ready.') },
  { speaker: 1, time: '00:13', text: tr('我今天把报名表单接好。', '我今天把報名表單接好。', 'I’ll connect the signup form today.') },
  { speaker: 0, time: '00:18', text: tr('好，我明天再检查一遍。', '好，我明天再檢查一遍。', 'Great, I’ll check it again tomorrow.') },
] as const;

// Illustrated syllables for the sample dialogue. No audio or voiceprints are loaded.
const waves = turns.map((_, i) => Array.from({ length: 52 }, (_, j) => {
  const t = j / 51;
  const syllables = Math.abs(Math.sin((t * (4 + i) + i * 0.3) * Math.PI));
  const texture = 0.75 + 0.25 * Math.sin(j * 7.91 + i * 1.75);
  return 3 + Math.round(Math.sin(t * Math.PI) * (10 + 39 * syllables) * texture);
}));

export function Voices() {
  const [matched, setMatched] = useState(true);
  const [current, setCurrent] = useState(0);
  return <section id="voices" class="voices content">
    <div class="voice-intro">
      <h2><Accent text={tr('分清[谁]说了什么。', '分清[誰]說了什麼。', 'Know [who] said what.')} /></h2>
      <p>{tr('记得在本机区分说话人，用编号标注发言。经本人同意录入声纹后，下次录音就能匹配姓名，随时可以更正。',
        '記得在本機區分說話者，以編號標示發言。經本人同意登錄聲紋後，下次錄音就能比對姓名，隨時可以更正。',
        'ActaViva separates speakers on your device and labels each turn by number. With consent, save a voiceprint to match a name in future recordings. You can correct any match.')}</p>
      <a class="more" href={links.privacy + tr('#录音和声纹', '#錄音與聲紋', '#recordings-and-voiceprints')}>
        <Icon of={ShieldCheck} />{tr('声纹只保存在本机', '聲紋只儲存在本機', 'Voiceprints stay on your device')}
      </a>
    </div>
    <figure class="dialogue">
      <figcaption>
        <strong>{tr('示例周会', '週會範例', 'Example')}</strong>
        <button role="switch" aria-checked={matched} onClick={() => setMatched(!matched)}>
          {tr('声纹匹配', '聲紋比對', 'Match voiceprints')}<span aria-hidden="true" />
        </button>
      </figcaption>
      <svg class="sound" viewBox="0 0 936 112" preserveAspectRatio="none" aria-hidden="true">
        {waves.map((wave, i) => <g key={i} class={current === i ? 'speaking' : ''}>
          {wave.map((h, j) => <rect key={j} x={i * 312 + j * 6 + 1} y={56 - h} width="4" height={2 * h} rx="2" />)}
        </g>)}
      </svg>
      <div class="turns" aria-live="polite">
        {turns.map(({ speaker, text, time }, i) => <button key={time} aria-pressed={current === i} onClick={() => setCurrent(i)}>
          <span class="speaker">{matched ? speakers[speaker].name : speakers[speaker].label}</span>
          <span class="time">{time}</span><span class="quote">{text}</span>
        </button>)}
      </div>
    </figure>
  </section>;
}

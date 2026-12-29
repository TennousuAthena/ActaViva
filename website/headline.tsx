import { useEffect, useRef, useState } from 'preact/hooks';
import { lang, tr } from './site';

// Name the result for each use case. Video and podcast share one template.
const examples = [
  tr('会议纪要', '會議紀錄', 'meeting notes'),
  tr('课堂笔记', '課堂筆記', 'lecture notes'),
  tr('访谈记录', '訪談紀錄', 'interview notes'),
  tr('通话摘要', '通話摘要', 'call summaries'),
  tr('灵感速记', '靈感速記', 'voice memos'),
  tr('播客笔记', '播客筆記', 'podcast notes'),
  tr('视频摘要', '影片摘要', 'video notes'),
];
const still = tr('录音整理', '錄音整理', 'audio notes');
const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');
const rotationMs = 3200;

export function Headline() {
  const heading = useRef<HTMLHeadingElement>(null);
  const [step, setStep] = useState(0);
  const [paused, setPaused] = useState(false);
  const [reduced, setReduced] = useState(reducedMotion.matches);

  useEffect(() => {
    const update = () => setReduced(reducedMotion.matches);
    reducedMotion.addEventListener('change', update);
    return () => reducedMotion.removeEventListener('change', update);
  }, []);

  useEffect(() => {
    if (paused || reduced || !heading.current) return;
    let timer: number | undefined;
    let visible = !('IntersectionObserver' in window);
    const sync = () => {
      clearInterval(timer);
      if (visible && !document.hidden) timer = window.setInterval(() => setStep(i => i + 1), rotationMs);
    };
    const observer = visible ? null : new IntersectionObserver(([entry]) => {
      visible = !!entry?.isIntersecting;
      sync();
    });
    observer?.observe(heading.current);
    document.addEventListener('visibilitychange', sync);
    sync();
    return () => {
      clearInterval(timer);
      observer?.disconnect();
      document.removeEventListener('visibilitychange', sync);
    };
  }, [paused, reduced]);

  const control = paused ? tr('继续切换场景', '繼續切換情境', 'Resume examples') : tr('暂停切换场景', '暫停切換情境', 'Pause examples');
  const current = step % examples.length;
  const previous = (step - 1) % examples.length;
  return <h1 ref={heading} aria-label={tr('开源的跨平台录音整理工具', '開源的跨平台錄音整理工具', 'Open-source, cross-platform audio notes')}>
    {tr('开源的跨平台', '開源的跨平台', 'Open-source')}{lang === 'en' && ' '}
    <span class="headline-end">
      <span class="accent scenario">
        <span class="reel" aria-hidden="true">
          {reduced ? still : examples.map((word, i) => <span key={word}
            class={i === current ? (step ? 'current entering' : 'current') : i === previous ? 'leaving' : ''}>{word}</span>)}
        </span>
        {!reduced && <button aria-label={control} title={control} onClick={() => setPaused(!paused)} />}
      </span>{tr('工具', '工具', '')}
    </span>
  </h1>;
}

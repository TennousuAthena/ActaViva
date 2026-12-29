import { useLayoutEffect, useRef } from 'preact/hooks';

// Mark one phrase in each translation so accents keep their meaning across languages.
export function Accent({ text }: { text: string }) {
  const [before, word, after] = text.split(/[\[\]]/);
  const ref = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !('IntersectionObserver' in window) || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    el.classList.add('waiting');
    const observer = new IntersectionObserver(entries => {
      if (!entries[0]?.isIntersecting) return;
      el.classList.remove('waiting');
      observer.disconnect();
    }, { threshold: 0.75 });
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  if (!word) return <>{text}</>;
  return <>{before}<em class="accent" ref={ref}>{word}</em>{after}</>;
}

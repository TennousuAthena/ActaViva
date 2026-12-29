import Apple from 'reicon-preact/icons/Apple';
import Microsoft from 'reicon-preact/icons/Microsoft';
import { Icon } from '../src/icons';
import type { Platform } from './site';

// The two operating system marks not included in Reicon.
export function PlatformMark({ id }: { id: Platform }) {
  if (id === 'mac' || id === 'windows') return <Icon of={id === 'mac' ? Apple : Microsoft} filled />;
  if (id === 'harmony') return <span class="icon harmony-mark" aria-hidden="true" />;
  return <span class="icon" aria-hidden="true"><svg width="18" height="18" viewBox="0 0 24 24" fill="currentColor">
    <path fill-rule="evenodd" d="M12 1C8 1 7.3 4 7.3 6.6c0 4.5-3.7 6-3.7 10.2C3 18.4 1 20 2.5 21.4l4.7 1.4c1.4.4 2.1-.1 2.7-1h4.5c.6 1 1.4 1.4 2.7 1l4.2-1.5c1.6-.8.6-2.1-.8-4.1.6-3.6-3.4-6.6-3.4-10.1C17.1 3 15.3 1 12 1Zm-2.2 3.9c-1 0-1.4 2.3-.5 2.7.3-1.2.4-1.4 1.1-.5.6-.4.3-2.2-.6-2.2Zm3.9-.2c-1.2 0-1.7 1.7-1 2.3.5-1 1.2-1.1 1.3.5 1.4.2 1.2-2.8-.3-2.8ZM9 8.2l2.5 1.4L14.4 8c-2.2-1-3.6-1.1-5.4.2Zm.8 1.3C9.1 12.1 6 15 7 17.2c1.4.9 2 1.7 2.5 2.5 1.2.6 4.4.5 5.4 0 .2-1.7.9-2.6 2-3.3.2-2.2-2.6-5.2-3.2-7l-2.2 1.2Z" />
  </svg></span>;
}

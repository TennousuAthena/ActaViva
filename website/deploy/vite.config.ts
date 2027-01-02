import { cloudflare } from '@cloudflare/vite-plugin';

export default { publicDir: '../dist', plugins: [cloudflare()] };

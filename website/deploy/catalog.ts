import { github, latestURL, stableRelease, stores } from '../release';
import initial from './v0.9.1.json';

export type Asset = typeof initial.assets[number];
export const sums = 'SHA256SUMS.txt';

// Never copy client headers. Cloudflare otherwise supplies the visitor's IP
// even for a new request to an origin outside Cloudflare.
export function upstreamHeaders() {
  return new Headers({
    'User-Agent': 'ActaViva-release-site', 'CF-Connecting-IP': '0.0.0.0', 'X-Forwarded-For': '0.0.0.0',
  });
}

function manifest(data: unknown) {
  const release = stableRelease(data);
  if (!release) throw new Error('Not a stable release');
  const urls = new Set(release.downloads.filter(d => d.format !== 'store').map(d => d.url));
  const { assets, body } = data as { assets: Asset[]; body?: string };
  const files: Asset[] = [];
  for (const asset of assets) {
    if (!asset || asset.state !== 'uploaded' || !Number.isSafeInteger(asset.size) || asset.size <= 0) continue;
    const { name, state, browser_download_url, size, digest } = asset;
    if (browser_download_url !== github + '/releases/download/' + release.tag + '/' + name) continue;
    if (!urls.has(browser_download_url) && name !== sums) continue;
    if (typeof digest !== 'string' || !/^sha256:[a-f0-9]{64}$/.test(digest)) throw new Error('Missing asset checksum');
    files.push({ name, state, browser_download_url, size, digest });
  }
  if (!urls.size) throw new Error('No uploaded installers');
  const links = typeof body === 'string' ? stores.map(([, re]) => body.match(re)?.[0].trim()).filter(Boolean) : [];
  return { tag_name: release.tag, draft: false, prerelease: false, body: links.join('\n'), assets: files };
}

type Manifest = ReturnType<typeof manifest>;
const seed = manifest(initial);

function publicRelease(release: Manifest) {
  const assets = release.assets.filter(a => a.name !== sums).map(({ digest, ...asset }) => asset);
  return { ...release, assets };
}

// One instance per named Durable Object. SQLite keeps the last good result,
// retry deadline and older, already advertised versions through eviction.
export class Catalog {
  private pending?: Promise<Manifest>;
  constructor(private storage: Pick<SyncKvStorage, 'get' | 'put'>, private token?: string) {}

  private get(tag: string) {
    return this.storage.get<Manifest>(tag) ?? (tag === seed.tag_name ? seed : undefined);
  }

  file(tag: string, name: string) {
    return this.get(tag)?.assets.find(a => a.name === name);
  }

  async latest() {
    const current = this.storage.get<{ tag: string; until: number }>('latest');
    const last = (current && this.get(current.tag)) ?? seed;
    if (current && current.until > Date.now()) return publicRelease(last);
    this.pending ??= this.refresh(last).finally(() => { this.pending = undefined; });
    return publicRelease(await this.pending);
  }

  private async refresh(last: Manifest) {
    let result = last;
    try {
      const headers = upstreamHeaders();
      headers.set('Accept', 'application/vnd.github+json');
      if (this.token) headers.set('Authorization', 'Bearer ' + this.token);
      const response = await fetch(latestURL, { headers, redirect: 'manual', signal: AbortSignal.timeout(2500) });
      if (response.status !== 200) {
        await response.body?.cancel();
        throw new Error('Release unavailable');
      }
      const next = manifest(await response.json());
      if (last === seed || JSON.stringify(next) !== JSON.stringify(last)) this.storage.put(next.tag_name, next);
      result = next;
    } catch { /* Keep serving the previous manifest on errors and rate limits. */ }
    this.storage.put('latest', { tag: result.tag_name, until: Date.now() + 300_000 });
    return result;
  }
}

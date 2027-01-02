import { packagesFor, releasePath, stableTag } from '../release';
import { type Asset, type Catalog, sums, upstreamHeaders } from './catalog';

function byteRange(value: string, size: number) {
  const parts = /^bytes=(\d*)-(\d*)$/i.exec(value);
  if (!parts || (!parts[1] && !parts[2])) return;
  const offset = parts[1] ? Number(parts[1]) : Math.max(0, size - Number(parts[2]));
  const end = parts[1] && parts[2] ? Math.min(size - 1, Number(parts[2])) : size - 1;
  if (offset > end) return;
  return { offset, length: end - offset + 1 };
}

async function upstream(asset: Asset, method: string) {
  const headers = upstreamHeaders();
  headers.set('Accept-Encoding', 'identity');
  const init = { method, headers, redirect: 'manual', signal: AbortSignal.timeout(120_000) } as const;
  let response = await fetch(asset.browser_download_url, init);
  if (response.status === 302 || response.status === 307) {
    await response.body?.cancel();
    const target = new URL(response.headers.get('Location') ?? '');
    if (target.protocol !== 'https:' || target.host !== 'release-assets.githubusercontent.com' || target.username || target.password) {
      throw new Error('Unexpected release host');
    }
    response = await fetch(target, init);
  }
  if (response.status !== 200 || response.headers.has('Content-Range') ||
      Number(response.headers.get('Content-Length')) !== asset.size ||
      !['identity', null].includes(response.headers.get('Content-Encoding')) ||
      (method === 'GET' && !response.body)) {
    await response.body?.cancel();
    throw new Error('Incomplete download');
  }
  return response;
}

function mediaType(name: string) {
  if (name === sums) return 'text/plain; charset=utf-8';
  if (name.endsWith('.zip')) return 'application/zip';
  if (name.endsWith('.dmg')) return 'application/x-apple-diskimage';
  if (name.endsWith('.deb')) return 'application/vnd.debian.binary-package';
  if (name.endsWith('.rpm')) return 'application/x-rpm';
  if (name.endsWith('.tar.gz')) return 'application/gzip';
  return 'application/octet-stream';
}

async function download(request: Request, bucket: R2Bucket, asset: Asset) {
  const { name, size, digest } = asset;
  const etag = '"' + digest + '"';
  const head = request.method === 'HEAD';
  const requested = request.headers.get('Range');
  const partial = !head && requested !== null && (request.headers.get('If-Range') ?? etag) === etag;
  const range = partial ? byteRange(requested, size) : undefined;
  if (partial && !range) return new Response(null, { status: 416, headers: { 'Content-Range': 'bytes */' + size } });

  const hash = digest.slice(7);
  const key = hash + '/' + name;
  try {
    // Even on a cold Range request, only put a complete, SHA-256 checked
    // object into R2. Its atomic write finishes before sending any headers.
    let object = head ? await bucket.head(key) : await bucket.get(key, { range });
    if (!object) {
      const response = await upstream(asset, request.method);
      if (!head) {
        await bucket.put(key, response.body!, { sha256: hash, onlyIf: { etagDoesNotMatch: '*' } });
        object = await bucket.get(key, { range });
      }
    }
    if (object && (object.size !== size || object.checksums.toJSON().sha256 !== hash)) throw new Error('Invalid object');
    if (!head && (!object || !('body' in object))) throw new Error('Missing object');
    const headers = new Headers({
      'Content-Type': mediaType(name), 'Content-Disposition': 'attachment; filename="' + name + '"',
      'Content-Length': String(range?.length ?? size), 'Accept-Ranges': 'bytes', ETag: etag,
      'Cache-Control': 'private, max-age=31536000, immutable, no-transform', 'X-Content-Type-Options': 'nosniff',
    });
    if (range) headers.set('Content-Range', 'bytes ' + range.offset + '-' + (range.offset + range.length - 1) + '/' + size);
    // Pass through R2's fixed-length stream, including any read error. Never
    // close a truncated download as if it succeeded or append a redirect.
    return new Response(head ? null : (object as R2ObjectBody).body, { status: range ? 206 : 200, headers });
  } catch {
    return new Response(null, { status: 302, headers: {
      Location: asset.browser_download_url, 'Cache-Control': 'no-store', 'Referrer-Policy': 'no-referrer',
    } });
  }
}

type Backend = { latest(): ReturnType<Catalog['latest']>; file(tag: string, name: string): Promise<Asset | undefined> };

export async function handle(request: Request, catalog: Backend, bucket: R2Bucket) {
  const url = new URL(request.url);
  const missing = () => new Response(null, { status: 404 });
  const match = /^\/download\/([^/]{1,64})\/([A-Za-z0-9_.-]{1,160})$/.exec(url.pathname);
  if (url.search || (!match && url.pathname !== releasePath)) return missing();
  if (request.method !== 'GET' && request.method !== 'HEAD') {
    return new Response(null, { status: 405, headers: { Allow: 'GET, HEAD' } });
  }
  if (!match) {
    const release = await catalog.latest();
    return new Response(request.method === 'HEAD' ? null : JSON.stringify(release), {
      headers: { 'Content-Type': 'application/json', 'Cache-Control': 'public, max-age=60' },
    });
  }
  const tag = match[1]!, name = match[2]!;
  if (!stableTag.test(tag) || (name !== sums && !packagesFor(tag.slice(1)).has(name.toLowerCase()))) return missing();
  const asset = await catalog.file(tag, name);
  if (!asset) return missing();
  return download(request, bucket, asset);
}

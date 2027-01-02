import { afterEach, expect, test } from 'bun:test';
import { github, latestURL, releasePath, stableRelease } from '../website/release';
import { Catalog } from '../website/deploy/catalog';
import { handle } from '../website/deploy/download';
import initial from '../website/deploy/v0.9.1.json';

const original = globalThis.fetch;
afterEach(() => { globalThis.fetch = original; });
const base = 'https://actaviva.kiwi.moe';
const contents = 'abcdefgh';
const hash = new Bun.CryptoHasher('sha256').update(contents).digest('hex');
const makeRelease = (version: string) => {
  const tag_name = 'v' + version;
  const name = 'ActaViva-' + version + '-macos-arm64.dmg';
  return { tag_name, prerelease: false, draft: false, body: 'Private notes\n[AppGallery](https://appgallery.huawei.com/app/C123)',
    assets: [{ name, state: 'uploaded', size: contents.length, digest: 'sha256:' + hash,
      browser_download_url: github + '/releases/download/' + tag_name + '/' + name }] };
};
const next = makeRelease('0.9.2');
const asset = next.assets[0]!;
const file = '/download/v0.9.2/' + asset.name;
const upstream = asset.browser_download_url;
const cdn = 'https://release-assets.githubusercontent.com/github-production-release-asset/test';
const binary = () => new Response(contents, { headers: { 'Content-Length': String(contents.length) } });

function storage() {
  const rows = new Map();
  return { get: (key: string) => rows.get(key), put: (key: string, value: unknown) => rows.set(key, value),
    expire: () => { rows.get('latest').until = 0; } };
}

function mockFetch(fn: (url: string, init: RequestInit) => Response | Promise<Response>) {
  const calls: { url: string; headers: Headers; init: RequestInit }[] = [];
  globalThis.fetch = (async (url: URL | string, init: RequestInit) => {
    calls.push({ url: String(url), headers: new Headers(init.headers), init });
    return fn(String(url), init);
  }) as typeof fetch;
  return calls;
}

test('cold start without GitHub serves the audited 12 packages, never an arbitrary tag', async () => {
  const store = storage();
  const calls = mockFetch(() => new Response('', { status: 403 }));
  const catalog = new Catalog(store);
  expect(stableRelease(await catalog.latest())?.downloads).toHaveLength(12);
  expect(await new Catalog(store).latest()).toEqual(await catalog.latest());
  expect(calls).toHaveLength(1);
  expect(calls[0]!.headers.has('Authorization')).toBeFalse();
  for (const a of initial.assets) expect(catalog.file('v0.9.1', a.name)).toEqual(a);
  expect(catalog.file('v0.9.2', asset.name)).toBeUndefined();
});

test('one refresh across concurrent requests, persistence, expiry and old tabs', async () => {
  const store = storage();
  const catalog = new Catalog(store, 'fixture');
  let result = next;
  const calls = mockFetch(() => Response.json(result));
  const group = await Promise.all(Array.from({ length: 20 }, () => catalog.latest()));
  expect(calls).toHaveLength(1);
  expect(calls[0]!.url).toBe(latestURL);
  expect(calls[0]!.headers.get('Authorization')).toBe('Bearer fixture');
  expect(calls[0]!.init.redirect).toBe('manual');
  expect(group[0]!.tag_name).toBe('v0.9.2');
  expect(group[0]!.body).toBe('[AppGallery](https://appgallery.huawei.com/app/C123)');
  expect(group[0]!.assets[0]).not.toHaveProperty('digest');
  result = makeRelease('0.9.3');
  expect((await new Catalog(store).latest()).tag_name).toBe('v0.9.2');
  store.expire();
  expect((await catalog.latest()).tag_name).toBe('v0.9.3');
  expect(calls).toHaveLength(2);
  expect(catalog.file('v0.9.2', asset.name)).toEqual(asset);
});

test('errors, bad data and prereleases do not overwrite the last success, including on restart', async () => {
  const store = storage();
  mockFetch(() => Response.json(next));
  const previous = await new Catalog(store).latest();
  for (const failure of [403, 429, 500, 503, 302, 'timeout', 'json', { ...next, draft: true },
    { ...next, prerelease: true }, { ...next, assets: [] }, { ...next, assets: [{ ...asset, digest: '' }] }]) {
    store.expire();
    const calls = mockFetch(() => {
      if (typeof failure === 'number') return new Response('', { status: failure });
      if (failure === 'timeout') throw new DOMException('Timeout', 'TimeoutError');
      if (failure === 'json') return new Response('{');
      return Response.json(failure);
    });
    expect(await new Catalog(store).latest()).toEqual(previous);
    expect(await new Catalog(store).latest()).toEqual(previous);
    expect(calls).toHaveLength(1);
    expect(new Catalog(store).file('v0.9.2', asset.name)).toEqual(asset);
  }
});

async function site() {
  const catalog = new Catalog(storage(), 'fixture');
  mockFetch(() => Response.json(next));
  await catalog.latest();
  const objects = new Map<string, string>();
  const bucket = {
    async put(key: string, stream: ReadableStream, options: { sha256: string }) {
      const data = await new Response(stream).text();
      if (new Bun.CryptoHasher('sha256').update(data).digest('hex') !== options.sha256) throw new Error('checksum');
      objects.set(key, data);
    },
    async get(key: string, { range }: { range?: { offset: number; length: number } } = {}) {
      const data = objects.get(key);
      return data && { size: data.length, checksums: { toJSON: () => ({ sha256: hash }) },
        body: new Response(range ? data.slice(range.offset, range.offset + range.length) : data).body };
    },
    async head(key: string) { return this.get(key); },
  };
  const request = (path: string, method = 'GET', range?: string) => handle(new Request(base + path, {
    method, headers: { Cookie: 'private', Authorization: 'private', 'CF-Connecting-IP': '192.0.2.1',
      'X-Forwarded-For': '192.0.2.1', ...(range ? { Range: range } : {}) },
  }), { latest: () => catalog.latest(), file: async (tag, name) => catalog.file(tag, name) }, bucket as never);
  return { request, objects, bucket };
}

test('route, method, filename, tag and exact manifest allowlist before any upstream request', async () => {
  const { request } = await site();
  const calls = mockFetch(binary);
  for (const path of ['/api/other', releasePath + '?url=x', file + '?url=x', file + '/other', file + '.txt',
    file.replace('v0', 'v00'), file.replace('v0.9.2', 'v0.9.3'), file.replace('v0.9.2', 'v0.9.2-rc.1'),
    file.replace('Acta', '%41cta'), file.replace('Acta', '%2e%2e%2fActa'), file.replace('Acta', '%252fActa'),
    file.replace('Acta', '../Acta'), file.replace('Acta', 'acta'), '/download/v9.9.9/SHA256SUMS.txt']) {
    expect((await request(path)).status).toBe(404);
  }
  for (const path of [file, releasePath]) {
    expect((await request(path, 'POST')).status).toBe(405);
    expect((await request(path, 'OPTIONS')).status).toBe(405);
  }
  expect((await request(releasePath, 'HEAD')).body).toBeNull();
  expect(stableRelease(await (await request(releasePath)).json())!.downloads).toHaveLength(2);
  expect(calls).toHaveLength(0);
});

test('HEAD, GET, checked redirect, no private headers, cached Ranges, invalid Range and interrupted reads', async () => {
  const { request, objects, bucket } = await site();
  const calls = mockFetch(url => url === upstream ? Response.redirect(cdn, 302) : binary());
  const head = await request(file, 'HEAD');
  expect(head.status).toBe(200);
  expect(head.body).toBeNull();
  expect(head.headers.get('Content-Length')).toBe('8');
  expect(objects.size).toBe(0);
  const first = await request(file, 'GET', 'bytes=2-4');
  expect(first.status).toBe(206);
  expect(first.headers.get('Content-Range')).toBe('bytes 2-4/8');
  expect(first.headers.get('Content-Length')).toBe('3');
  expect(await first.text()).toBe('cde');
  expect(objects.size).toBe(1);
  expect(calls.map(c => c.url)).toEqual([upstream, cdn, upstream, cdn]);
  for (const { headers, init } of calls) {
    expect(init.redirect).toBe('manual');
    expect(headers.has('Authorization')).toBeFalse();
    expect(headers.has('Cookie')).toBeFalse();
    expect(headers.get('CF-Connecting-IP')).toBe('0.0.0.0');
    expect(headers.get('X-Forwarded-For')).toBe('0.0.0.0');
    expect(headers.has('Range')).toBeFalse();
  }
  const full = await request(file);
  expect(full.status).toBe(200);
  expect(full.headers.get('Content-Disposition')).toContain(asset.name);
  expect(await full.text()).toBe(contents);
  expect(await (await request(file, 'GET', 'bytes=4-')).text()).toBe('efgh');
  expect(await (await request(file, 'GET', 'bytes=-2')).text()).toBe('gh');
  for (const r of ['bytes=8-', 'bytes=4-3', 'bytes=1-2,3-4', 'bytes=-0', 'invalid']) {
    const bad = await request(file, 'GET', r);
    expect(bad.status).toBe(416);
    expect(bad.headers.get('Content-Range')).toBe('bytes */8');
  }
  expect(calls).toHaveLength(4);
  const get = bucket.get;
  bucket.get = async key => ({ ...await get(key), body: new ReadableStream({ start(c) { c.error(new Error('disconnect')); } }) });
  const broken = await request(file);
  expect(broken.headers.get('Content-Length')).toBe('8');
  await expect(broken.text()).rejects.toThrow();
});

test('bad upstream responses never get cached or redirect to untrusted hosts', async () => {
  const { request, objects } = await site();
  for (const bad of [() => Response.redirect('https://release-assets.githubusercontent.com.example.org/'),
    () => Response.redirect('http://release-assets.githubusercontent.com/a'), () => Response.redirect('https://github.com/other'),
    () => Response.redirect('blob:https://release-assets.githubusercontent.com/object'),
    () => { throw new DOMException('Timeout', 'TimeoutError'); },
    ...[404, 503, 206, 416].map(status => () => new Response(contents, { status, headers: { 'Content-Length': '8' } })),
    () => new Response('html'), () => new Response('bad file', { headers: { 'Content-Length': '8' } }),
    () => new Response(contents.slice(1), { headers: { 'Content-Length': '8' } }),
    () => new Response(new ReadableStream({ start(c) { c.error(new Error('disconnect')); } }), { headers: { 'Content-Length': '8' } })]) {
    const calls = mockFetch(bad);
    const failed = await request(file);
    expect(failed.status).toBe(302);
    expect(failed.headers.get('Location')).toBe(upstream);
    expect(failed.headers.get('Cache-Control')).toBe('no-store');
    expect(calls).toHaveLength(1);
    expect(objects.size).toBe(0);
  }
  mockFetch(binary);
  expect((await request(file)).status).toBe(200);
  expect(objects.size).toBe(1);
});

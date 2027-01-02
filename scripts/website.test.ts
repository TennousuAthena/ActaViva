import { expect, test } from 'bun:test';
import { readFileSync } from 'node:fs';
import { detectTarget, github, latestStable, latestURL, preferredDownload, stableRelease } from '../website/release';
import { detectLanguage, languages, matchLanguage } from '../website/site';

const tag = 'v0.8.3';
const filenames = [
  'actaviva-0.8.3-arm64.dmg', 'actaviva-setup-0.8.3-amd64.exe', 'actaviva-setup-0.8.3-arm64.exe',
  'actaviva_0.8.3_amd64.deb', 'actaviva_0.8.3_arm64.deb', 'actaviva-0.8.3-1.x86_64.rpm',
  'actaviva-0.8.3-1.aarch64.rpm', 'actaviva-0.8.3-linux-amd64.tar.gz', 'actaviva-0.8.3-linux-arm64.tar.gz',
  'ActaViva-0.8.3-unsigned.hap',
];
function asset(name: string) {
  return { name, state: 'uploaded', size: 100, browser_download_url: github + '/releases/download/' + tag + '/' + name };
}
const data = { draft: false, prerelease: false, tag_name: tag, assets: filenames.map(asset) };
const release = stableRelease(data)!;

test('only a published, numeric release can supply downloads', () => {
  expect(release.downloads).toHaveLength(10);
  for (const change of [{ draft: true }, { prerelease: true }, { prerelease: undefined }, { draft: undefined },
    { tag_name: 'v0.8.3-rc.1' }, { tag_name: 'v0.8.3-dev' }, { tag_name: 'nightly' }, { tag_name: 'v1.2.3/../bad' }]) {
    expect(stableRelease({ ...data, ...change })).toBeNull();
  }
  expect(() => stableRelease({ ...data, assets: null })).toThrow();
  expect(stableRelease({ ...data, tag_name: 'v1.12.30', assets: [{ ...asset('actaviva-1.12.30-arm64.dmg'),
    browser_download_url: github + '/releases/download/v1.12.30/actaviva-1.12.30-arm64.dmg' }] })?.downloads).toHaveLength(1);
});

test('exclude CI, mismatched releases, unfinished uploads and unrelated files', () => {
  const dmg = data.assets[0]!;
  const invalid = [null, 'x', { ...dmg, state: 'starter' }, { ...dmg, size: 0 }, { ...dmg, size: '100' },
    { ...dmg, browser_download_url: github + '/actions/runs/12/artifacts/13' },
    { ...dmg, browser_download_url: dmg.browser_download_url.replace(tag, tag + '-rc.1') },
    { ...dmg, browser_download_url: dmg.browser_download_url.replace('github.com', 'github.com.example.org') },
    ...['../' + dmg.name, 'ActaViva-macOS.zip', 'actaviva-0.8.3-ci-arm64.dmg', 'actaviva-0.8.3-beta-arm64.dmg',
      'actaviva-0.8.2-arm64.dmg', 'actaviva-setup-0.8.3-i386.exe', 'ActaViva-0.8.3-signed.hap', 'install.sh', 'SHA256SUMS.txt',
      'update-darwin-arm64.json', 'actaviva-0.8.3-darwin-arm64.tar.gz', 'actaviva-0.8.3-windows-amd64.tar.gz'].map(asset)];
  expect(stableRelease({ ...data, assets: invalid })?.downloads).toEqual([]);
});

test('choose native architecture and distribution from browser data', async () => {
  const cases = [
    ['Macintosh; Intel Mac OS X 10_15_7', 0], ['Windows NT 10.0; Win64; x64', 1], ['Windows NT 10.0; ARM64', 2],
    ['X11; Ubuntu; Linux x86_64', 3], ['Linux aarch64; Debian', 4], ['X11; Fedora; Linux x86_64', 5],
    ['Linux aarch64; Red Hat', 6], ['X11; Linux x86_64', 7], ['Linux aarch64', 8], ['OpenHarmony; PC', 9],
  ] as const;
  for (const [userAgent, index] of cases) {
    const target = await detectTarget({ userAgent });
    expect(preferredDownload(release, target)?.url).toBe(data.assets[index]!.browser_download_url);
  }
  const hints = { userAgent: 'Windows NT 10.0; Win64; x64', userAgentData: {
    getHighEntropyValues: async () => ({ architecture: 'arm', bitness: '64' }) } };
  expect(preferredDownload(release, await detectTarget(hints))?.url).toBe(data.assets[2]!.browser_download_url);
  const blocked = await detectTarget({ ...hints, userAgentData: { getHighEntropyValues: async () => { throw Error(); } } });
  expect(preferredDownload(release, blocked)?.url).toBe(data.assets[1]!.browser_download_url);
  const withAppImage = stableRelease({
    ...data,
    assets: [...data.assets.filter(a => !a.name.endsWith('.tar.gz')), asset('actaviva-0.8.3-linux-x86_64.AppImage'), asset('actaviva-0.8.3-linux-arm64.AppImage')],
  })!;
  expect(preferredDownload(withAppImage, await detectTarget({ userAgent: 'X11; Linux x86_64' }))?.format).toBe('AppImage');
  expect(preferredDownload(withAppImage, await detectTarget({ userAgent: 'Linux aarch64' }))?.format).toBe('AppImage');

  const unifiedTag = 'v0.9.1';
  const unifiedNames = [
    'ActaViva-0.9.1-macos-arm64.dmg',
    'ActaViva-0.9.1-windows-x64.msi', 'ActaViva-0.9.1-windows-arm64.msi',
    'ActaViva-0.9.1-windows-x64-portable.zip', 'ActaViva-0.9.1-windows-arm64-portable.zip',
    'ActaViva-0.9.1-linux-x64.deb', 'ActaViva-0.9.1-linux-arm64.deb',
    'ActaViva-0.9.1-linux-x64.rpm', 'ActaViva-0.9.1-linux-arm64.rpm',
    'ActaViva-0.9.1-linux-x64.AppImage', 'ActaViva-0.9.1-linux-arm64.AppImage',
    'ActaViva-0.9.1-unsigned.hap',
  ];
  const unified = stableRelease({
    draft: false, prerelease: false, tag_name: unifiedTag,
    assets: unifiedNames.map(name => ({ name, state: 'uploaded', size: 100, browser_download_url: github + '/releases/download/' + unifiedTag + '/' + name })),
  })!;
  expect(unified.downloads).toHaveLength(12);
  expect(preferredDownload(unified, await detectTarget({ userAgent: 'Macintosh; Intel Mac OS X 10_15_7' }))?.url).toEndWith('/ActaViva-0.9.1-macos-arm64.dmg');
  expect(preferredDownload(unified, await detectTarget({ userAgent: 'Windows NT 10.0; Win64; x64' }))?.url).toEndWith('/ActaViva-0.9.1-windows-x64.msi');
  expect(preferredDownload(unified, await detectTarget({ userAgent: 'Windows NT 10.0; ARM64' }))?.url).toEndWith('/ActaViva-0.9.1-windows-arm64.msi');
  expect(preferredDownload(unified, await detectTarget({ userAgent: 'X11; Ubuntu; Linux x86_64' }))?.url).toEndWith('/ActaViva-0.9.1-linux-x64.deb');
  expect(preferredDownload(unified, await detectTarget({ userAgent: 'Linux aarch64; Fedora' }))?.url).toEndWith('/ActaViva-0.9.1-linux-arm64.rpm');
  expect(preferredDownload(unified, await detectTarget({ userAgent: 'X11; Linux x86_64' }))?.url).toEndWith('/ActaViva-0.9.1-linux-x64.AppImage');
  expect(preferredDownload(unified, await detectTarget({ userAgent: 'OpenHarmony; PC' }))?.url).toEndWith('/ActaViva-0.9.1-unsigned.hap');

  const futureHap = stableRelease({
    draft: false, prerelease: false, tag_name: 'v0.9.2',
    assets: [{ name: 'ActaViva-0.9.2-harmonyos-arm64-unsigned.hap', state: 'uploaded', size: 100,
      browser_download_url: github + '/releases/download/v0.9.2/ActaViva-0.9.2-harmonyos-arm64-unsigned.hap' }],
  })!;
  expect(preferredDownload(futureHap, await detectTarget({ userAgent: 'OpenHarmony; PC' }))?.url).toEndWith('/ActaViva-0.9.2-harmonyos-arm64-unsigned.hap');
});

test('mobile, unsupported and missing packages leave the choice to the visitor', async () => {
  for (const browser of [{ userAgent: 'Macintosh; Intel Mac OS X', maxTouchPoints: 5 }, { userAgent: 'iPhone' },
    { userAgent: 'Linux; Android 13' }, { userAgent: 'HarmonyOS Mobile' }, { userAgent: 'CrOS; Linux x86_64' },
    { userAgent: 'Linux riscv64' }, { userAgent: 'Windows NT 10.0; Win32' }, { userAgent: 'unknown' },
    { userAgent: 'Macintosh', userAgentData: { getHighEntropyValues: async () => ({ architecture: 'x86', bitness: '64' }) } }]) {
    expect(preferredDownload(release, await detectTarget(browser))).toBeUndefined();
  }
  const windowsOnly = stableRelease({ ...data, assets: [data.assets[1]] })!;
  expect(preferredDownload(windowsOnly, { platform: 'windows', arch: 'arm64' })).toBeUndefined();
  expect(preferredDownload(windowsOnly, { platform: 'mac', arch: 'arm64' })).toBeUndefined();
});

test('prefer an official store listing only from the same stable release', () => {
  for (const [platform, label, url] of [
    ['mac', 'Mac App Store', 'https://apps.apple.com/app/id1234567890'],
    ['windows', 'Microsoft Store', 'https://apps.microsoft.com/detail/9TEST'],
    ['harmony', 'AppGallery', 'https://appgallery.huawei.com/app/C123456'],
  ] as const) {
    const body = '[' + label + '](' + url + ')';
    expect(preferredDownload(stableRelease({ ...data, body })!, { platform })?.url).toBe(url);
    for (const invalid of [body.replace('.com/', '.com.example.org/'), body.replace('https:', 'http:'), body.replace(')', '?next=other)')]) {
      expect(preferredDownload(stableRelease({ ...data, body: invalid })!, { platform })).toBeUndefined();
    }
    expect(stableRelease({ ...data, body, prerelease: true })).toBeNull();
  }
});

test('use validated site downloads first, then the original GitHub links only on fallback', async () => {
  const original = globalThis.fetch;
  const path = '/api/releases/latest';
  const calls: string[] = [];
  let local = () => Response.json(data);
  let upstream = () => Response.json(data);
  try {
    globalThis.fetch = (async (url: string, init: RequestInit) => {
      calls.push(url);
      expect(init.credentials).toBe('omit');
      expect(init.referrerPolicy).toBe('no-referrer');
      return url === path ? local() : upstream();
    }) as typeof fetch;
    const proxy = await latestStable();
    expect(proxy.downloads.map(d => d.url)).toEqual(filenames.map(name => '/download/' + tag + '/' + name));
    expect(calls.splice(0)).toEqual([path]);
    for (local of [() => new Response('', { status: 503 }), () => Response.json({ ...data, prerelease: true }),
      () => Response.json({ ...data, assets: [{ ...data.assets[0], browser_download_url: 'https://example.org' }] }),
      () => { throw new DOMException('Expired', 'TimeoutError'); }]) {
      expect(await latestStable()).toEqual(release);
      expect(calls.splice(0)).toEqual([path, latestURL]);
    }
    for (const status of [404, 403, 0]) {
      upstream = () => { if (!status) throw new TypeError('offline'); return new Response('', { status }); };
      await expect(latestStable()).rejects.toThrow();
      expect(calls.splice(0)).toEqual([path, latestURL]);
    }
    const request = new AbortController();
    local = () => { request.abort(); throw new TypeError('aborted'); };
    await expect(latestStable(request.signal)).rejects.toThrow();
    expect(calls).toEqual([path]);
  } finally { globalThis.fetch = original; }
  expect(latestURL).toBe('https://api.github.com/repos/TennousuAthena/ActaViva/releases/latest');
});

test('the static site advertises the repository card before JavaScript starts', () => {
  const html = readFileSync(new URL('../website/index.html', import.meta.url), 'utf8');
  const png = readFileSync(new URL('../website/public/og.png', import.meta.url));
  const image = html.match(/property="og:image" content="([^"]+)"/)?.[1];
  expect(image).toStartWith('https://repository-images.githubusercontent.com/');
  expect(html).toContain('name="twitter:image" content="' + image + '"');
  expect(html).toContain('name="twitter:card" content="summary_large_image"');
  expect([png.readUInt32BE(16), png.readUInt32BE(20)]).toEqual([1280, 640]);
  expect(png.length).toBeLessThan(1_000_000);
});

test('auto-detect browser language with Hans/Hant script tags and honor explicit ?lang overrides', () => {
  expect(Object.keys(languages)).toEqual(['zh-Hans', 'zh-Hant', 'en']);
  for (const tag of ['zh-Hans', 'zh-Hans-CN', 'zh-Hans-HK', 'zh-Hans-SG', 'zh-CN', 'zh-SG', 'zh-MY', 'zh', 'zh_CN', 'zh-CHS', 'yue-Hans', 'yue-CN']) {
    expect(matchLanguage(tag), tag).toBe('zh-Hans');
  }
  for (const tag of ['zh-Hant', 'zh-Hant-TW', 'zh-Hant-HK', 'zh-Hant-MO', 'zh-Hant-US', 'zh-Hant-CN', 'zh-TW', 'zh-HK', 'zh-MO', 'zh_HK', 'zh_MO', 'zh-CHT', 'yue', 'yue-HK', 'yue-Hant-HK', 'zh-yue']) {
    expect(matchLanguage(tag), tag).toBe('zh-Hant');
  }
  for (const tag of ['en', 'en-US', 'en-GB', 'en_AU']) {
    expect(matchLanguage(tag), tag).toBe('en');
  }
  for (const tag of ['', '  ', 'ja-JP', 'ko-KR', 'fr-FR', null, undefined]) {
    expect(matchLanguage(tag), String(tag)).toBeUndefined();
  }

  expect(detectLanguage('', ['zh-CN', 'en-US'])).toBe('zh-Hans');
  expect(detectLanguage('', ['zh-HK', 'en-GB'])).toBe('zh-Hant');
  expect(detectLanguage('', ['zh-MO', 'pt-PT'])).toBe('zh-Hant');
  expect(detectLanguage('', ['zh-TW', 'en-US'])).toBe('zh-Hant');
  expect(detectLanguage('', ['zh-Hant-HK', 'en-US'])).toBe('zh-Hant');
  expect(detectLanguage('', ['zh-Hans-HK', 'en-US'])).toBe('zh-Hans');
  expect(detectLanguage('', ['ja-JP', 'zh-HK', 'en-US'])).toBe('zh-Hant');
  expect(detectLanguage('', ['ja-JP', 'en-US', 'zh-CN'])).toBe('en');
  expect(detectLanguage('', ['en-US', 'zh-CN'])).toBe('en');
  expect(detectLanguage('', ['ja-JP', 'fr-FR'])).toBe('en');
  expect(detectLanguage('', [])).toBe('en');

  expect(detectLanguage('?lang=zh-Hant', ['zh-CN'])).toBe('zh-Hant');
  expect(detectLanguage('?lang=zh-Hans', ['en-US'])).toBe('zh-Hans');
  expect(detectLanguage('?lang=en', ['zh-CN'])).toBe('en');
  expect(detectLanguage('?lang=zh-HK', ['zh-CN'])).toBe('zh-Hant');
  expect(detectLanguage('?lang=zh-MO', ['zh-CN'])).toBe('zh-Hant');
  expect(detectLanguage('?lang=zh-TW', ['zh-CN'])).toBe('zh-Hant');
  expect(detectLanguage('?lang=zh-CN', ['en-US'])).toBe('zh-Hans');
  expect(detectLanguage('?lang=invalid', ['zh-HK'])).toBe('zh-Hant');
});

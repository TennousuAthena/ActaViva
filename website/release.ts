import type { Platform } from './site';

const repository = 'TennousuAthena/ActaViva';
export const github = 'https://github.com/' + repository;
export const latestURL = 'https://api.github.com/repos/' + repository + '/releases/latest';

type Architecture = 'x64' | 'arm64';
type PackageType = 'DMG' | 'MSI' | 'ZIP' | 'EXE' | 'DEB' | 'RPM' | 'AppImage' | 'tar.gz' | 'HAP';
export type Target = { platform?: Platform; arch?: Architecture | 'unsupported'; linux?: 'DEB' | 'RPM' | 'AppImage' };
type Installer = { platform: Platform; format: PackageType; arch: Architecture };
export type Download = (Installer | { platform: Exclude<Platform, 'linux'>; format: 'store' }) & { url: string };
export type Release = { tag: string; downloads: Download[] };

type Browser = {
  userAgent: string;
  platform?: string;
  maxTouchPoints?: number;
  userAgentData?: {
    platform?: string;
    mobile?: boolean;
    getHighEntropyValues?(keys: string[]): Promise<{ architecture?: string; bitness?: string; wow64?: boolean }>;
  };
};

function architecture(name: string): Architecture | undefined {
  if (/(?:^|[^a-z0-9])(?:arm64|aarch64)(?:$|[^a-z0-9])/i.test(name)) return 'arm64';
  if (/(?:^|[^a-z0-9])(?:amd64|x86[_-]64|x64|win64|wow64)(?:$|[^a-z0-9])/i.test(name)) return 'x64';
}

export async function detectTarget(browser: Browser): Promise<Target> {
  const hints = browser.userAgentData;
  const ua = [hints?.platform, browser.userAgent, browser.platform].join(' ');
  // iPadOS in desktop mode reports MacIntel. Android and ChromeOS can both report Linux.
  if (/HarmonyOS|OpenHarmony|\bOHOS\b/i.test(ua)) {
    return hints?.mobile || /Android|Mobile|Tablet/i.test(ua) ? {} : { platform: 'harmony', arch: 'arm64' };
  }
  if (hints?.mobile || /iPhone|iPad|iPod|Android|Mobile|CrOS|Chrome OS/i.test(ua) ||
      (/Mac/i.test(ua) && (browser.maxTouchPoints ?? 0) > 1)) return {};
  const platform = /Windows|Win32|Win64/i.test(ua) ? 'windows' : /Macintosh|Mac OS X|MacIntel|macOS/i.test(ua) ? 'mac'
    : /Linux/i.test(ua) ? 'linux' : undefined;
  if (!platform) return {};
  // Safari and Chrome may say Intel on an Apple silicon Mac. Show the chip in the link.
  let arch: Target['arch'] = platform === 'mac' ? 'arm64' : architecture(ua);
  if (!arch && /\b(?:i[3-6]86|armv[67]l?|riscv64|ppc64le)\b/i.test(ua)) arch = 'unsupported';
  try {
    const cpu = await hints?.getHighEntropyValues?.(['architecture', 'bitness', 'wow64']);
    if (cpu?.architecture) {
      if (cpu.bitness === '32' && !cpu.wow64) arch = 'unsupported';
      else if (/^arm(64)?$/i.test(cpu.architecture)) arch = 'arm64';
      else if (/^x86(_64)?$/i.test(cpu.architecture)) arch = 'x64';
      else arch = 'unsupported';
    }
  } catch { /* A permissions policy may disallow high-entropy hints. */ }
  const linux = /Ubuntu|Debian|Linux Mint|Pop!_OS/i.test(ua) ? 'DEB'
    : /Fedora|Red Hat|RHEL|CentOS|SUSE/i.test(ua) ? 'RPM' : 'AppImage';
  return { platform, arch, ...(platform === 'linux' ? { linux } : {}) };
}

// Accept the release packagers' exact filenames. Never infer an installer from
// an extension alone, and never construct a download URL for a missing asset.
export function packagesFor(version: string) {
  const packages = new Map<string, Installer>();
  // Unified naming (0.9.1+) and legacy naming (0.8.4 and earlier).
  packages.set('actaviva-' + version + '-macos-arm64.dmg', { platform: 'mac', format: 'DMG', arch: 'arm64' });
  packages.set('actaviva-' + version + '-arm64.dmg', { platform: 'mac', format: 'DMG', arch: 'arm64' });
  const hap = { platform: 'harmony', format: 'HAP', arch: 'arm64' } as const;
  packages.set('actaviva-' + version + '-harmonyos-arm64-unsigned.hap', hap);
  packages.set('actaviva-' + version + '-unsigned.hap', hap);
  packages.set('actaviva-unsigned.hap', hap);
  for (const [arch, cpu, rpm, appimage] of [['x64', 'amd64', 'x86_64', 'x86_64'], ['arm64', 'arm64', 'aarch64', 'arm64']] as const) {
    packages.set('actaviva-' + version + '-windows-' + arch + '.msi', { platform: 'windows', format: 'MSI', arch });
    packages.set('actaviva-' + version + '-windows-' + arch + '-portable.zip', { platform: 'windows', format: 'ZIP', arch });
    packages.set('actaviva-setup-' + version + '-' + cpu + '.exe', { platform: 'windows', format: 'EXE', arch });
    packages.set('actaviva-' + version + '-linux-' + arch + '.deb', { platform: 'linux', format: 'DEB', arch });
    packages.set('actaviva-' + version + '-linux-' + arch + '.rpm', { platform: 'linux', format: 'RPM', arch });
    packages.set('actaviva-' + version + '-linux-' + arch + '.appimage', { platform: 'linux', format: 'AppImage', arch });
    packages.set('actaviva_' + version + '_' + cpu + '.deb', { platform: 'linux', format: 'DEB', arch });
    packages.set('actaviva-' + version + '-1.' + rpm + '.rpm', { platform: 'linux', format: 'RPM', arch });
    packages.set('actaviva-' + version + '-linux-' + appimage + '.appimage', { platform: 'linux', format: 'AppImage', arch });
    packages.set('actaviva-' + version + '-linux-' + cpu + '.tar.gz', { platform: 'linux', format: 'tar.gz', arch });
  }
  return packages;
}

// Optional standalone Markdown links in the published release notes, never arbitrary redirects.
export const stores: [Exclude<Platform, 'linux'>, RegExp][] = [
  ['harmony', /^\[AppGallery\]\((https:\/\/appgallery\.huawei\.com\/app\/C\d+)\)\s*$/m],
  ['mac', /^\[Mac App Store\]\((https:\/\/apps\.apple\.com\/(?:[a-z]{2}\/)?app\/(?:[a-z0-9-]+\/)?id\d+)\)\s*$/im],
  ['windows', /^\[Microsoft Store\]\((https:\/\/apps\.microsoft\.com\/detail\/[a-z0-9]+)\)\s*$/im],
];

export const stableTag = /^v(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}$/;

export function stableRelease(data: unknown): Release | null {
  if (!data || typeof data !== 'object') throw new Error('Invalid GitHub response');
  const { tag_name: tag, draft, prerelease, assets, body } = data as Record<string, unknown>;
  if (draft !== false || prerelease !== false || typeof tag !== 'string' || !stableTag.test(tag)) return null;
  if (!Array.isArray(assets)) throw new Error('Invalid release assets');
  const downloads: Download[] = [];
  if (typeof body === 'string') for (const [platform, pattern] of stores) {
    const url = body.match(pattern)?.[1];
    if (url) downloads.push({ platform, format: 'store', url });
  }
  const packages = packagesFor(tag.slice(1));
  for (const asset of assets) {
    if (!asset || typeof asset !== 'object') continue;
    const { name, state, size, browser_download_url: url } = asset;
    if (state !== 'uploaded' || !Number.isSafeInteger(size) || size <= 0 || typeof name !== 'string') continue;
    const file = packages.get(name.toLowerCase());
    if (!file || url !== github + '/releases/download/' + tag + '/' + name) continue;
    downloads.push({ ...file, url });
    packages.delete(name.toLowerCase());
  }
  return { tag, downloads };
}

export const releasePath = '/api/releases/latest';

async function readRelease(url: string, signal?: AbortSignal) {
  const response = await fetch(url, {
    signal, credentials: 'omit', referrerPolicy: 'no-referrer', redirect: 'error',
    headers: { Accept: 'application/vnd.github+json' },
  });
  if (!response.ok) throw new Error('Release lookup ' + response.status);
  const release = stableRelease(await response.json());
  if (!release?.downloads.length) throw new Error('No stable downloads');
  return release;
}

export async function latestStable(signal?: AbortSignal) {
  // Leave half the picker's eight-second deadline for a direct GitHub lookup.
  const request = new AbortController();
  const cancel = () => request.abort();
  signal?.throwIfAborted();
  signal?.addEventListener('abort', cancel, { once: true });
  const timeout = setTimeout(cancel, 4000);
  try {
    const release = await readRelease(releasePath, request.signal);
    for (const file of release.downloads) {
      if (file.format !== 'store') file.url = file.url.replace(github + '/releases/download/', '/download/');
    }
    return release;
  } catch {
    signal?.throwIfAborted();
    return readRelease(latestURL, signal);
  } finally {
    clearTimeout(timeout);
    signal?.removeEventListener('abort', cancel);
  }
}

export function preferredDownload(release: Release, target: Target): Download | undefined {
  const choices = release.downloads.filter(item => item.platform === target.platform);
  const store = choices.find(item => item.format === 'store');
  if (store) return store;
  if (!target.arch || target.arch === 'unsupported') return;
  const matching = choices.filter(item => item.format !== 'store' && item.arch === target.arch);
  if (target.platform === 'windows') {
    return matching.find(item => item.format === 'MSI')
      ?? matching.find(item => item.format === 'EXE')
      ?? matching.find(item => item.format === 'ZIP');
  }
  if (target.platform === 'linux') {
    return matching.find(item => item.format === target.linux)
      ?? matching.find(item => item.format === 'AppImage')
      ?? matching.find(item => item.format === 'tar.gz');
  }
  return matching[0];
}

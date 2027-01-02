import { DurableObject } from 'cloudflare:workers';
import { Catalog } from './catalog';
import { handle } from './download';

interface Env { INSTALLERS: R2Bucket; GITHUB_TOKEN?: string }

declare global {
  namespace Cloudflare {
    interface GlobalProps {
      mainModule: typeof import('./worker');
      durableNamespaces: 'ReleaseCatalog';
    }
  }
}

export class ReleaseCatalog extends DurableObject<Env> {
  private catalog = new Catalog(this.ctx.storage.kv, this.env.GITHUB_TOKEN);
  async latest() { return this.catalog.latest(); }
  async file(tag: string, name: string) { return this.catalog.file(tag, name); }
}

export default {
  async fetch(request, env, ctx) {
    return handle(request, ctx.exports.ReleaseCatalog.getByName('stable'), env.INSTALLERS);
  },
} satisfies ExportedHandler<Env>;

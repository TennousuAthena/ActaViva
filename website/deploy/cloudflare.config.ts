export default {
  worker: {
    name: 'actaviva',
    compatibilityDate: '2026-12-01',
    domains: ['actaviva.kiwi.moe'],
    workersDev: false,
    entrypoint: './worker.ts',
    assets: { runWorkerFirst: ['/api/*', '/download/*'] },
    exports: { ReleaseCatalog: { type: 'durable-object', storage: 'sqlite' } },
    env: { INSTALLERS: { type: 'r2', name: 'actaviva-installers' } },
  },
};

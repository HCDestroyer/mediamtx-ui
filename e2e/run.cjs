// Runs e2e tests one after the other and prints one line per test.
//   node e2e/run.cjs                 the demo-mode tests (need `npm run preview`, NODO_URL defaults to :4173)
//   node e2e/run.cjs e2e/iptv.e2e.cjs ...   the ones named, with the environment they need (see e2e/README.md)
const { spawnSync } = require('child_process');
const path = require('path');

const DEMO = ['dashboard', 'auth', 'services', 'write', 'connections', 'play', 'preview', 'binaries', 'config', 'system',
  'astra', 'audit', 'nodeconfig', 'restream', 'satellite', 'slate', 'softcam', 'switching', 'users'].map((n) => `e2e/${n}.e2e.cjs`);

const files = process.argv.slice(2).length ? process.argv.slice(2) : DEMO;
let failed = 0;
for (const file of files) {
  const started = Date.now();
  const r = spawnSync(process.execPath, [file], { encoding: 'utf8', env: process.env, timeout: 15 * 60 * 1000 });
  const out = `${r.stdout || ''}${r.stderr || ''}`;
  const pass = (out.match(/^PASS /gm) || []).length;
  const fail = out.split('\n').filter((l) => l.startsWith('FAIL ') || l.startsWith('E2E ERROR'));
  const ok = r.status === 0 && fail.length === 0;
  if (!ok) failed++;
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${path.basename(file).padEnd(28)} ${String(pass).padStart(3)} checks  ${Math.round((Date.now() - started) / 1000)} s`);
  for (const line of fail.slice(0, 5)) console.log(`       ${line}`);
}
process.exit(failed ? 1 : 0);

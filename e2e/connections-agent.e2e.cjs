// Connections screen against a real agent whose MediaMTX is not running: the page must not hang on "connecting",
// must say MediaMTX is missing, and must show the "no connections" message only because BOTH sources are empty.
// NODO_AGENT_BIN=/path/to/nodo-agent node e2e/connections-agent.e2e.cjs
const { chromium } = require('playwright');
const { spawn } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');
const BIN = process.env.NODO_AGENT_BIN || '/tmp/nodo-agent';
const PORT = process.env.NODO_PORT || '9981';
const URL = `http://127.0.0.1:${PORT}/`;
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), 'nodo-conn-'));
  const agent = spawn(BIN, ['-listen', `127.0.0.1:${PORT}`, '-data', data], { stdio: 'ignore' });
  const stop = () => agent.kill();
  try {
    let token = '';
    for (let i = 0; i < 50 && !token; i++) {
      await new Promise((r) => setTimeout(r, 200));
      try { token = fs.readFileSync(path.join(data, 'token'), 'utf8').trim(); } catch { /* not there yet */ }
    }
    for (let i = 0; i < 50; i++) {
      if (await fetch(URL).then((r) => r.ok, () => false)) break;
      await new Promise((r) => setTimeout(r, 200));
    }
    const browser = await chromium.launch();
    const page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
    const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
    await page.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
    await page.goto(URL);
    await page.waitForSelector('text=Falta crear el primer usuario', { timeout: 10000 });
    await page.evaluate(async ([tk]) => fetch('/api/v1/auth/setup', { method: 'POST', headers: { Authorization: 'Bearer ' + tk, 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'admin', password: 'correct horse battery' }) }), [token]);
    await page.goto(URL);
    await page.waitForSelector('text=Entrar a Nodo');
    await page.getByLabel('Contraseña').fill('correct horse battery');
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await page.waitForSelector('text=/Conectado a Este equipo/');
    await page.goto(URL + '#/connections');
    // With the IPTV module the screen also lists the subscribers watching, so it only says MediaMTX is missing when
    // there is neither source.
    const info = await (await fetch(URL + 'api/v1/info', { headers: { Authorization: 'Bearer ' + token } })).json();
    await page.getByTestId('empty-none').waitFor({ timeout: 10000 });
    if ((info.modules || []).includes('iptv')) {
      check('an agent without MediaMTX but with IPTV does not hang and shows no MediaMTX notice', (await page.getByTestId('no-mediamtx').count()) === 0);
    } else {
      check('an agent without MediaMTX does not hang: it says MediaMTX is not connected', /MediaMTX no está conectado/.test(await page.getByTestId('no-mediamtx').innerText()));
    }
    check('both sources empty: the empty message appears', /No hay conexiones/.test(await page.getByTestId('empty-none').innerText()));
    check('no spinner left', (await page.getByRole('status', { name: 'Conectando…' }).count()) === 0);
    await page.getByPlaceholder('Buscar por canal, dirección o usuario').fill('zzz');
    await page.waitForTimeout(300);
    check('filtering an empty list keeps the empty message (nothing to hide)', (await page.getByTestId('empty-none').count()) === 1);
    check('no page errors', errors.length === 0, errors.join('|'));
    console.log(log.join('\n'));
    await browser.close();
    stop();
    process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
  } catch (e) {
    console.log(log.join('\n'));
    console.error('E2E ERROR', String(e.message).split('\n').slice(0, 6).join('\n'));
    stop();
    process.exit(1);
  }
})();

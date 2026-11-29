// "Connect this machine": panel served by a real agent binary, reaching a (mock) MediaMTX through the agent's gateway.
//   scripts/mock-mediamtx.mjs --user panel --pass secret      (the upstream; the panel never learns these)
//   NODO_MEDIAMTX_API_USER=panel NODO_MEDIAMTX_API_PASS=secret NODO_TOKEN=tok nodo-agent -listen 127.0.0.1:9980 -data DIR
//   nodo-agent passwd -data DIR admin     (NODO_PASSWORD=...)
//   NODO_URL=http://127.0.0.1:9980/ NODO_ADMIN_PASSWORD=... node e2e/connect.e2e.cjs
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9980/';
const PASSWORD = process.env.NODO_ADMIN_PASSWORD || 'correct horse battery';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));

  await page.goto(URL);
  const connect = page.getByRole('button', { name: 'Conectar este equipo' });
  await connect.waitFor();
  check('the panel notices the agent that served it', true);
  await connect.click();
  const dialog = page.getByRole('dialog');
  check('its address is prefilled', (await dialog.getByLabel('Dirección del agente').inputValue()).startsWith('http://127.0.0.1:9980'));

  await dialog.getByLabel('Contraseña').fill('wrong password');
  await dialog.getByRole('button', { name: 'Conectar' }).click();
  await page.waitForSelector('text=Usuario o contraseña incorrectos.');
  check('a wrong password is explained', true);

  await dialog.getByLabel('Contraseña').fill(PASSWORD);
  await dialog.getByRole('button', { name: 'Conectar' }).click();
  await page.waitForSelector('text=/Conectado a/');
  check('connected with the agent account only', true);
  await page.waitForSelector('text=/LAN · \\d+ ms/', { timeout: 15000 });
  check('MediaMTX answers through the gateway (its own credentials never reached the panel)', true);

  await page.goto(URL + '#/servers');
  await page.getByText('A través del agente').waitFor();
  check('the server card says it goes through the agent', true);
  check('the connect card is gone once connected', (await page.getByTestId('local-agent').count()) === 0);

  // the stored server survives a reload and keeps working
  await page.reload();
  await page.waitForSelector('text=/LAN · \\d+ ms/', { timeout: 15000 });
  check('works again after a reload', true);

  check('no page errors', errors.length === 0, errors.join('|'));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch((e) => { console.log(log.join('\n')); console.error('E2E ERROR', e.message.split('\n').slice(0, 6).join('\n')); process.exit(1); });

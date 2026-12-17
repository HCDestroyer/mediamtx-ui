// Multicast plan and gateway pages against a real TV or Full agent with the panel embedded.
// NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 NODO_GW_PORT=9986 node e2e/multicast.e2e.cjs
// The agent needs a few services first (any input; they need not run).
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9984/';
const TOKEN = process.env.NODO_AGENT_TOKEN || 'tok123';
const GW = process.env.NODO_GW_PORT || '9986';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const api = async (path) => (await fetch(URL.replace(/\/$/, '') + path, { headers: { Authorization: 'Bearer ' + TOKEN } })).json();

(async () => {
  const browser = await chromium.launch();
  const page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  await page.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  await page.goto(URL);
  await page.evaluate(async ([tk]) => { const r = await fetch('/api/v1/auth/setup', { method: 'POST', headers: { Authorization: 'Bearer ' + tk, 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'admin', password: 'correct horse battery' }) }); await r.text(); }, [TOKEN]);
  await page.goto(URL);
  await page.waitForSelector('text=Entrar a Nodo', { timeout: 10000 });
  await page.getByLabel('Contraseña').fill('correct horse battery');
  await page.getByRole('button', { name: 'Entrar', exact: true }).click();
  await page.waitForSelector('text=/Conectado a Este equipo/');

  await page.locator('a[href="#/multicast"]').first().click();
  await page.waitForSelector('h1:has-text("Multicast")');
  await page.getByTestId('mc-channels').waitFor();
  const rows = await page.getByTestId('mc-channels').innerText();
  check('every channel gets a group in the default range', /239\.10\.0\.1:1234/.test(rows) && /239\.10\.0\.4:1234/.test(rows));
  check('nothing is on at first', /0 de 4 canales en multicast/.test(await page.getByTestId('mc-summary').innerText()));

  // Turn one channel on: the service gets a normal udp:// output.
  await page.getByRole('switch', { name: 'Salida multicast: Noticias 24' }).click({ force: true });
  await page.waitForFunction(() => /1 de 4/.test(document.querySelector('[data-testid="mc-summary"]')?.textContent || ''));
  const svc = await api('/api/v1/services/noticias');
  check('the switch adds the output to the service', svc.service.outputs.some((o) => o.url === 'udp://239.10.0.2:1234#ttl=4'), JSON.stringify(svc.service.outputs));

  // Move it to a group by hand.
  await page.getByRole('button', { name: 'Cambiar grupo: Noticias 24' }).click();
  await page.getByTestId('mc-group-ip').fill('239.10.0.200');
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.waitForFunction(() => /239\.10\.0\.200:1234/.test(document.querySelector('[data-testid="mc-noticias"]')?.textContent || ''));
  const moved = await api('/api/v1/services/noticias');
  check('a manual group moves the output', moved.service.outputs.length === 1 && moved.service.outputs[0].url === 'udp://239.10.0.200:1234#ttl=4');
  check('a manual group is marked', /a mano/.test(await page.getByTestId('mc-noticias').innerText()));

  // A group taken by another channel is refused.
  await page.getByRole('button', { name: 'Cambiar grupo: Deportes FHD' }).click();
  await page.getByTestId('mc-group-ip').fill('239.10.0.200');
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=/is the group of noticias/');
  check('a taken group is refused with the reason', true);
  await page.keyboard.press('Escape');

  // Plan settings: interface, TTL and DSCP rewrite the outputs that are on.
  await page.getByRole('tab', { name: 'Plan' }).click();
  await page.getByTestId('mc-iface').fill('nodo-no-existe');
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await page.waitForSelector('text=/nodo-no-existe does not exist on this host/');
  check('an interface the host lacks is refused', true);
  await page.getByTestId('mc-iface').fill('127.0.0.1');
  await page.getByLabel('DSCP').fill('34');
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await page.waitForFunction(async () => true);
  let rewritten;
  for (let i = 0; i < 20; i++) {
    rewritten = await api('/api/v1/services/noticias');
    if (rewritten.service.outputs[0].url.includes('dscp')) break;
    await page.waitForTimeout(200);
  }
  check('settings rewrite the outputs that are on', rewritten.service.outputs[0].url === 'udp://127.0.0.1@239.10.0.200:1234#ttl=4&dscp=34', rewritten.service.outputs[0].url);
  await page.getByTestId('mc-iface').fill('');
  await page.getByLabel('DSCP').fill('');
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await page.waitForTimeout(500);

  // Everything on, then the exports.
  await page.getByRole('tab', { name: 'Canales' }).click();
  await page.getByRole('button', { name: 'Encender todos' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Encender todos' }).click();
  await page.waitForFunction(() => /4 de 4/.test(document.querySelector('[data-testid="mc-summary"]')?.textContent || ''));
  check('all channels on', true);
  const csv = await page.evaluate(async () => { const r = await fetch('/api/v1/multicast/export.csv', { credentials: 'include' }); return r.status; });
  check('the export needs a session', csv === 401);
  const csvText = await (await fetch(URL + 'api/v1/multicast/export.csv', { headers: { Authorization: 'Bearer ' + TOKEN } })).text();
  check('the CSV lists number, service id and group', /^3,Noticias 24,noticias,\d+,239\.10\.0\.200,1234,udp,true,udp:\/\/@239\.10\.0\.200:1234$/m.test(csvText), csvText.split('\n')[1]);

  // Gateway.
  await page.getByRole('tab', { name: 'Pasarela' }).click();
  await page.getByTestId('gw-listen').fill(`127.0.0.1:${GW}`);
  await page.getByTestId('gw-allow').fill('127.0.0.1');
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await page.waitForSelector(`text=Escuchando · 127.0.0.1:${GW}`);
  check('the gateway listens from the panel', true);
  const foreign = await fetch(`http://127.0.0.1:${GW}/udp/239.99.0.1:1234`);
  check('the gateway refuses groups outside the plan', foreign.status === 404);
  const pl = await (await fetch(`http://127.0.0.1:${GW}/playlist.m3u`)).text();
  check('the gateway playlist lists the plan', pl.includes('/udp/239.10.0.200:1234'));
  await page.getByRole('button', { name: 'Generar token' }).click();
  check('a gateway token is shown once', (await page.getByTestId('gw-token').innerText()).length >= 30);

  // LCN: the plan gives every channel that is on its number in a NIT.
  await page.getByRole('tab', { name: 'Plan' }).click();
  await page.getByRole('switch', { name: /Número de canal en el TS/ }).click({ force: true });
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await page.waitForTimeout(800);
  const lcnSvc = await api('/api/v1/services/noticias');
  check('the plan writes the LCN into the profile', lcnSvc.service.profile.lcn === 3, String(lcnSvc.service.profile.lcn));
  await page.getByRole('tab', { name: 'Canales' }).click();
  check('the channels show their LCN', (await page.getByTestId('mc-lcn-noticias').innerText()).trim() === '3');

  // Network check: send the test group and listen to it on this same machine.
  await page.getByRole('tab', { name: 'Chequeo de red' }).click();
  check('the test group is suggested at the end of the range', (await page.getByTestId('chk-test-group').inputValue()) === '239.10.0.254:1234');
  await page.getByRole('button', { name: 'Emitir', exact: true }).click();
  await page.getByTestId('chk-sending').waitFor();
  check('the test group is being sent', /239\.10\.0\.254:1234 a 2000 kbit\/s/.test(await page.getByTestId('chk-sending').innerText()));
  await page.getByRole('button', { name: 'Escuchar este grupo aquí' }).click();
  await page.getByTestId('chk-result').waitFor({ timeout: 20000 });
  const result = await page.getByTestId('chk-result').innerText();
  // The agent joins multicast groups only on Linux (its platform); elsewhere the card must still come back.
  if (process.platform === 'linux') {
    check('the check reports the test group', /Llega bien/.test(result) && /Prueba de Nodo: \d+ recibidos, 0 perdidos/.test(result) && /Nodo - prueba de red/.test(result), result.replace(/\n/g, ' | '));
  } else {
    check('the check answers (reception is checked on Linux only)', /Llega|No llegó nada/.test(result));
  }
  await page.getByRole('button', { name: 'Detener' }).click();
  await page.getByRole('button', { name: 'Emitir', exact: true }).waitFor();
  check('the test group stops', true);
  await page.getByTestId('chk-group').fill('239.10.0.254:1234');
  await page.getByRole('button', { name: 'Escuchar', exact: true }).click();
  await page.waitForSelector('text=/No llegó nada/', { timeout: 20000 });
  check('silence is reported', true);

  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

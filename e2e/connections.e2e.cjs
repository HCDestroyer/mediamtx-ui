// Connections screen against the demo server: list, filter, kick.
const { chromium } = require('playwright');
const { section } = require('./lib.cjs');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
const SHOTS = process.env.NODO_SHOTS || '/tmp';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 1000 } });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));

  await page.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });
  await page.getByRole('link', { name: 'Conexiones' }).first().click();
  await page.getByTestId('conn-rtmp:f6').waitFor();
  const rows = () => page.locator('[data-testid^="conn-"]').count();
  check('lists every protocol of the live channels', (await rows()) === 9, String(await rows()));
  check('publisher is told apart from readers', /Publica/.test(await page.getByTestId('conn-rtmp:f6').innerText()) && /Mira/.test(await page.getByTestId('conn-hls:g7').innerText()));
  const srt = await page.getByTestId('conn-srt:h8').innerText();
  check('SRT shows RTT and loss', /RTT \d+ ms · pérdida [\d.]+ %/.test(srt), srt.replace(/\n/g, ' '));
  check('RTSP shows its transport', /\b(tcp|udp)\b/.test(await page.getByTestId('conn-rtsp:b2').innerText()));
  await page.screenshot({ path: `${SHOTS}/connections.png` });

  // the agent's own channels live in the same list: SRT peers and Play viewers, same search and filters
  const nodoRow = page.locator('[data-testid^="svc-conn-"]').first();
  await nodoRow.waitFor({ timeout: 8000 });
  const text = await nodoRow.innerText();
  check('channel connections are in the unified list (SRT peer)', /SRT salida/.test(text) && /198\.51\.100\.8:52311/.test(text), text.replace(/\n/g, ' ').slice(0, 200));
  check('no separate channels card any more', (await page.getByTestId('service-connections').count()) === 0);
  check('one search box only', (await page.getByRole('searchbox').count()) === 1);
  check('rows are grouped by channel from the start (more than 8)', (await page.getByTestId('group-canal65').count()) === 1 && (await page.getByTestId('group-Deportes HD').count()) === 1);
  // the origin select tells where the rows come from, with counts
  await page.getByRole('button', { name: 'Origen' }).click();
  const origins = (await page.getByRole('option').allInnerTexts()).join('|');
  check('summary tells the origin of the rows', /Rutas MediaMTX \(9\)/.test(origins) && /Canales de Nodo \(1\)/.test(origins), origins);
  await page.keyboard.press('Escape');
  await page.getByRole('option').first().waitFor({ state: 'detached' });
  check('no stream id is shown', !/streamid/i.test(await page.locator('main').innerText()));
  // refused attempts: their own tab, with a count
  await section(page, /Intentos rechazados/);
  const rej = await page.getByTestId('rejected').innerText();
  check('refused attempts show address and reason', /192\.0\.2\.55/.test(rej) && /contraseña incorrecta/.test(rej) && /4 intento/.test(rej));
  check('refused attempts never show a stream id', !/streamid/i.test(rej.replace(/streamid incorrecto/g, '')));
  await section(page, /^Conexiones/);
  await page.getByTestId('conn-rtmp:f6').waitFor();
  // channel search finds Nodo rows too
  await page.getByPlaceholder('Buscar por canal, dirección o usuario').fill('203.0.113.77');
  await page.waitForSelector('text=Ninguna conexión coincide');
  check('no-match message when the filters hide everything (not the empty message)', (await page.getByTestId('empty-none').count()) === 0 && (await page.getByTestId('empty-no-match').count()) === 1);
  await page.getByPlaceholder('Buscar por canal, dirección o usuario').fill('198.51.100.8');
  await page.waitForFunction(() => document.querySelectorAll('[data-testid^="svc-conn-"]').length === 1 && document.querySelectorAll('[data-testid^="conn-"]').length === 0);
  check('search by address finds the Nodo row', true);
  await page.getByPlaceholder('Buscar por canal, dirección o usuario').fill('');

  // rates appear after the second poll
  await page.waitForFunction(() => /\d+,\d/.test(document.querySelector('[data-testid="conn-hls:g7"]')?.textContent || ''), null, { timeout: 8000 });
  check('rates appear after the second poll', true);

  // filter by protocol (the protocol buttons with their counts) and search
  const protos = page.getByRole('group', { name: 'Filtrar por protocolo' });
  await protos.getByRole('button', { name: /^SRT \d+$/ }).click();
  await page.waitForFunction(() => document.querySelectorAll('[data-testid^="conn-"]').length === 1);
  check('protocol filter', (await rows()) === 1);
  await protos.getByRole('button', { name: /^Todos \d+$/ }).click();
  await page.getByPlaceholder('Buscar por canal, dirección o usuario').fill('canal65');
  await page.waitForFunction(() => document.querySelectorAll('[data-testid^="conn-"]').length === 3);
  check('search by channel', (await rows()) === 3);
  await page.getByPlaceholder('Buscar por canal, dirección o usuario').fill('zzz');
  await page.waitForSelector('text=Ninguna conexión coincide');
  await page.getByPlaceholder('Buscar por canal, dirección o usuario').fill('');
  await page.waitForFunction(() => document.querySelectorAll('[data-testid^="conn-"]').length === 9);

  // kick a reader: confirmation, then it is gone
  await page.getByTestId('conn-rtsp:d4').getByRole('button', { name: 'Expulsar' }).click();
  const dlg = page.getByRole('alertdialog', { name: 'Expulsar conexión' });
  check('confirmation names the protocol and client', /RTSP/.test(await dlg.innerText()) && /192\.168\.1\./.test(await dlg.innerText()));
  check('no publisher warning for a reader', !/se caerá/.test(await dlg.innerText()));
  await dlg.getByRole('button', { name: 'Cancelar' }).click();
  check('cancel keeps the connection', (await rows()) === 9);
  await page.getByTestId('conn-rtsp:d4').getByRole('button', { name: 'Expulsar' }).click();
  await dlg.getByRole('button', { name: 'Expulsar', exact: true }).click();
  await page.waitForSelector('text=Conexión expulsada');
  await page.getByTestId('conn-rtsp:d4').waitFor({ state: 'detached' });
  check('kicked reader disappears', (await rows()) === 8);

  // kick the publisher of a dynamic channel: warns, and the channel goes away
  await page.getByTestId('conn-rtmp:f6').getByRole('button', { name: 'Expulsar' }).click();
  check('publisher kick warns that the channel will drop', /canal65: el canal se caerá/.test(await dlg.innerText()));
  await dlg.getByRole('button', { name: 'Expulsar', exact: true }).click();
  await page.waitForSelector('text=Conexión expulsada');
  await page.waitForFunction(() => !document.querySelector('[data-testid="conn-rtmp:f6"]') && !document.querySelector('[data-testid="conn-hls:g7"]'), null, { timeout: 8000 });
  check('channel without publisher loses its readers from the list', true);

  // sorting, grouping and filters (state: 6 MediaMTX rows + 1 Nodo row left after the kicks)
  await page.getByRole('button', { name: /Ordenar por Tiempo/ }).click();
  check('sorting a column sets aria-sort', (await page.getByRole('columnheader', { name: /Tiempo/ }).getAttribute('aria-sort')) === 'ascending');
  await page.getByRole('button', { name: /Ordenar por Tiempo/ }).click();
  check('second click sorts descending', (await page.getByRole('columnheader', { name: /Tiempo/ }).getAttribute('aria-sort')) === 'descending');
  await page.getByRole('button', { name: /Ordenar por Tiempo/ }).click();
  check('third click clears the sort', (await page.getByRole('columnheader', { name: /Tiempo/ }).getAttribute('aria-sort')) === 'none');
  await page.getByRole('button', { name: 'Mostrar u ocultar las conexiones de canal63', exact: true }).click();
  check('a group collapses', (await page.locator('[data-testid="group-canal63"] [data-testid^="conn-"]').count()) === 0);
  await page.getByRole('button', { name: 'Mostrar u ocultar las conexiones de canal63', exact: true }).click();
  check('and expands again', (await page.locator('[data-testid="group-canal63"] [data-testid^="conn-"]').count()) > 0);
  await page.getByText('Agrupar por canal', { exact: true }).click();
  check('grouping can be turned off (flat list shows the channel column)', (await page.locator('[data-testid^="group-"]').count()) === 0 && (await page.getByRole('columnheader', { name: 'Canal' }).count()) === 1);
  check('the grouping choice is remembered', (await page.evaluate(() => localStorage.getItem('nodo:connections-group'))) === '0');
  await page.getByText('Agrupar por canal', { exact: true }).click();
  await page.getByRole('radiogroup', { name: 'Mostrar' }).getByRole('radio', { name: /^Publican/ }).click(); // quick views are a single-choice toggle group
  await page.waitForFunction(() => [...document.querySelectorAll('[data-testid^="conn-"]')].every((e) => /Publica/.test(e.textContent || '')));
  check('role filter keeps only publishers', (await rows()) >= 1);
  await page.getByRole('radiogroup', { name: 'Mostrar' }).getByRole('radio', { name: /^Todas/ }).click(); // quick views are a single-choice toggle group
  await page.getByRole('button', { name: 'Origen' }).click();
  await page.getByRole('option', { name: 'Canales de Nodo' }).click();
  await page.waitForFunction(() => document.querySelectorAll('[data-testid^="conn-"]').length === 0 && document.querySelectorAll('[data-testid^="svc-conn-"]').length === 1);
  check('origin filter shows only the agent channels', true);
  await page.getByRole('button', { name: 'Origen' }).click();
  await page.getByRole('option', { name: 'Todos los orígenes' }).click();

  // copy the client address
  await ctx.grantPermissions(['clipboard-read', 'clipboard-write']).catch(() => {});
  await page.locator('[data-testid^="conn-"]').first().getByRole('button', { name: 'Copiar dirección' }).click();
  await page.waitForSelector('text=/Dirección copiada|No se pudo copiar/');
  check('copy gives feedback', true);

  // MediaMTX empty while the channels still have connections: NO empty-state message
  for (let i = 0; i < 20 && (await rows()) > 0; i++) {
    const row = page.locator('[data-testid^="conn-"]').first();
    const id = await row.getAttribute('data-testid');
    await row.getByRole('button', { name: 'Expulsar' }).click();
    await dlg.getByRole('button', { name: 'Expulsar', exact: true }).click();
    await page.waitForFunction((x) => !document.querySelector(`[data-testid="${x}"]`), id, { timeout: 8000 });
  }
  await page.waitForFunction(() => document.querySelectorAll('[data-testid^="conn-"]').length === 0, null, { timeout: 8000 });
  check('MediaMTX empty, channels not: no empty message', (await page.getByTestId('empty-none').count()) === 0 && (await page.getByTestId('empty-no-match').count()) === 0);
  check('the channel connection is still listed', (await page.locator('[data-testid^="svc-conn-"]').count()) === 1);
  // (both sources empty is checked against a real agent without MediaMTX in connections-agent.e2e.cjs)

  // mobile: stacked cards, no horizontal scroll (fresh demo data: the simulator lives in the page, a reload starts it over)
  await page.evaluate(() => { location.hash = '#/connections'; });
  await page.reload();
  await page.getByTestId('conn-rtsp:b2').waitFor();
  await page.setViewportSize({ width: 390, height: 800 });
  await page.waitForTimeout(300);
  check('mobile: no horizontal scroll', await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  check('mobile: kick still reachable', await page.getByTestId('conn-rtsp:b2').getByRole('button', { name: 'Expulsar' }).isVisible());
  check('mobile: addresses are not truncated', await page.getByTestId('conn-rtsp:b2').evaluate((el) => !el.querySelector('.truncate')));
  await page.screenshot({ path: `${SHOTS}/connections-mobile.png` });

  check('no page errors', errors.length === 0, errors.join('|'));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch((e) => { console.log(log.join('\n')); console.error('E2E ERROR', e.message.split('\n').slice(0, 6).join('\n')); process.exit(1); });

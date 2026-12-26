const { chromium } = require('playwright');
const { section } = require('./lib.cjs');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
(async () => {
  const browser = await chromium.launch();
  const log = []; const check = (n, ok, x='') => log.push(`${ok?'PASS':'FAIL'} ${n} ${x}`);
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, permissions: ['clipboard-read','clipboard-write'] });
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', e => errors.push(String(e)));
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped','1'));
  await page.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });
  check('demo server loads channels', true);
  await page.waitForTimeout(4500);
  const kpis = await page.locator('main').innerText();
  check('KPI shows 3 / 5 live', /3\s*\/ 5/.test(kpis));
  check('readers KPI = 7', /Viendo ahora\s*7/.test(kpis.replace(/\n/g,' ')), kpis.replace(/\n/g,' ').slice(0,200));
  check('Mbps computed (not dash)', !/Entrada\s*—/.test(kpis.replace(/\n/g,' ')));
  const names = await page.locator('table tbody tr td:first-child').allInnerTexts();
  check('table order live first', names.map(n=>n.split('\n')[0]).join(',') === 'canal63,canal63_720,canal65,camara_patio,prueba_hls', JSON.stringify(names.map(n=>n.split('\n')[0])));
  check('dynamic chip on canal65', /canal65\s*Temporal/.test(names.join('|').replace(/\n/g,' ')));
  await page.screenshot({ path: (process.env.NODO_SHOTS || '/tmp') + '/p2-dashboard-desktop.png' });

  // filter + search
  await section(page, /Sin señal/);
  let rows = await page.locator('table tbody tr').count();
  check('filter offline -> 2 rows', rows === 2, String(rows));
  await section(page, /Todas/);
  await page.fill('input[placeholder="Buscar ruta"]', '63');
  await page.waitForTimeout(300);
  rows = await page.locator('table tbody tr').count();
  check('search "63" -> 2 rows', rows === 2, String(rows));
  await page.fill('input[placeholder="Buscar ruta"]', 'zzz');
  await page.waitForSelector('text=Ninguna ruta coincide');
  check('no-results state', true);
  await page.fill('input[placeholder="Buscar ruta"]', '');

  // copy URL from row
  await page.locator('table tbody tr').first().getByRole('button', { name: 'Copiar dirección' }).click();
  await page.getByRole('menuitem', { name: /SRT/ }).click();
  await page.waitForSelector('text=Dirección copiada');
  const clip = await page.evaluate(() => navigator.clipboard.readText());
  check('clipboard has SRT url', clip === 'srt://demo.nodo.invalid:8890?streamid=read:canal63', clip);

  // detail
  await page.locator('table tbody tr', { hasText: 'canal63_720' }).click();
  await page.waitForSelector('h1:has-text("canal63_720")');
  const detail = (await page.locator('main').innerText()).replace(/\n/g,' ');
  check('detail shows tracks', /H264/.test(detail) && /1280×720/.test(detail) && /48 kHz/.test(detail));
  check('detail shows readers', /RTSP/.test(detail) && /WebRTC/.test(detail));
  await page.screenshot({ path: (process.env.NODO_SHOTS || '/tmp') + '/p2-detail-desktop.png' });
  const items = await page.getByTestId('addresses-view').locator('li').allInnerTexts();
  check('5 addresses to watch it, each with its use', items.length === 5 && items.every((x) => x.split('\n').filter(Boolean).length === 3), items.join('|').replace(/\n/g,' '));
  await page.getByTestId('route-addresses').getByRole('radio', { name: 'Para enviarle señal' }).click();
  check('4 addresses to send to it', (await page.getByTestId('addresses-send').locator('li').count()) === 4 && (await page.getByTestId('address-srt').innerText()).includes('streamid=publish:canal63_720'));
  await page.screenshot({ path: (process.env.NODO_SHOTS || '/tmp') + '/p2-copymenu-desktop.png' });
  await page.goto(URL + '#/channels/canal63');
  await page.getByTestId('route-addresses').getByRole('radio', { name: 'Para enviarle señal' }).click();
  check('a route the server fetches says nobody has to send', (await page.getByTestId('route-addresses').innerText()).includes('el servidor la trae'));
  await page.goto(URL + '#/channels');
  await page.getByTestId('route-how').click();
  await page.getByTestId('route-guide').waitFor();
  check('the guide tells the port of each protocol', (await page.getByTestId('route-guide').getByText(/^Puerto \d+$/).count()) === 5);
  await page.keyboard.press('Escape');

  // dynamic channel detail + offline channel detail + unknown
  await page.goto(URL + '#/channels/canal65');
  await page.waitForSelector('text=Se creó sola');
  check('dynamic note on canal65', true);
  await page.goto(URL + '#/channels/camara_patio');
  await page.waitForSelector('text=Sin origen conectado');
  check('offline configured channel detail', true);
  await page.goto(URL + '#/channels/nope');
  await page.waitForSelector('text=Ruta no encontrada');
  check('unknown channel -> not found', true);

  // servers page shows demo
  await page.goto(URL + '#/servers');
  await page.waitForSelector('text=Datos simulados');
  check('servers page: demo card', true);
  check('no page errors (desktop)', errors.length === 0, errors.join('|'));

  // mobile
  const m = await (await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true })).newPage();
  const merr = []; m.on('pageerror', e => merr.push(String(e)));
  await m.addInitScript(() => { localStorage.setItem('nodo:auth-skipped','1'); });
  await m.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await m.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await m.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });
  await m.waitForTimeout(3500);
  await m.screenshot({ path: (process.env.NODO_SHOTS || '/tmp') + '/p2-dashboard-mobile.png' });
  check('mobile: card list, no table', (await m.locator('table').count()) === 0);
  check('mobile: no horizontal overflow', !(await m.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)));
  await m.getByRole('link', { name: /canal63$/ }).first().click();
  await m.waitForSelector('h1:has-text("canal63")');
  await m.waitForTimeout(500);
  await m.screenshot({ path: (process.env.NODO_SHOTS || '/tmp') + '/p2-detail-mobile.png', fullPage: true });
  check('mobile detail: no overflow', !(await m.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)));
  check('no page errors (mobile)', merr.length === 0, merr.join('|'));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch(e => { console.error('E2E ERROR', e.message.split('\n').slice(0,6).join('\n')); process.exit(1); });

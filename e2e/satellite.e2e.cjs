// Satellite receivers against the demo agent.
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  await page.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });
  await page.locator('a[href="#/satellite"]').first().click();
  await page.waitForSelector('h1:has-text("Satélite")');
  await page.getByTestId('dvb-hispasat').waitFor();
  check('card shows lock and transponder', /Enganchado/.test(await page.getByTestId('dvb-hispasat').innerText()) && /11880 MHz H/.test(await page.getByTestId('dvb-hispasat').innerText()));
  check('detected cards listed', (await page.getByTestId('dvb-detected').locator('li').count()) === 2);

  await page.getByRole('button', { name: 'Usar esta tarjeta: 1' }).click();
  await page.getByLabel('Identificador').fill('amazonas');
  await page.getByLabel('Frecuencia (MHz)').fill('12070');
  await page.getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('dvb-amazonas').waitFor();
  check('a receiver is created', /12070 MHz H/.test(await page.getByTestId('dvb-amazonas').innerText()));
  check('a new receiver is idle', /Libre/.test(await page.getByTestId('dvb-amazonas').innerText()));

  await page.getByRole('button', { name: 'Eliminar: amazonas' }).click();
  await page.getByRole('button', { name: 'Eliminar', exact: true }).click();
  await page.waitForFunction(() => !document.querySelector('[data-testid="dvb-amazonas"]'));
  check('a receiver is removed', true);

  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

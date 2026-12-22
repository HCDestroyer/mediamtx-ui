// History screen against the demo agent.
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
  await page.locator('a[href="#/audit"]').first().click();
  await page.waitForSelector('h1:has-text("Registro")');
  await page.getByTestId('audit-entry').first().waitFor();
  const all = await page.getByTestId('audit-entry').count();
  check('entries are listed', all >= 3, String(all));

  await page.getByRole('button', { name: 'Cambios', exact: true }).click();
  await page.waitForFunction(() => document.querySelectorAll('[data-testid=audit-entry]').length === 1);
  check('the kind filter narrows the list', /Servicio editado/.test(await page.getByTestId('audit-list').innerText()));
  check('an edit says what changed', /Cambió: outputs, profile/.test(await page.getByTestId('audit-list').innerText()));

  await page.getByRole('button', { name: 'Todo', exact: true }).click();
  await page.getByRole('button', { name: 'Solo avisos y errores' }).click();
  await page.waitForFunction(() => document.querySelectorAll('[data-testid=audit-entry]').length === 1);
  check('problems only', /sin datos/.test(await page.getByTestId('audit-list').innerText()));

  await page.getByRole('button', { name: 'Solo avisos y errores' }).click();
  await page.getByLabel('Buscar').fill('zzz-nada');
  await page.waitForSelector('text=No hay registros con estos filtros.');
  check('empty search shows the message', true);
  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

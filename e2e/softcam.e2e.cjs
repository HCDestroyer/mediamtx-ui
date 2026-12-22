// Softcam settings against the demo agent.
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
  await page.locator('a[href="#/softcam"]').first().click();
  await page.waitForSelector('h1:has-text("Softcam")');
  const card = page.getByTestId('softcam-principal');
  await card.waitFor();
  check('a server shows as connected', /Conectado/.test(await card.innerText()) && /0604/.test(await card.innerText()));

  await page.getByRole('button', { name: 'Agregar servidor' }).click();
  await page.getByLabel('Identificador').fill('respaldo');
  await page.getByLabel('Dirección').fill('respaldo.ejemplo.net');
  await page.getByLabel('Puerto').fill('59002');
  await page.getByLabel('Usuario').fill('cliente2');
  await page.locator('input[type=password]').first().fill('clave-de-prueba');
  await page.getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('softcam-respaldo').waitFor();
  check('a second server is added', true);
  check('the password is never shown again', !(await page.content()).includes('clave-de-prueba'));

  await page.getByRole('button', { name: 'Eliminar: respaldo' }).click();
  await page.getByRole('button', { name: 'Eliminar', exact: true }).click();
  await page.waitForFunction(() => !document.querySelector('[data-testid="softcam-respaldo"]'));
  check('a server is removed', true);

  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

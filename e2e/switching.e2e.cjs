// Per-input stream check, PID map, event input and "Soltar", in the demo server.
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4177/';
const SHOTS = process.env.NODO_SHOTS || '/tmp';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  const dialog = () => page.getByRole('dialog');

  await page.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });
  await page.getByRole('link', { name: 'Servicios' }).first().click();
  const row = page.getByTestId('service-deportes-hd');
  await row.getByRole('button', { name: /Detalles/ }).first().click();

  // Nothing is missing in the demo: no warning chip, and no pin yet.
  check('no "faltan pistas" chip when every stream is there', (await row.getByText('Faltan pistas').count()) === 0);
  check('nothing pinned at first', (await row.getByRole('button', { name: 'Soltar' }).count()) === 0);

  // A manual choice pins; "Soltar" releases it.
  await row.getByRole('button', { name: 'Usar esta' }).first().click();
  await page.waitForSelector('text=Elegida a mano');
  check('a manual choice shows as pinned', true);
  await row.getByRole('button', { name: 'Soltar' }).click();
  await page.waitForSelector('text=Entrada liberada');
  check('Soltar releases it', (await row.getByText('Elegida a mano').count()) === 0);

  // The editor: the advanced section is collapsed by default and holds the map and the event input.
  await row.getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  await dialog().getByRole('tab', { name: 'Entradas' }).click();
  await dialog().getByTestId('input-row-1').locator('button').first().click(); // open the second input
  const adv = dialog().getByTestId('input-advanced-1');
  check('advanced is collapsed by default', (await adv.getAttribute('open')) === null);
  await adv.locator('summary').click();
  await adv.getByRole('button', { name: 'Agregar regla' }).click();
  await adv.getByLabel('PID de entrada 1').fill('1332');
  await adv.getByLabel('PID de salida 1').fill('999');
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=El mapa usa un PID de salida que no está en la estructura.');
  check('a rule for a PID that is not in the output is caught', true);
  await adv.getByLabel('PID de salida 1').fill('258');
  await adv.getByText('Señal de transmisión (en vivo)', { exact: true }).click();
  await adv.getByLabel('Tomar el canal tras (s de señal)').fill('1');
  await page.screenshot({ path: `${SHOTS}/switching-editor.png` });
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await dialog().waitFor({ state: 'hidden' });
  check('a valid map and event input save', true);
  await page.waitForSelector('text=/En vivo/');
  check('the event input shows its chip', true);

  // The help drawer documents both.
  await page.getByRole('button', { name: 'Ayuda de direcciones y opciones' }).click();
  await page.getByRole('dialog').getByText('Avanzado: señal de transmisión (en vivo)').waitFor();
  check('help explains the event input', true);

  check('no page errors', errors.length === 0, errors.join(' | '));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

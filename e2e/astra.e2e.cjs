// Importing an Astra JSON export through the panel (demo server).
const { chromium } = require('playwright');
const fs = require('fs');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
const SHOTS = process.env.NODO_SHOTS || '/tmp';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const file = `${SHOTS}/astra-sample.json`;
  fs.writeFileSync(file, JSON.stringify({ make_stream: [
    { id: 'a1', name: 'Canal Uno', input: ['udp://239.1.1.1:1234'] },
    { id: 'a2', name: 'Canal Dos', input: ['udp://239.1.1.2:1234'] },
  ] }));
  const bad = `${SHOTS}/astra-bad.json`;
  fs.writeFileSync(bad, 'not json');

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
  await page.getByTestId('service-deportes-hd').waitFor();

  await page.getByRole('button', { name: 'Importar de Astra' }).click();
  await dialog().waitFor();
  await dialog().getByTestId('astra-file').setInputFiles(bad);
  await page.waitForSelector('text=El archivo no es un JSON válido.');
  check('invalid file is explained', true);

  await dialog().getByTestId('astra-file').setInputFiles(file);
  await page.waitForSelector('text=Canal Uno');
  check('preview lists both streams', (await dialog().innerText()).includes('Canal Dos'));
  await page.screenshot({ path: `${SHOTS}/astra-preview.png` });
  await dialog().getByRole('button', { name: 'Importar 2' }).click();
  await page.waitForSelector('text=Servicios importados: 2.');
  check('import confirms the count', true);
  check('no page errors', errors.length === 0, errors.join('|'));

  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})();

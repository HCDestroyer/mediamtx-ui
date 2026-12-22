// Exporting and importing the whole node configuration from Ajustes (demo server).
const { chromium } = require('playwright');
const { section } = require('./lib.cjs');
const fs = require('fs');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
const SHOTS = process.env.NODO_SHOTS || '/tmp';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const bad = `${SHOTS}/nodeconfig-bad.json`;
  fs.writeFileSync(bad, 'not json');
  const foreign = `${SHOTS}/nodeconfig-foreign.json`;
  fs.writeFileSync(foreign, JSON.stringify({ format: 'other', version: 1 }));

  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, acceptDownloads: true });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  const dialog = () => page.getByRole('dialog');

  await page.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });
  await page.evaluate(() => { location.hash = '#/settings'; }); // folded under Administración/Avanzado in the menu
  await section(page, 'Agente');
  await page.getByText('Configuración del agente').waitFor();

  // Passwords are included by default and the warning is visible.
  const note = page.getByTestId('node-config-note');
  check('secrets warning shown by default', (await note.innerText()).includes('credenciales'));
  const download = async () => {
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Exportar', exact: true }).click()]);
    const path = `${SHOTS}/${dl.suggestedFilename()}`;
    await dl.saveAs(path);
    return { name: dl.suggestedFilename(), doc: JSON.parse(fs.readFileSync(path, 'utf8')), path };
  };
  const withSecrets = await download();
  check('file name has the date', /^nodo-config-\d{4}-\d{2}-\d{2}\.json$/.test(withSecrets.name), withSecrets.name);
  check('export carries secrets by default', withSecrets.doc.format === 'nodo-config' && withSecrets.doc.containsSecrets === true);

  await page.getByText('Incluir contraseñas y secretos', { exact: true }).click();
  check('note changes without secrets', (await note.innerText()).includes('Sin secretos'));
  const clean = await download();
  check('export without secrets says so', clean.doc.containsSecrets === false);

  // Import: invalid files are explained.
  const input = page.getByTestId('node-config-file');
  await input.setInputFiles(bad);
  await dialog().waitFor();
  check('invalid JSON is explained', (await dialog().innerText()).includes('no es un JSON válido'));
  await dialog().getByRole('button', { name: 'Cancelar' }).click();
  await input.setInputFiles(foreign);
  await dialog().getByText('no es un archivo de Nodo', { exact: false }).waitFor().catch(() => {});
  check('a foreign file is refused', /No se pudo|no es|not a Nodo/i.test(await dialog().innerText()));
  await dialog().getByRole('button', { name: 'Cancelar' }).click();

  // A valid file: dry run first, merge by default, replace needs a confirmation.
  await input.setInputFiles(withSecrets.path);
  await dialog().getByText('Canales', { exact: true }).waitFor();
  check('report lists the sections', (await dialog().innerText()).includes('Reproducción HTTP'));
  check('file says it has secrets', (await dialog().innerText()).includes('incluye contraseñas'));
  await page.screenshot({ path: `${SHOTS}/nodeconfig-merge.png` });
  const run = dialog().getByRole('button', { name: 'Importar', exact: true });
  check('merge can run', await run.isEnabled());
  await dialog().getByRole('button', { name: 'Reemplazar' }).click();
  await dialog().getByText('Entiendo que se eliminará').waitFor();
  check('replace is blocked until confirmed', await run.isDisabled());
  await dialog().getByText('Entiendo que se eliminará lo que no esté en el archivo', { exact: true }).click();
  check('replace runs once confirmed', await run.isEnabled());
  await run.click();
  await page.waitForSelector('text=Configuración importada');
  check('import confirms', true);
  check('no page errors', errors.length === 0, errors.join('|'));

  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})();

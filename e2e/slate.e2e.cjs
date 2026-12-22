// Waiting screen: the agent-wide default in Ajustes and a channel's own, in the demo server.
const { chromium } = require('playwright');
const { section: openSection } = require('./lib.cjs');
const fs = require('fs');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4176/';
const SHOTS = process.env.NODO_SHOTS || '/tmp';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const png = `${SHOTS}/slate-picture.png`;
  fs.writeFileSync(png, Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64'));
  const txt = `${SHOTS}/slate-not-a-picture.txt`;
  fs.writeFileSync(txt, 'hello');

  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  const dialog = () => page.getByRole('dialog');

  await page.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });

  // Off by default: the agent-wide card says so and nothing is reported for a running service.
  await page.evaluate(() => { location.hash = '#/settings'; }); // folded under Administración/Avanzado in the menu
  await openSection(page, 'Pantalla de espera');
  const card = page.getByTestId('slate-card');
  await card.waitFor();
  check('the default is off', !(await card.getByRole('switch').first().isChecked()));
  await card.getByText('Activar por defecto en todos los canales', { exact: true }).click();
  await card.getByLabel('Texto (universal)').fill('Volvemos pronto');
  await card.getByLabel('Entra tras (s sin entradas)').fill('2');
  check('an out-of-range delay blocks saving', await card.getByRole('button', { name: 'Guardar' }).isDisabled());
  await card.getByLabel('Entra tras (s sin entradas)').fill('15');
  // the upload shows once the "Imagen o video" background is chosen
  await card.getByLabel('Imagen o video', { exact: true }).click();
  await card.getByTestId('slate-file').setInputFiles(txt);
  await page.waitForSelector('text=Elige una imagen PNG o JPG, o un video MP4, MOV o TS.');
  check('a file that is neither a picture nor a video is refused', true);
  await card.getByTestId('slate-file').setInputFiles(png);
  await page.waitForSelector('text=Imagen subida');
  check('the picture shows as a thumbnail', await card.locator('img[alt="Imagen de la pantalla de espera"]').isVisible());
  const showText = card.getByRole('switch', { name: 'Mostrar el título y el texto encima' });
  check('with a picture, the title and text over it are on by default', await showText.isChecked());
  await card.getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Pantalla de espera guardada');
  await page.screenshot({ path: `${SHOTS}/slate-settings.png` });
  check('the default is saved', true);

  // A channel that follows the agent shows the screen as ready, with its delay.
  await page.getByRole('link', { name: 'Servicios' }).first().click();
  const row = page.getByTestId('service-deportes-hd');
  await row.getByRole('button', { name: /Detalles/ }).first().click();
  await page.waitForSelector('text=/Pantalla de espera lista \\(entra tras 15 s sin entradas\\)/');
  check('the running channel reports the screen as ready', true);

  // The channel's own: choose "Activada" and the extra fields appear.
  await row.getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  await dialog().getByRole('tab', { name: 'Sin señal' }).click();
  const section = dialog().getByTestId('slate-section');
  check('a channel follows the agent by default', (await section.getByRole('button', { name: /Pantalla de espera de este canal/ }).innerText()).includes('Seguir los ajustes del agente'));
  check('its own fields are hidden until chosen', (await section.getByLabel('Texto bajo el título').count()) === 0);
  await section.getByRole('button', { name: /Pantalla de espera de este canal/ }).click();
  await page.getByRole('option', { name: 'Activada, propia de este canal' }).click();
  await section.getByLabel('Texto bajo el título').fill('Mantenimiento');
  await section.getByLabel('Entra tras (s sin entradas)').fill('400');
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  check('an out-of-range delay is refused in the editor', await dialog().isVisible() && (await section.innerText()).includes('entre 3 y 300'));
  await section.getByLabel('Entra tras (s sin entradas)').fill('5');
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Servicio guardado');

  await row.getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  await dialog().getByRole('tab', { name: 'Sin señal' }).click();
  check('the channel keeps its own screen', (await dialog().getByTestId('slate-section').getByLabel('Texto bajo el título').inputValue()) === 'Mantenimiento');
  await page.screenshot({ path: `${SHOTS}/slate-editor.png` });
  // "Desactivada" turns it off for this channel even though the agent has it on.
  await dialog().getByTestId('slate-section').getByRole('button', { name: /Pantalla de espera de este canal/ }).click();
  await page.getByRole('option', { name: 'Desactivada' }).click();
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Servicio guardado');
  check('off for the channel', (await page.getByText(/Pantalla de espera lista/).count()) === 0);

  // The help drawer documents it.
  await page.getByRole('button', { name: 'Ayuda de direcciones y opciones' }).click();
  await page.getByText('Apagada de fábrica. Si todas las entradas', { exact: false }).waitFor();
  check('the help drawer explains the screen', true);

  check('no page errors', errors.length === 0, errors.join('|'));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch((e) => { console.log(log.join('\n')); console.error(e); process.exit(1); });

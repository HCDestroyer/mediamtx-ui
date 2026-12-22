// Phase 4b flows against the demo server and its simulated agent.
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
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
  const card = page.getByTestId('service-deportes-hd');
  await card.waitFor();
  check('row shows the service as running', await card.getByRole('img', { name: 'En marcha' }).count() === 1);
  await card.getByRole('button', { name: /^Detalles de/ }).first().click();
  const text = await card.innerText();
  check('mapping shows output PIDs', ['256', '257', '258'].every((p) => text.includes(p)));
  await page.screenshot({ path: `${SHOTS}/services-list.png` });

  // manual switch keeps output PIDs and changes the input PIDs
  await card.getByRole('button', { name: 'Usar esta' }).click();
  await page.waitForSelector('text=Entrada cambiada');
  await page.waitForFunction(() => document.querySelector('[data-testid="service-deportes-hd"]')?.textContent?.includes('2000'));
  check('switch changes the input side of the map', true);

  // search and filters keep a long list practical
  await page.getByLabel('Buscar servicios').first().fill('zzz-no-existe');
  await page.waitForSelector('text=Ningún servicio coincide');
  await page.getByLabel('Buscar servicios').first().fill('deportes');
  await card.waitFor();
  check('search narrows the list', (await page.getByTestId('service-list').locator('> li').count()) === 1);
  await page.getByLabel('Buscar servicios').first().fill('');
  await page.getByTestId('filter-stopped').click();
  check('stopped filter hides running services', (await card.count()) === 0);
  await page.getByTestId('filter-all').click();

  // preview: opens a player for a running service, and the close button ends it
  await card.getByRole('button', { name: 'Vista previa de Deportes HD' }).click();
  await dialog().waitFor();
  check('preview dialog has a video', await dialog().locator('video').count() === 1);
  await dialog().getByRole('button', { name: 'Cerrar' }).first().click();
  await dialog().waitFor({ state: 'detached' });
  check('preview closes', true);

  // reorder inputs: the arrows swap rows and the first is labelled as the main one
  await card.getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  // The inputs are listed one per row (only the selected one is open below): read their addresses from the list.
  const urls = () => dialog().locator('[data-testid^="input-url-"]').evaluateAll((els) => els.map((e) => e.textContent.trim()));
  const before = await urls();
  check('editor has several inputs', before.length >= 2, before.join('|'));
  check('first row is the main input', (await dialog().getByTestId('input-row-0').getByText('Principal', { exact: true }).count()) === 1);
  check('first row cannot move up, last cannot move down',
    await dialog().getByRole('button', { name: /^Subir/ }).first().isDisabled()
    && await dialog().getByRole('button', { name: /^Bajar/ }).last().isDisabled());
  await dialog().getByRole('button', { name: /^Bajar/ }).first().click();
  const after = await urls();
  check('moving down swaps the first two inputs', after[0] === before[1] && after[1] === before[0], after.join('|'));
  await dialog().getByRole('button', { name: /^Subir/ }).nth(1).click();
  check('moving up undoes it', (await urls()).join('|') === before.join('|'));
  await page.keyboard.press('Escape');
  await dialog().waitFor({ state: 'detached' });

  // create: validation then success
  await page.getByRole('button', { name: 'Nuevo servicio' }).click();
  await dialog().waitFor();
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Escribe un nombre.');
  await dialog().getByLabel('Nombre').fill('Cámara Patio');
  check('five sections as tabs', (await dialog().getByRole('tab').allInnerTexts()).join('|').replace(/\s+/g, '') === 'Entradas|Respaldo|Sinseñal|Estructura|Salidas');
  // the type can be picked from a list when nothing is typed: it fills a template and selects the part to change
  const inType = dialog().getByRole('button', { name: /Tipo de entrada 1/ });
  check('empty address offers the type list', /Elegir tipo/.test(await inType.innerText()));
  await inType.click();
  const offered = await page.getByRole('option').allInnerTexts();
  check('the list has the agent types', ['UDP', 'SRT, llamar', 'HLS', 'RTSP', 'RTMP', 'MediaMTX', 'DVB', 'Archivo'].every((x) => offered.some((o) => o.includes(x))), offered.join('|'));
  await page.getByRole('option', { name: 'SRT, llamar a un servidor' }).click();
  const inAddr = dialog().getByRole('textbox', { name: 'Dirección 1', exact: true });
  await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === 'Dirección 1');
  check('picking SRT fills its template', (await inAddr.inputValue()) === 'srt://servidor:9000#mode=caller&latency=2000');
  await page.keyboard.type('203.0.113.7:9000'); // the host is selected: typing replaces it
  check('typing replaces the selected host', (await inAddr.inputValue()) === 'srt://203.0.113.7:9000#mode=caller&latency=2000');
  await inAddr.fill('https://cdn.example.com/canal/index.m3u8');
  check('the list follows what is typed', /HLS/.test(await inType.innerText()));
  await dialog().getByRole('textbox', { name: 'Dirección 1', exact: true }).fill('ftp://nope');
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Ese tipo no se admite como entrada.');
  await dialog().getByRole('textbox', { name: 'Dirección 1', exact: true }).fill('udp://239.1.1.9:1234');
  // outputs live in their own tab; the dialog keeps one size
  await dialog().getByRole('tab', { name: 'Salidas' }).click();
  await dialog().getByRole('button', { name: 'Agregar salida' }).click();
  await dialog().getByRole('button', { name: /Tipo de salida 1/ }).click();
  await page.getByRole('option', { name: 'SRT, esperar receptores' }).click();
  check('outputs have their own type list', (await dialog().getByRole('textbox', { name: 'Dirección 1', exact: true }).inputValue()) === 'srt://:9100#mode=listener&latency=2000');
  await dialog().getByRole('textbox', { name: 'Dirección 1', exact: true }).fill('udp://239.2.2.2:1234');
  await page.screenshot({ path: `${SHOTS}/services-editor.png` });
  await dialog().getByLabel('Número de canal').fill('101');
  await dialog().getByRole('tab', { name: 'Respaldo' }).click();
  await dialog().getByLabel('Búfer de continuidad (s)').fill('99');
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  check('buffer outside 1-30 s is refused', await dialog().getByText('Usa un número de segundos entre 1 y 30').isVisible());
  await dialog().getByLabel('Búfer de continuidad (s)').fill('5');
  await dialog().getByText('Cambiar de entrada también por mala calidad').click();
  await dialog().getByRole('tab', { name: 'Estructura' }).click();
  await dialog().getByText('Calcular la tasa constante automáticamente').click();
  check('automatic bitrate disables the manual field', await dialog().getByLabel('Tasa constante (kb/s)').isDisabled());
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Servicio guardado');
  check('channel number shown on the card', (await page.getByTestId('service-camara-patio').getByTestId('channel-number').innerText()) === '101');
  await page.getByTestId('service-camara-patio').waitFor();
  check('service created', true);
  await page.getByTestId('service-camara-patio').getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  await dialog().getByRole('tab', { name: 'Entradas' }).click();
  await dialog().getByRole('tab', { name: 'Estructura' }).click();
  check('automatic bitrate is saved', await dialog().getByLabel('Tasa constante (kb/s)').isDisabled());
  await dialog().getByRole('tab', { name: 'Respaldo' }).click();
  check('quality failover is saved', await dialog().getByRole('switch', { name: /por mala calidad/ }).isChecked());
  check('buffer is saved', (await dialog().getByLabel('Búfer de continuidad (s)').inputValue()) === '5');
  await page.keyboard.press('Escape');
  await dialog().waitFor({ state: 'detached' });

  // audio language: a looped file whose audio carries no language; it is chosen in Estructura and per input
  const pick = async (scope, option) => {
    await scope.locator('button').first().click();
    await page.getByRole('option', { name: option, exact: true }).click();
  };
  await page.getByRole('button', { name: 'Nuevo servicio' }).click();
  await dialog().waitFor();
  await dialog().getByLabel('Nombre').fill('Canal Parroquial');
  await dialog().getByRole('textbox', { name: 'Dirección 1', exact: true }).fill('file:///srv/salvapantallas.ts');
  await dialog().getByRole('tab', { name: 'Estructura' }).click();
  check('language lists only for audio', (await dialog().getByTestId('stream-outlang-0').count()) === 0 && (await dialog().getByTestId('stream-outlang-1').count()) === 1);
  await pick(dialog().getByTestId('stream-lang-1'), 'Cualquiera'); // 257 takes whatever audio comes
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Servicio guardado');
  const parroquial = page.getByTestId('service-canal-parroquial');
  await parroquial.getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  await dialog().getByRole('tab', { name: 'Estructura' }).click();
  check('editor says the source brings no language', /no trae idioma/.test(await dialog().getByTestId('stream-source-1').innerText()));
  check('"follow" names what the source brings', /Como la fuente \(sin idioma\)/.test(await dialog().getByTestId('stream-outlang-1').innerText()));
  await pick(dialog().getByTestId('stream-outlang-1'), 'Español (spa)');
  check('the warning goes once a language is chosen', (await dialog().getByTestId('stream-source-1').count()) === 0);
  await page.screenshot({ path: `${SHOTS}/services-language.png` });
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Servicio guardado');
  await parroquial.getByRole('button', { name: /^Detalles de/ }).first().click();
  await page.waitForFunction(() => document.querySelector('[data-testid="service-canal-parroquial"]')?.textContent?.includes('Audio spa'));
  check('the output announces the chosen language', true);

  // the same input can override it while it is on air
  await parroquial.getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  await dialog().getByTestId('input-advanced-0').locator('summary').click();
  const inputLang = dialog().getByTestId('input-lang-0-257');
  check('per-input list follows the structure', /Como la estructura \(Español \(spa\)\)/.test(await inputLang.innerText()));
  check('per-input list says what the input brings', await dialog().getByTestId('input-langs-0').getByText('Esta entrada no trae idioma.').isVisible());
  await pick(inputLang, 'Portugués (por)');
  await dialog().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Servicio guardado');
  await page.waitForFunction(() => document.querySelector('[data-testid="service-canal-parroquial"]')?.textContent?.includes('Audio por'));
  check('an input language beats the structure', true);
  await parroquial.getByRole('button', { name: 'Editar' }).click();
  await dialog().waitFor();
  check('the input language is saved', /idioma: 1/.test(await dialog().getByTestId('input-advanced-0').locator('summary').innerText()));
  await dialog().getByRole('tab', { name: 'Salidas' }).click();
  await dialog().getByText('Pasar tal cual (sin reestructurar)').click();
  await dialog().getByRole('tab', { name: 'Estructura' }).click();
  check('passthrough locks the language and says why',
    await dialog().getByTestId('stream-outlang-1').locator('button').first().isDisabled() && await dialog().getByText(/no reconstruye la PMT/).first().isVisible());
  await page.keyboard.press('Escape');
  await dialog().waitFor({ state: 'detached' });
  await parroquial.getByRole('button', { name: 'Eliminar', exact: true }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Eliminar' }).click();
  await parroquial.waitFor({ state: 'detached' });

  // stop and start
  const patio = page.getByTestId('service-camara-patio');
  await patio.getByRole('button', { name: 'Detener' }).click();
  await patio.getByRole('img', { name: 'Detenido' }).waitFor();
  await patio.getByRole('button', { name: 'Iniciar' }).click();
  await patio.getByRole('img', { name: 'En marcha' }).waitFor();
  check('stop and start', true);

  // delete with confirmation
  await patio.getByRole('button', { name: 'Eliminar', exact: true }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Eliminar' }).click();
  await page.waitForSelector('text=Servicio eliminado');
  await patio.waitFor({ state: 'detached' });
  check('delete', true);

  // help drawer: opens on the right from the header, search, and from the editor
  await page.goto(URL + '#/services');
  await page.getByRole('button', { name: 'Ayuda de direcciones y opciones' }).first().click();
  const help = page.getByRole('dialog');
  await help.getByText('Cómo se escriben').waitFor();
  check('help explains how to combine options', /separan con &/.test(await help.innerText()));
  const box = await help.boundingBox();
  check('help is a drawer on the right', box.x > 1280 / 3 && box.height >= 700, JSON.stringify(box));
  await help.getByLabel('Buscar (srt, latency, variant…)').fill('latency');
  check('help search finds the SRT options', await help.getByTestId('help-srt').isVisible() && (await help.getByTestId('help-udp-in').count()) === 0);
  check('help lists #latency', /#latency/.test(await help.getByTestId('help-srt').innerText()));
  await help.getByLabel('Buscar (srt, latency, variant…)').fill('');
  check('help lists the service switches', await help.getByTestId('help-switches').isVisible());
  await page.keyboard.press('Escape');
  await help.waitFor({ state: 'detached' });
  check('help closes', true);
  await page.getByRole('button', { name: 'Nuevo servicio' }).click();
  await dialog().waitFor();
  await dialog().getByRole('link', { name: 'Ayuda de direcciones y opciones' }).first().click(); // the inline help in the editor is a link
  await page.getByTestId('help-srt').waitFor();
  check('help from the editor opens already filtered to inputs', (await page.getByTestId('help-udp-out').count()) === 0 && await page.getByTestId('help-udp-in').isVisible());
  await page.keyboard.press('Escape');
  await page.getByTestId('help-udp-in').waitFor({ state: 'detached' });
  await page.keyboard.press('Escape');
  await dialog().waitFor({ state: 'detached' });

  // mobile layout: five tabs, no horizontal scroll
  await page.setViewportSize({ width: 390, height: 800 });
  await page.waitForTimeout(300);
  check('mobile no horizontal scroll', await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  await page.screenshot({ path: `${SHOTS}/services-mobile.png` });

  check('no page errors', errors.length === 0, errors.join('|'));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch((e) => { console.log(log.join('\n')); console.error(e); process.exit(1); });

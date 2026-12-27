// «Retransmisión»: its four pages, the control room and the forms, on a computer and on a phone (demo server).
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
const SHOTS = process.env.NODO_SHOTS || '/tmp';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

async function walk(browser, name, viewport) {
  const ctx = await browser.newContext({ viewport });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  page.setDefaultTimeout(12000);
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  const wide = (what) => page.evaluate(() => {
    const w = document.documentElement.clientWidth;
    const over = [...document.querySelectorAll('main *, [role=dialog] *')].filter((e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.right > w + 1 && !e.closest('.sr-only, svg'); });
    return document.documentElement.scrollWidth > w || over.length ? over.slice(0, 3).map((e) => `${e.tagName}.${String(e.className).slice(0, 60)}`).join(' | ') || 'page' : '';
  }).then((bad) => check(`${name}: ${what} fits the width`, !bad, bad));
  const shot = (n, full = true) => page.screenshot({ path: `${SHOTS}/restream-${name}-${n}.png`, fullPage: full });
  const dialog = () => page.getByRole('dialog').last();

  await page.goto(URL + '#/channels');
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/en vivo/');

  await page.goto(URL + '#/restream');
  await page.getByTestId('restream-card').first().waitFor();
  check(`${name}: shows each broadcast`, (await page.getByTestId('restream-card').count()) === 2);
  if (name === 'desktop') for (const n of ['En vivo', 'Recibir', 'Destinos', 'Estadísticas']) check(`the menu has «${n}»`, (await page.getByRole('link', { name: n, exact: true }).count()) > 0);
  await wide('live'); await shot('live');

  await page.getByRole('button', { name: 'Sala de control' }).first().click();
  await page.getByTestId('restream-room').waitFor();
  await page.waitForTimeout(700);
  check(`${name}: the room lists the three destinations`, (await page.getByTestId('restream-target').count()) === 3);
  await wide('room'); await shot('room');
  await page.getByTestId('restream-title').fill('Edición especial');
  await page.getByTestId('restream-words-save').click();
  await page.getByText('Guardado', { exact: false }).first().waitFor();
  check(`${name}: the title is saved`, (await page.getByTestId('restream-title').inputValue()) === 'Edición especial');
  const tw = page.getByTestId('restream-target').filter({ hasText: 'Twitch' });
  await tw.getByRole('switch').locator('xpath=ancestor-or-self::label').first().click();
  await tw.getByText('Apagado').waitFor();
  check(`${name}: a destination is turned off alone`, (await page.getByTestId('restream-room').getByText('En vivo', { exact: true }).count()) >= 2);

  await tw.getByTestId('restream-target-edit').click();
  await page.getByTestId('restream-destination-name').fill('Twitch del canal');
  await page.getByTestId('restream-destination-save').click();
  await page.getByTestId('restream-target').filter({ hasText: 'Twitch del canal' }).waitFor();
  check(`${name}: a destination is changed from the room`, true);
  await page.getByTestId('restream-choose').click();
  await page.getByTestId('restream-form').waitFor();
  check(`${name}: choosing the destinations shows only them`, (await dialog().getByRole('tab').count()) === 0);
  await page.keyboard.press('Escape');
  await page.getByTestId('restream-form').waitFor({ state: 'detached' });

  await page.getByTestId('restream-edit').click();
  await page.getByTestId('restream-form').waitFor();
  for (const [i, n] of ['Canal', 'Destinos', 'Título', 'Calidad', 'Respaldo', 'Horario'].entries()) {
    await dialog().getByRole('tab', { name: new RegExp(`^${n}`) }).click();
    await page.waitForTimeout(350);
    await wide(`form, ${n}`); await shot(`form${i + 1}`, false);
  }
  await page.keyboard.press('Escape');

  await page.goto(URL + '#/restream/destinations');
  await page.getByTestId('restream-destination-list').waitFor();
  await wide('destinations'); await shot('destinations');
  check(`${name}: every destination has its button to change it`, (await page.getByTestId('restream-destination-edit').count()) === (await page.getByTestId('restream-destination-list').getByRole('heading').count()) - 1);
  const lent = page.getByTestId('restream-destination-list').getByRole('listitem').filter({ hasText: 'Te lo comparte carlos' });
  check(`${name}: one that is lent has nothing to change`, (await lent.count()) === 1 && (await lent.getByRole('button').count()) === 0);
  await page.getByTestId('restream-lend').first().click();
  await page.getByTestId('restream-lend-form').waitFor(); await page.waitForTimeout(350);
  check(`${name}: what is not lent says so`, await dialog().getByText('Solo lo usas tú.').isVisible());
  await page.getByTestId('restream-lend-user').fill('nadie');
  await page.getByTestId('restream-lend-add').click();
  await page.getByText(/No hay ningún usuario del panel con ese nombre/).first().waitFor();
  check(`${name}: it is only lent to somebody of the panel`, (await page.getByTestId('restream-lend-list').count()) === 0);
  await page.getByTestId('restream-lend-user').fill('beatriz');
  await page.keyboard.press('Enter');
  await page.getByTestId('restream-lend-list').getByText('beatriz').waitFor();
  await wide('lend'); await shot('lend', false);
  await page.getByTestId('restream-lend-user').fill('ana');
  await page.keyboard.press('Enter');
  await page.getByTestId('restream-lend-list').getByText('ana', { exact: true }).waitFor();
  await dialog().getByRole('button', { name: 'Quitar beatriz' }).click();
  await page.getByTestId('restream-lend-list').getByText('beatriz').waitFor({ state: 'detached' });
  await page.keyboard.press('Escape');
  await page.getByTestId('restream-destination-list').getByText('Compartido con: ana').first().waitFor();
  check(`${name}: its card says who may use it`, (await page.getByTestId('restream-destination-list').getByText('Compartido con: ana').count()) === 2);
  const foreign = page.getByTestId('restream-foreign');
  check(`${name}: an administrator sees whose the rest is`, (await foreign.getByText(/de beatriz/).count()) === 3);
  await foreign.getByRole('button', { name: /Partido del sábado/ }).click();
  await page.getByRole('menuitem', { name: 'Terminar' }).click();
  await foreign.getByText('En vivo').waitFor({ state: 'detached' });
  await foreign.getByRole('button', { name: /Club Demo/ }).click();
  await page.getByRole('menuitem', { name: 'Desconectar' }).click();
  await page.getByRole('alertdialog').or(page.getByRole('dialog')).last().waitFor(); await page.waitForTimeout(350); await shot('foreign-remove', false);
  check(`${name}: it says what goes with the account of another`, await page.getByText(/Se quitan también los destinos de beatriz/).isVisible());
  await page.getByRole('button', { name: 'Desconectar', exact: true }).last().click();
  await foreign.getByText('Club Demo').waitFor({ state: 'detached' });
  await page.getByTestId('restream-add-destination').click();
  await page.getByTestId('restream-destination-form').waitFor(); await page.waitForTimeout(350);
  await wide('destination form'); await shot('destination', false);
  await dialog().getByRole('radio', { name: 'Kick' }).click();
  await page.getByTestId('restream-destination-save').click();
  check(`${name}: a destination without its key is not saved`, await page.getByTestId('restream-destination-form').isVisible());
  await page.getByTestId('restream-url').fill('rtmps://live.example/app');
  await page.getByTestId('restream-key').fill('example-key-1234');
  await page.getByTestId('restream-destination-save').click();
  await page.getByTestId('restream-destination-list').getByText('1234').waitFor();
  check(`${name}: a new destination shows only the end of its key`, !(await page.content()).includes('example-key-1234'));
  await page.getByRole('button', { name: 'Conectar Facebook' }).click();
  await page.getByTestId('restream-connect').waitFor(); await page.waitForTimeout(350); await wide('connect'); await shot('connect', false);
  await page.keyboard.press('Escape');
  await page.getByTestId('restream-apps').click();
  await page.getByTestId('restream-apps-form').waitFor(); await page.waitForTimeout(350); await wide('apps'); await shot('apps', false);
  await page.keyboard.press('Escape');

  await page.goto(URL + '#/restream/receive');
  await page.getByTestId('bonded-add').waitFor(); await wide('receive, empty'); await shot('receive-empty');
  await page.getByTestId('bonded-add').click();
  await page.getByTestId('bonded-form').waitFor(); await page.waitForTimeout(350);
  await page.getByTestId('bonded-save').click();
  check(`${name}: a reception needs a name`, await page.getByText('Escribe un nombre.').isVisible());
  await page.getByTestId('bonded-name').fill('Unidad móvil 1');
  await wide('receive form'); await shot('receive-form', false);
  await page.getByTestId('bonded-save').click();
  await page.getByTestId('bonded-guide').waitFor(); await page.waitForTimeout(500);
  await page.getByTestId('bonded-host').fill('tv.example');
  check(`${name}: the sender gets its address`, /^srtla:\/\/tv\.example:5000\?streamid=[a-z2-9]{10}&passphrase=[a-z2-9]{20}&latency=2000$/.test(await page.getByTestId('bonded-url').textContent()));
  await wide('receive guide'); await shot('receive-guide', false);
  await page.keyboard.press('Escape');
  await page.getByTestId('bonded-link').first().waitFor(); await page.waitForTimeout(400);
  check(`${name}: each link is listed`, (await page.getByTestId('bonded-link').count()) === 3);
  for (const [via, title, url, key] of [['srt', 'Estudio con OBS', /^srt:\/\/tv\.example:5001\?mode=caller&streamid=[a-z2-9]{10}&passphrase=[a-z2-9]{20}&latency=1000000$/, 'bonded-url'], ['rtmp', 'Teléfono', /^rtmp:\/\/tv\.example:1945\/live$/, 'rtmp-server']]) {
    await page.getByTestId('bonded-add').click();
    await page.getByTestId('bonded-form').waitFor();
    await page.getByTestId('bonded-name').fill(title);
    await page.getByTestId(`via-${via}`).click();
    await page.waitForTimeout(350); await wide(`${via} form`); await shot(`receive-form-${via}`, false);
    await page.getByTestId('bonded-save').click();
    await page.getByTestId('bonded-guide').waitFor();
    await page.getByTestId('bonded-host').fill('tv.example');
    check(`${name}: OBS gets its ${via} address`, url.test(await page.getByTestId(key).textContent()), await page.getByTestId(key).textContent());
    await page.waitForTimeout(350); await shot(`receive-guide-${via}`, false);
    for (const p of via === 'srt' ? ['vmix', 'prism', 'other'] : ['vmix', 'prism', 'camerafi', 'other']) {
      await page.getByTestId(`guide-${p}`).click();
      check(`${name}: ${via} has the steps of ${p}`, (await page.getByTestId('guide-steps').locator('li').count()) >= 2);
      await wide(`${via} guide of ${p}`);
    }
    if (via === 'srt') check(`${name}: vMix gets each field`, await page.getByTestId('guide-parts').getByText('Caller', { exact: true }).isVisible());
    await page.keyboard.press('Escape'); await page.getByTestId('bonded-guide').waitFor({ state: 'detached' });
  }
  check(`${name}: three receptions`, (await page.getByTestId('bonded-card').count()) === 3);
  await wide('receive'); await shot('receive');

  await page.goto(URL + '#/restream/stats');
  await page.getByTestId('restream-session').first().waitFor();
  await page.getByTestId('restream-session').first().getByRole('button').click();
  await page.waitForTimeout(500);
  await wide('stats'); await shot('stats');
  check(`${name}: no page errors`, errors.length === 0, errors.join(' | '));
  await ctx.close();
}

(async () => {
  const browser = await chromium.launch();
  await Promise.all([['desktop', { width: 1360, height: 900 }], ['phone', { width: 375, height: 812 }]].map(([n, v]) => walk(browser, n, v).catch((e) => check(`${n}: finished`, false, String(e).split('\n').slice(0, 4).join(' ')))));
  await browser.close();
  console.log(log.join('\n'));
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})();

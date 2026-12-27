// Nodo Radio, connecting booths with more than one: a real «Radio» agent with an empty data directory. A new station
// opens its connect screen by itself; every booth can be chosen and gives its own details, one just made too, even while
// the list has not arrived yet; a relay is not offered as a booth; with two stations the screen changes between them.
// NODO_RADIO_BIN=/path/to/nodo-agent-radio node e2e/radio-connect.e2e.cjs   (SHOTS=dir keeps pictures)
const { chromium } = require('playwright');
const { spawn } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');
const BIN = process.env.NODO_RADIO_BIN || '/tmp/nodo-radio';
const PORT = process.env.NODO_PORT || '9986';
const RADIO = Number(process.env.NODO_RADIO_PORT || '18100');
const URL = `http://127.0.0.1:${PORT}/`;
const PASSWORD = 'correct horse battery'; // test value for a throwaway agent
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function until(what, cond, ms = 15000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) if (await cond().catch(() => false)) return true;
  throw new Error(`timed out: ${what}`);
}

(async () => {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), 'nodo-radio-connect-'));
  const agent = spawn(BIN, ['-listen', `127.0.0.1:${PORT}`, '-data', data], { stdio: 'ignore' });
  let code = 1;
  try {
    let token = '';
    await until('the agent token', async () => { token = fs.readFileSync(path.join(data, 'token'), 'utf8').trim(); return token !== ''; });
    await until('the agent', () => fetch(URL).then((r) => r.ok));
    const api = (method, p, body) => fetch(URL + 'api/v1/' + p, {
      method, headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined,
    }).then(async (r) => ({ status: r.status, body: await r.json().catch(() => null) }));
    const inputs = async () => (await api('GET', 'radio/stations')).body[0].inputs;
    const { body: cur } = await api('GET', 'radio/settings');
    await api('PUT', 'radio/settings', { port: RADIO, shoutcastPort: -1, burstMs: cur.burstMs, metaInt: cur.metaInt, maxListeners: 0, srtPort: 0 });
    await api('POST', 'auth/setup', { username: 'admin', password: PASSWORD });

    const browser = await chromium.launch();
    const page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
    page.setDefaultTimeout(10000);
    const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
    const shot = async (name) => { if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `connect-${name}.png`) }); };
    const id = (x) => page.getByTestId(x);
    const text = async (x) => (await id(x).innerText()).trim();
    const close = async () => { await page.keyboard.press('Escape'); await id('radio-guide').waitFor({ state: 'detached' }); };
    const wide = () => page.evaluate(() => Math.max(document.documentElement.scrollWidth - window.innerWidth, ...[...document.querySelectorAll('[role=dialog], [role=dialog] *')].map((e) => (getComputedStyle(e).overflowX === 'visible' ? 0 : e.clientWidth && e.scrollWidth - e.clientWidth > 1 && getComputedStyle(e).textOverflow !== 'ellipsis' && getComputedStyle(e).overflowX !== 'hidden' ? e.scrollWidth - e.clientWidth : 0))));
    await page.goto(URL);
    await page.getByLabel('Contraseña').fill(PASSWORD);
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await id('radio-home').waitFor();
    await page.goto(URL + '#/radio/stations');

    // From here on the list takes a second to arrive, as over a slow link.
    let extra = [];
    await page.route('**/api/v1/radio/stations', async (r) => {
      if (r.request().method() !== 'GET') return r.continue();
      const res = await r.fetch();
      const body = [...(await res.json() ?? []), ...extra];
      await sleep(1000);
      await r.fulfill({ response: res, json: body }).catch(() => {});
    });
    await id('radio-add').first().click();
    check('a new station asks for its name and little else', await id('radio-form-add-input').isHidden());
    await shot('new-1280');
    await id('radio-form-name').fill('Radio Prueba');
    await id('radio-form-save').click();
    await id('radio-guide').waitFor();
    check('then its connect screen opens by itself', true);
    await id('radio-guide-address').waitFor();
    const [first] = await inputs();
    check('with one address for the PC program, password included', (await text('radio-guide-address')).startsWith(`icecast://source:${first.password}@127.0.0.1:${RADIO}/radio-prueba?name=`));
    check('and says the booth has not arrived yet', /Todavía no conecta/.test(await text('radio-guide-state')));
    await shot('pc-1280');

    // A booth from the connect screen: its own details, never the first one's while the list arrives.
    await id('radio-guide-add').click();
    await id('radio-guide-add-name').fill('Móvil');
    await shot('add-1280');
    await id('radio-guide-add-save').click();
    let leaked = false;
    await until('the new booth\'s details', async () => {
      const seen = await id('radio-guide').innerText();
      if (!(await id('radio-guide-add-form').count()) && seen.includes(first.password)) leaked = true;
      return (await inputs()).length === 2 && seen.includes((await inputs())[1].password);
    });
    const [, mobile] = await inputs();
    check('a booth made here shows its own details', (await text('radio-guide-address')).includes(mobile.password));
    check('and never the other booth\'s meanwhile', !leaked);
    check('it goes over the others', mobile.priority > first.priority);
    await id('radio-guide-butt').click();
    check('every program gets that booth\'s password', (await text('radio-guide-password')) === mobile.password);
    await id('radio-guide-booth-main').click();
    check('and the other booth can be chosen', (await text('radio-guide-password')) === first.password);
    await close();

    // The report that started this: a booth added in «Editar», and the connect screen opened right away.
    await page.getByRole('button', { name: 'Acciones de Radio Prueba' }).click();
    await page.getByRole('menuitem', { name: 'Editar' }).click();
    await id('radio-form-add-input').click();
    await id('radio-form-save').click();
    await id('radio-form').waitFor({ state: 'detached' });
    await id('radio-guide-radio-prueba').click();
    await until('the booth made in Editar', async () => (await id('radio-guide-booth-cabina3').count()) === 1);
    await id('radio-guide-booth-cabina3').click();
    await id('radio-guide-butt').click();
    check('a booth added in «Editar» can be chosen, without closing the screen', (await text('radio-guide-password')) === (await inputs())[2].password);
    await close();

    // Each booth has its own way in from the card; a relay has none.
    const s = (await api('GET', 'radio/stations')).body[0];
    const body = { id: s.id, name: s.name, silenceSec: s.silenceSec, inputs: [...s.inputs, { id: 'relevo', name: 'Relevo', password: '', priority: 500, url: 'http://127.0.0.1:9/nothing' }] };
    check('a relay is saved', (await api('PUT', 'radio/stations/radio-prueba', body)).status === 200);
    await id('radio-layer-radio-prueba-relevo').waitFor();
    check('a relay has nothing to connect', (await id('radio-connect-radio-prueba-relevo').count()) === 0);
    await id('radio-connect-radio-prueba-main').click();
    await id('radio-guide-butt').click();
    check('«Conectar» on a booth opens that one', (await text('radio-guide-password')) === first.password);
    check('and the relay is not offered as a booth', (await id('radio-guide-booth-relevo').count()) === 0);
    await close();

    // Two stations (the demo allows one: the second is made up on the way to the page).
    extra = [{ ...s, id: 'otra', name: 'Otra Radio', listenPath: '/otra-key', inputs: [{ id: 'main', name: 'Estudio', password: 'theOtherOne12345', priority: 0 }] }];
    await id('radio-station-otra').waitFor();
    await id('radio-guide-radio-prueba').click();
    await id('radio-guide-station').getByRole('button').click();
    await page.getByRole('option', { name: 'Otra Radio' }).click();
    await id('radio-guide-butt').click();
    check('the screen changes to another station', (await text('radio-guide-password')) === 'theOtherOne12345' && (await text('radio-guide-mount')) === '/otra');
    await shot('two-1280');
    await close();

    // A phone.
    await page.setViewportSize({ width: 375, height: 812 });
    await id('radio-guide-radio-prueba').click();
    await id('radio-guide-address').waitFor();
    await sleep(300);
    await shot('pc-375');
    check('the connect screen fits a phone', (await wide()) <= 0, `${await wide()}px`);
    await id('radio-guide-phone').click();
    await sleep(300);
    await shot('phone-375');
    check('and so does the code for the app', (await wide()) <= 0);
    await id('radio-guide-add').click();
    await id('radio-guide-add-form').waitFor();
    await shot('add-375');
    check('and the new booth', (await wide()) <= 0);
    await close();
    if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, 'connect-stations-375.png'), fullPage: true });
    check('no page errors', errors.length === 0, errors.join('|'));
    await browser.close();
    code = log.some((l) => l.startsWith('FAIL')) ? 1 : 0;
  } catch (e) {
    log.push('E2E ERROR ' + String(e.message).split('\n').slice(0, 6).join('\n'));
  }
  console.log(log.join('\n'));
  agent.kill();
  process.exit(code);
})();

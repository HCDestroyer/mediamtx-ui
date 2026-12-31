// What a reseller changes of its own line, against a real agent with the IPTV module and the panel embedded.
// NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 node e2e/reseller.e2e.cjs
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9984/';
const TOKEN = process.env.NODO_AGENT_TOKEN || 'tok123';
const SHOTS = process.env.NODO_SHOTS;
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const api = async (method, path, body) => {
    const r = await fetch(URL + 'api/v1' + path, { method, headers: { Authorization: 'Bearer ' + TOKEN, 'Content-Type': 'application/json' }, body: body && JSON.stringify(body) });
    const text = await r.text();
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${text}`);
    return text ? JSON.parse(text) : null;
  };
  const run = Date.now().toString(36);
  const who = 'rev' + run, pw = 'clave-del-revendedor';
  const pkg = await api('POST', '/iptv/packages', { name: 'Básico ' + run, screens: 2, active: true, bouquets: [] });
  await api('POST', '/auth/users', { name: who, password: pw, role: 'reseller' });
  await api('PUT', '/iptv/resellers/' + who, { name: 'Pedro', maxLines: 0, packages: [{ id: pkg.id, credits: 1 }], disabled: false, note: '' });
  await api('POST', `/iptv/resellers/${who}/credits`, { credits: 10, note: '' });
  await api('POST', '/iptv/subscribers', { username: 'ocupado' + run, password: 'clave-de-otro', state: 'activo' });

  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } });
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  await page.goto(URL);
  await page.getByLabel('Usuario').first().fill(who);
  await page.locator('input[type=password]').first().fill(pw);
  await page.keyboard.press('Enter');
  await page.getByTestId('reseller-home').waitFor({ timeout: 15000 });
  await page.getByTestId('reseller-sell').click();
  await page.getByTestId('sell-user').fill('familia' + run);
  await page.getByTestId('sell-pass').fill('clave-primera');
  await page.getByTestId('reseller-sell-save').click();
  await page.getByTestId('client-message').waitFor();
  await page.keyboard.press('Escape');

  const line = page.getByTestId('reseller-lines').locator('li').first();
  const edit = async () => {
    await line.getByRole('button').last().click();
    const names = await page.getByRole('menuitem').allInnerTexts();
    await page.getByRole('menuitem', { name: 'Editar' }).click();
    await page.getByTestId('line-edit-user').waitFor();
    return names;
  };
  const shot = async (name) => { if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}.png` }); };
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth - innerWidth);

  await edit();
  check('the form has its user', (await page.getByTestId('line-edit-user').inputValue()) === 'familia' + run);
  await page.getByTestId('line-edit-user').fill('ocupado' + run);
  await shot('revendedor-editar');
  check('nothing goes off the side of a phone', (await wide()) <= 0);
  await page.getByTestId('line-edit-save').click();
  await page.waitForSelector('text=Ese usuario ya existe. Prueba con otro.');
  check('a user that is taken is refused, and the form stays', await page.getByTestId('line-edit-user').isVisible());
  await page.getByTestId('line-edit-user').fill('Lopez.' + run);
  await page.getByTestId('line-edit-pass').fill('corta');
  check('a short password cannot be saved', await page.getByTestId('line-edit-save').isDisabled());
  await page.getByTestId('line-edit-pass').fill('clave-segunda');
  await page.getByTestId('line-edit-name').fill('Familia López');
  await page.getByTestId('line-edit-save').click();
  const text = await page.getByTestId('client-message').innerText();
  check('the message for the client has the new user and password', text.includes('lopez.' + run) && text.includes('clave-segunda'));
  await shot('revendedor-mensaje');
  await page.keyboard.press('Escape');
  await page.waitForSelector(`text=lopez.${run}`);
  check('the list shows the new user and name', /lopez\..*Familia López/.test((await line.innerText()).replace(/\s+/g, ' ')));

  await page.setViewportSize({ width: 1280, height: 900 });
  await edit();
  await shot('revendedor-editar-ancho');
  await page.getByTestId('line-edit-name').fill('Los López');
  await page.getByTestId('line-edit-save').click();
  await page.waitForSelector('text=Datos guardados.');
  check('only the name: it closes without a message', !(await page.getByTestId('client-message').isVisible().catch(() => false)));
  const sub = (await api('GET', '/iptv/subscribers?q=lopez.' + run))[0];
  check('the server has it', sub && sub.username === 'lopez.' + run && sub.name === 'Los López' && sub.owner === who);

  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.log(log.join('\n')); console.error('E2E ERROR', e); process.exit(1); });

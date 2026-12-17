// IPTV module against a real Full agent with the panel embedded, and its subscriber listener.
// NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 NODO_IPTV_PORT=9985 node e2e/iptv.e2e.cjs
// The agent needs a few services first (any input; they need not run).
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9984/';
const TOKEN = process.env.NODO_AGENT_TOKEN || 'tok123';
const PORT = process.env.NODO_IPTV_PORT || '9985';
const IPTV = `http://127.0.0.1:${PORT}`;
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const xtream = async (path) => (await fetch(IPTV + path)).json();

(async () => {
  const browser = await chromium.launch();
  const page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  await page.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  await page.goto(URL);
  await page.evaluate(async ([tk]) => { const r = await fetch('/api/v1/auth/setup', { method: 'POST', headers: { Authorization: 'Bearer ' + tk, 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'admin', password: 'correct horse battery' }) }); await r.text(); }, [TOKEN]);
  await page.goto(URL);
  await page.waitForSelector('text=Entrar a Nodo', { timeout: 10000 });
  await page.getByLabel('Contraseña').fill('correct horse battery');
  await page.getByRole('button', { name: 'Entrar', exact: true }).click();
  await page.waitForSelector('text=/Conectado a Este equipo/');

  await page.locator('a[href="#/iptv"]').first().click();
  await page.waitForSelector('h1:has-text("IPTV")');
  await page.getByTestId('iptv-summary').waitFor();
  check('the page says the listener is off', (await page.getByText('El servidor de abonados está apagado').count()) === 1);

  // Settings: turn the listener on.
  await page.getByRole('tab', { name: 'Ajustes' }).click();
  await page.getByTestId('iptv-listen').fill(`127.0.0.1:${PORT}`);
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await page.waitForSelector(`text=Servidor de abonados en http://127.0.0.1:${PORT}`, { timeout: 5000 });
  check('the listener starts from the panel', true);

  // Argos secrets are shown once.
  await page.getByRole('button', { name: 'Generar token y secreto' }).click();
  await page.waitForSelector('text=No se vuelven a mostrar');
  const token = await page.getByTestId('iptv-argos-Token').innerText();
  check('Argos token shown once', token.length >= 40);
  const cfg = await page.evaluate(async () => (await fetch('/api/v1/iptv/config', { headers: { Authorization: 'Bearer ' + (localStorage.getItem('x') || '') } })).status);
  check('config is not readable without a session', cfg === 401);

  // Categories.
  await page.getByRole('tab', { name: 'Categorías' }).click();
  await page.getByTestId('iptv-cat-name').fill('Noticias');
  await page.getByRole('button', { name: 'Agregar' }).click();
  await page.getByTestId('iptv-categories').locator('li').first().waitFor();
  check('a category is created', (await page.getByTestId('iptv-categories').locator('li').count()) === 1);

  // Channels: put Noticias 24 in the category.
  await page.getByRole('tab', { name: 'Canales' }).click();
  await page.getByTestId('iptv-channels').waitFor();
  check('services are listed as channels with stream ids', /Noticias 24/.test(await page.getByTestId('iptv-channels').innerText()));
  await page.getByRole('button', { name: 'Editar canal: Noticias 24' }).click();
  await page.getByRole('dialog').getByRole('button', { name: /Sin categoría/ }).click();
  await page.getByRole('option', { name: 'Noticias' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.waitForFunction(() => /Noticias 24[\s\S]*Noticias/.test(document.querySelector('[data-testid="iptv-channels"]')?.textContent || ''));
  check('a channel gets a category', true);

  // Bouquet with two channels.
  await page.getByRole('tab', { name: 'Bouquets' }).click();
  await page.getByRole('button', { name: 'Nuevo bouquet' }).click();
  await page.getByTestId('iptv-bq-name').fill('Básico');
  const dlg = page.getByRole('dialog');
  await dlg.getByRole('button', { name: 'Canal Local HD' }).click();
  await dlg.getByRole('button', { name: 'Noticias 24' }).click();
  check('channels go into the bouquet in order', (await page.getByTestId('iptv-bq-selected').locator('li').count()) === 2);
  await dlg.getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('iptv-bouquets').locator('li').first().waitFor();
  check('a bouquet is created', /Básico[\s\S]*2 canales/.test(await page.getByTestId('iptv-bouquets').innerText()));

  // Package.
  await page.getByRole('tab', { name: 'Paquetes' }).click();
  await page.getByRole('button', { name: 'Nuevo paquete' }).click();
  await page.getByTestId('iptv-pkg-name').fill('Hogar');
  await page.getByRole('dialog').getByText('Básico').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('iptv-packages').locator('li').first().waitFor();
  check('a package is created', /Hogar[\s\S]*2 canales/.test(await page.getByTestId('iptv-packages').innerText()));

  // Subscriber: the username comes from the name and the access data is shown once.
  await page.getByRole('tab', { name: 'Abonados' }).click();
  await page.getByRole('button', { name: 'Nuevo abonado' }).click();
  await page.getByTestId('iptv-sub-name').fill('María López');
  check('the username is suggested from the name', (await page.getByTestId('iptv-sub-user').inputValue()) === 'maria.lopez');
  const pass = await page.getByTestId('iptv-sub-pass').inputValue();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('iptv-access').waitFor();
  const access = await page.getByTestId('iptv-access').innerText();
  check('access data shows server, user and M3U', access.includes(`http://127.0.0.1:${PORT}`) && access.includes('maria.lopez') && access.includes('get.php'));
  await page.keyboard.press('Escape');
  await page.getByTestId('iptv-sub-maria.lopez').waitFor();

  // A player logs in on the listener and sees the package's channels.
  const info = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}`);
  check('Xtream login works with the panel credentials', info.user_info?.auth === 1 && info.user_info?.status === 'Active');
  const streams = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}&action=get_live_streams`);
  check('the lineup is the package', Array.isArray(streams) && streams.length === 2 && streams.some((s) => s.name === 'Noticias 24'));
  const cats = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}&action=get_live_categories`);
  check('categories reach the player', cats.some((c) => c.category_name === 'Noticias'));

  // Cut the subscriber from the panel: the player gets no channels.
  await page.getByRole('button', { name: 'Editar: maria.lopez' }).click();
  await page.getByRole('dialog').getByRole('button', { name: /Activo/ }).first().click();
  await page.getByRole('option', { name: 'En corte' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.waitForFunction(() => /En corte/.test(document.querySelector('[data-testid="iptv-sub-maria.lopez"]')?.textContent || ''));
  const cut = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}&action=get_live_streams`);
  check('a cut subscriber gets no channels', Array.isArray(cut) && cut.length === 0);

  // Migration from a CSV, simulated first.
  await page.getByRole('tab', { name: 'Migrar' }).click();
  await page.getByTestId('iptv-import-text').fill('username,password,exp_date,max_connections,bouquets,enabled,notes\ncliente.viejo,clave-vieja,0,2,1,1,del panel anterior\n');
  await page.getByRole('button', { name: 'Simular' }).click();
  await page.getByTestId('iptv-import-report').waitFor();
  check('the dry run reports the lines', /Simulación[\s\S]*1 lines/.test(await page.getByTestId('iptv-import-report').innerText()));
  await page.getByRole('button', { name: 'Migrar', exact: true }).last().click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Migrar' }).click();
  await page.waitForSelector('text=Migración terminada');
  const old = await xtream('/player_api.php?username=cliente.viejo&password=clave-vieja');
  check('a migrated line logs in with its old password', old.user_info?.auth === 1 && old.user_info?.max_connections === '2');

  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

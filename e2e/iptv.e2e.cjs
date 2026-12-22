// IPTV module against a real Full agent with the panel embedded, and its subscriber listener.
// NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 NODO_IPTV_PORT=9985 node e2e/iptv.e2e.cjs
// The agent needs a few services first (any input; they need not run).
const { chromium } = require('playwright');
const { section, reachable } = require('./lib.cjs');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9984/';
const TOKEN = process.env.NODO_AGENT_TOKEN || 'tok123';
const PORT = process.env.NODO_IPTV_PORT || '9985';
const IPTV = `http://127.0.0.1:${PORT}`;
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const xtream = async (path) => (await fetch(IPTV + path)).json();
// IPTV is three areas (Abonados, Equipos, Canales y paquetes) with their own tabs: go to a tab by its address.
const TAB_IDS = { Abonados: 'subscribers', Equipos: 'devices', Paquetes: 'packages', Bouquets: 'bouquets', Canales: 'channels', 'Categorías': 'categories', 'En línea': 'sessions', Migrar: 'import', Ajustes: 'settings' };
const iptvTab = async (page, name) => { await page.evaluate((id) => { location.hash = '#/iptv/' + id; }, TAB_IDS[name]); await page.waitForTimeout(150); };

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

  await page.locator('a[href="#/iptv/subscribers"]').first().click(); // the menu opens each IPTV area by its own address
  await page.waitForSelector('h1:has-text("Abonados")');
  await page.getByTestId('iptv-summary').waitFor();
  check('the page says the listener is off', (await page.getByText('El servidor de abonados está apagado').count()) === 1);

  // Settings: turn the listener on.
  await iptvTab(page, 'Ajustes');
  await page.getByTestId('iptv-listen').fill(`127.0.0.1:${PORT}`);
  await page.getByRole('button', { name: 'Guardar', exact: true }).click();
  await page.waitForSelector(`text=Servidor de abonados en http://127.0.0.1:${PORT}`, { timeout: 5000 });
  check('the listener starts from the panel', true);
  await reachable(IPTV + '/player_api.php');

  // Argos secrets are shown once.
  await section(page, 'Argos'); // every block of the settings is a part of its own
  await page.getByRole('button', { name: 'Generar token y secreto' }).click();
  await page.waitForSelector('text=No se vuelven a mostrar');
  const token = await page.getByTestId('iptv-argos-Token').innerText();
  check('Argos token shown once', token.length >= 40);
  const cfg = await page.evaluate(async () => (await fetch('/api/v1/iptv/config', { headers: { Authorization: 'Bearer ' + (localStorage.getItem('x') || '') } })).status);
  check('config is not readable without a session', cfg === 401);

  // Categories.
  await iptvTab(page, 'Categorías');
  await page.getByTestId('iptv-cat-name').fill('Noticias');
  await page.getByRole('button', { name: 'Agregar' }).click();
  await page.getByTestId('iptv-categories').locator('li').first().waitFor();
  check('a category is created', (await page.getByTestId('iptv-categories').locator('li').count()) === 1);

  // Channels: put Noticias 24 in the category.
  await iptvTab(page, 'Canales');
  await page.getByTestId('iptv-channels').waitFor();
  check('services are listed as channels with stream ids', /Noticias 24/.test(await page.getByTestId('iptv-channels').innerText()));
  await page.getByRole('button', { name: 'Editar canal: Noticias 24' }).click();
  await page.getByRole('dialog').getByRole('button', { name: /Sin categoría/ }).click();
  await page.getByRole('option', { name: 'Noticias' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.waitForFunction(() => /Noticias 24[\s\S]*Noticias/.test(document.querySelector('[data-testid="iptv-channels"]')?.textContent || ''));
  check('a channel gets a category', true);

  // Bouquet with two channels.
  await iptvTab(page, 'Bouquets');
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
  await iptvTab(page, 'Paquetes');
  await page.getByRole('button', { name: 'Nuevo paquete' }).click();
  await page.getByTestId('iptv-pkg-name').fill('Hogar');
  await page.getByRole('dialog').getByRole('button', { name: 'Bouquets', exact: true }).click(); // the form shows one part at a time
  await page.getByRole('dialog').getByText('Básico').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('iptv-packages').locator('li').first().waitFor();
  check('a package is created', /Hogar[\s\S]*2\s+canales/.test(await page.getByTestId('iptv-packages').innerText()));

  // Subscriber: the username comes from the name and the access data is shown once.
  await iptvTab(page, 'Abonados');
  await page.getByRole('button', { name: 'Nuevo abonado' }).first().click(); // an empty list offers it twice
  await page.getByTestId('iptv-sub-name').fill('María López');
  const step = (name) => page.getByRole('dialog').getByRole('button', { name, exact: true }).click(); // the form shows one part at a time
  await step('Acceso a la TV');
  check('the username is suggested from the name', (await page.getByTestId('iptv-sub-user').inputValue()) === 'maria.lopez');
  const pass = await page.getByTestId('iptv-sub-pass').inputValue();
  await step('Red y reproducción');
  const defaults = page.getByTestId('iptv-sub-defaults');
  await defaults.getByRole('button', { name: /Entrega principal/ }).click();
  await page.getByRole('option', { name: 'HTTP (MPEG-TS)' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('iptv-access').waitFor();
  {
    const r = await page.evaluate(async () => (await fetch('/api/v1/iptv/subscribers?q=maria.lopez', { headers: { Authorization: 'Bearer tok123' } })).json());
    const s = (r.subscribers || r.items || r || [])[0] || {};
    check('the account keeps the delivery for its new devices', s.deviceDefaults && s.deviceDefaults.delivery === 'http-ts', JSON.stringify(s.deviceDefaults));
  }
  const access = await page.getByTestId('iptv-access').innerText();
  check('access data shows server, user and M3U', access.includes(`http://127.0.0.1:${PORT}`) && access.includes('maria.lopez') && access.includes('get.php'));
  await page.keyboard.press('Escape');
  await page.getByTestId('iptv-sub-maria.lopez').waitFor();

  // Linking to Argos needs the outgoing connection: without it the dialog says so and nothing changes.
  await page.getByRole('button', { name: 'Más acciones: maria.lopez' }).click(); // the less used actions are in the row's menu
  await page.getByRole('menuitem', { name: 'Vincular a Argos' }).click();
  const ldlg = page.getByRole('dialog', { name: /Vincular María López a Argos/ });
  await ldlg.getByRole('textbox', { name: 'Servicio en Argos' }).fill('srv-100');
  await ldlg.getByRole('button', { name: 'Vincular' }).click();
  await ldlg.getByText(/does not know how to call Argos/).waitFor({ timeout: 5000 });
  check('linking without the Argos connection is refused in the dialog', true);
  await page.keyboard.press('Escape');

  // A player logs in on the listener and sees the package's channels.
  const info = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}`);
  check('Xtream login works with the panel credentials', info.user_info?.auth === 1 && info.user_info?.status === 'Active');
  const streams = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}&action=get_live_streams`);
  check('the lineup is the package', Array.isArray(streams) && streams.length === 2 && streams.some((s) => s.name === 'Noticias 24'));
  const cats = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}&action=get_live_categories`);
  check('categories reach the player', cats.some((c) => c.category_name === 'Noticias'));

  // Cut the subscriber from the panel: the player gets no channels.
  await page.getByRole('button', { name: 'Editar: maria.lopez' }).click();
  await step('Servicio');
  await page.getByRole('dialog').getByRole('button', { name: /Activo/ }).first().click();
  await page.getByRole('option', { name: 'En corte' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.waitForFunction(() => /En corte/.test(document.querySelector('[data-testid="iptv-sub-maria.lopez"]')?.textContent || ''));
  const cut = await xtream(`/player_api.php?username=maria.lopez&password=${encodeURIComponent(pass)}&action=get_live_streams`);
  check('a cut subscriber gets no channels', Array.isArray(cut) && cut.length === 0);

  // Migration from a CSV, simulated first.
  await iptvTab(page, 'Migrar');
  await page.getByTestId('iptv-import-text').fill('username,password,exp_date,max_connections,bouquets,enabled,notes\ncliente.viejo,clave-vieja,0,2,1,1,del panel anterior\n');
  await page.getByRole('button', { name: 'Simular' }).click();
  await page.getByTestId('iptv-import-report').waitFor();
  check('the dry run reports the lines', /Simulación[\s\S]*1 lines/.test(await page.getByTestId('iptv-import-report').innerText()));
  await page.getByRole('button', { name: 'Migrar', exact: true }).last().click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Migrar' }).click();
  await page.waitForSelector('text=Migración terminada');
  const old = await xtream('/player_api.php?username=cliente.viejo&password=clave-vieja');
  check('a migrated line logs in with its old password', old.user_info?.auth === 1 && old.user_info?.max_connections === '2');

  // Devices: the app registers, waits with its code, the operator enables it, and it gets its lineup.
  const app = async (method, path, body, tok) => {
    const r = await fetch(IPTV + path, { method, headers: { 'Content-Type': 'application/json', ...(tok ? { Authorization: 'Bearer ' + tok } : {}) }, body: body ? JSON.stringify(body) : undefined });
    return { status: r.status, headers: r.headers, body: r.status === 204 || r.status === 304 ? null : await r.json() };
  };
  const site = await app('GET', '/nodo/v1/sitio');
  check('the site descriptor is signed', site.status === 200 && site.body.api === '/nodo/v1' && (site.headers.get('x-nodo-signature') || '').length > 40);
  const reg = await app('POST', '/nodo/v1/equipos', { mac: 'aa:bb:cc:10:20:30', kind: 'android_tv', model: 'Caja X', tests: { multicast: false, 'http-ts': true, hls: true } });
  check('a device registers and waits with a code', reg.status === 201 && reg.body.state === 'pendiente' && /^[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(reg.body.code));
  await iptvTab(page, 'Equipos');
  await page.waitForFunction((code) => (document.querySelector('[data-testid="iptv-dev-waiting"]')?.textContent || '').includes(code), reg.body.code, { timeout: 8000 });
  check('the waiting device shows its code, MAC and tests', /AA:BB:CC:10:20:30[\s\S]*HTTP \(MPEG-TS\)/.test(await page.getByTestId('iptv-dev-waiting').innerText()));
  await page.getByTestId('iptv-dev-waiting').getByRole('button', { name: 'Habilitar y enviar' }).click();
  const ddlg = page.getByRole('dialog', { name: /Habilitar equipo/ });
  await page.getByTestId('iptv-dev-sub-search').fill('cliente');
  await ddlg.getByRole('button', { name: /Elige el abonado/ }).click();
  await page.getByRole('option', { name: 'cliente.viejo' }).click();
  await page.getByTestId('iptv-dev-label').fill('Sala');
  check('the delivery offers only what the device passed', !(await ddlg.innerText()).includes('Multicast (UDP)'));
  await page.getByTestId('iptv-dev-save').click();
  await page.waitForFunction(() => /Sala[\s\S]*cliente\.viejo/.test(document.querySelector('[data-testid="iptv-dev-enabled"]')?.textContent || ''), null, { timeout: 5000 });
  const st = await app('GET', '/nodo/v1/equipo', null, reg.body.token);
  check('the device gets its configuration', st.body.state === 'habilitado' && st.body.config?.delivery === 'http-ts' && st.body.config?.label === 'Sala');
  const lineup = await app('GET', '/nodo/v1/canales', null, reg.body.token);
  const url = lineup.body.channels?.[0]?.deliveries?.find((d) => d.type === 'http-ts')?.url || '';
  // Playback URLs carry an expiring ticket, never the device token (a leaked URL must not be a lasting credential).
  check('the device lineup has stream URLs with a ticket, not its token', lineup.body.channels?.length > 0 && /\/nodo\/v1\/live\/[^/]+\/\d+\.ts$/.test(url) && !url.includes(reg.body.token), url);
  const copy = await app('POST', '/nodo/v1/equipos', { mac: 'AA-BB-CC-10-20-30' });
  check('a copied MAC is refused', copy.status === 409);

  // A batch of boxes preset by MAC enables itself on first contact.
  await page.getByRole('button', { name: 'Preasignar MAC' }).click();
  await page.getByTestId('iptv-preset-csv').fill('mac,usuario,nombre\naa:bb:cc:10:20:31,cliente.viejo,Hab. 204\n');
  await page.getByRole('dialog').getByRole('button', { name: 'Importar' }).click();
  await page.waitForFunction(() => /Hab\. 204[\s\S]*Preasignado/.test(document.querySelector('[data-testid="iptv-dev-enabled"]')?.textContent || ''), null, { timeout: 5000 });
  const preset = await app('POST', '/nodo/v1/equipos', { mac: 'aa:bb:cc:10:20:31', kind: 'android_tv' });
  check('a preset box enables itself', preset.status === 201 && preset.body.state === 'habilitado' && preset.body.config?.label === 'Hab. 204');

  // Removing a device revokes its token.
  await page.getByRole('button', { name: 'Más acciones: Sala' }).click();
  await page.getByRole('menuitem', { name: 'Quitar equipo' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Quitar equipo' }).click();
  await page.waitForFunction(() => !/Sala/.test(document.querySelector('[data-testid="iptv-dev-enabled"]')?.textContent || ''), null, { timeout: 5000 });
  check('a removed device loses access', (await app('GET', '/nodo/v1/equipo', null, reg.body.token)).status === 401);
  // A hotel: its TVs register from its network, wait in the hotel and get a room.
  await iptvTab(page, 'Abonados');
  await page.getByRole('button', { name: 'Nuevo abonado' }).first().click(); // an empty list offers it twice
  await page.getByTestId('iptv-sub-name').fill('Hotel Sol');
  await page.getByRole('dialog').getByRole('button', { name: /Tipo/ }).click();
  await page.getByRole('option', { name: /Sitio/ }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Guardar' }).click();
  await page.getByTestId('iptv-access').waitFor();
  await page.keyboard.press('Escape');
  await page.getByTestId('iptv-sub-hotel.sol').waitFor();
  await iptvTab(page, 'Equipos');
  await page.getByRole('button', { name: /Todos los equipos/ }).click();
  await page.getByRole('option', { name: 'Hotel Sol' }).click();
  await page.getByTestId('iptv-site').waitFor();
  await page.getByTestId('iptv-site-nets').fill('127.0.0.0/8');
  await page.getByTestId('iptv-site-welcome').fill('Bienvenido al Hotel Sol');
  await page.getByTestId('iptv-site-save').click();
  await page.waitForSelector('text=Guardado');
  const room = await app('POST', '/nodo/v1/equipos', { mac: 'aa:bb:cc:50:00:01', kind: 'android_tv', tests: { 'http-ts': true, hls: true } });
  check('a TV from the hotel network waits in the hotel', room.status === 201 && room.body.state === 'pendiente');
  await page.waitForFunction((code) => (document.querySelector('[data-testid="iptv-dev-waiting"]')?.textContent || '').includes(code), room.body.code, { timeout: 8000 });
  await page.getByTestId('iptv-dev-waiting').getByRole('button', { name: 'Habilitar y enviar' }).click();
  await page.getByTestId('iptv-dev-room').fill('204');
  await page.getByTestId('iptv-dev-save').click();
  await page.waitForFunction(() => /204/.test(document.querySelector('[data-testid="iptv-rooms"]')?.textContent || ''), null, { timeout: 5000 });
  check('the room shows in the hotel grid', true);
  const rs = await app('GET', '/nodo/v1/equipo', null, room.body.token);
  check('the TV knows its room and the welcome', rs.body.config?.room === '204' && rs.body.config?.welcome === 'Bienvenido al Hotel Sol' && rs.body.account?.kind === 'sitio');

  await iptvTab(page, 'Ajustes');
  await section(page, 'App de Nodo');
  check('settings show the site public key', (await page.getByTestId('iptv-site-key').innerText()).length >= 40);
  await section(page, 'Argos');
  check('the reconciliation card says it never ran', /Todavía no se ha conciliado/.test(await page.getByTestId('iptv-sync').innerText()));
  check('the Argos notice queue shows it is not connected yet', /faltan su URL, el token y el secreto de salida[\s\S]*En cola: 0/.test(await page.getByTestId('iptv-outbox').innerText()));

  // Wireless subscribers: devices from those networks are marked and get unicast.
  await section(page, 'App de Nodo');
  await page.getByTestId('iptv-wireless-nets').fill('127.0.0.0/8');
  await page.getByRole('button', { name: 'Guardar', exact: true }).last().click();
  await page.waitForSelector('text=Guardado');
  const radio = await app('POST', '/nodo/v1/equipos', { mac: 'aa:bb:cc:60:00:01', kind: 'android_tv', tests: { multicast: true, 'http-ts': true, hls: true } });
  await iptvTab(page, 'Equipos');
  await page.waitForFunction((code) => (document.querySelector('[data-testid="iptv-dev-waiting"]')?.textContent || '').includes(code), radio.body.code, { timeout: 8000 });
  const card = page.getByTestId('iptv-dev-waiting').locator('li', { hasText: radio.body.code });
  check('a device on a wireless network is marked', /Inalámbrico/.test(await card.innerText()));
  await card.getByRole('button', { name: 'Habilitar y enviar' }).click();
  await page.getByTestId('iptv-dev-sub-search').fill('cliente');
  await page.getByRole('dialog', { name: /Habilitar equipo/ }).getByRole('button', { name: /Elige el abonado/ }).click();
  await page.getByRole('option', { name: 'cliente.viejo' }).click();
  check('the wireless device starts on HTTP-TS', /HTTP \(MPEG-TS\)/.test(await page.getByRole('dialog', { name: /Habilitar equipo/ }).getByRole('button', { name: /Entrega principal/ }).innerText()));
  await page.getByTestId('iptv-dev-save').click();
  await page.waitForSelector('text=Guardado');
  const rst = await app('GET', '/nodo/v1/equipo', null, radio.body.token);
  check('the app is told it is on a wireless link', rst.body.config?.link === 'inalambrico' && rst.body.config?.delivery === 'http-ts');

  // The OLT: a package's groups as ranges for its IGMP profile.
  const admin = (method, path, body) => fetch(URL.replace(/\/$/, '') + path, { method, headers: { Authorization: 'Bearer ' + TOKEN, 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  await iptvTab(page, 'Paquetes');
  await page.getByRole('button', { name: 'Más acciones: Hogar' }).click();
  await page.getByRole('menuitem', { name: 'Grupos para la OLT' }).click();
  await page.getByTestId('iptv-olt').waitFor();
  check('a package without multicast says so', /Ningún canal de este paquete tiene grupo multicast/.test(await page.getByTestId('iptv-olt').innerText()));
  await page.keyboard.press('Escape');
  await admin('PUT', '/api/v1/multicast', { range: '239.10.0.0/24', port: 1234, ttl: 4 });
  await admin('POST', '/api/v1/multicast/all', { on: true });
  await page.getByRole('button', { name: 'Más acciones: Hogar' }).click();
  await page.getByRole('menuitem', { name: 'Grupos para la OLT' }).click();
  await page.getByTestId('iptv-olt-ranges').waitFor({ timeout: 5000 });
  const ranges = await page.getByTestId('iptv-olt-ranges').innerText();
  check('the package groups come as ranges for the OLT', /^239\.10\.0\.\d+(-239\.10\.0\.\d+)?/.test(ranges.trim()) && /Canal Local HD[\s\S]*udp:\/\/239\.10\.0\.\d+:1234/.test(await page.getByTestId('iptv-olt').innerText()), ranges);
  check('the OLT dialog gives the max groups per ONT', /Máximo de grupos a la vez por ONT: \d+/.test(await page.getByTestId('iptv-olt-max').innerText()));
  await page.keyboard.press('Escape');

  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

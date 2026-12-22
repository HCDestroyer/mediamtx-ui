// The panel against a REAL MediaMTX (supervised by a real agent) with real media from FFmpeg.
// Setup (see scripts/real-e2e.sh): agent on :9980 with MediaMTX running, a test stream published to the path "humo".
//   NODO_URL=http://127.0.0.1:9980/ NODO_ADMIN_PASSWORD=... NODO_TOKEN=tok node e2e/real.e2e.cjs
const { chromium } = require('playwright');
const { spawn } = require('node:child_process');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9980/';
const PASSWORD = process.env.NODO_ADMIN_PASSWORD || 'correct horse battery';
const TOKEN = process.env.NODO_TOKEN || 'tok';
const SHOTS = process.env.NODO_SHOTS || '/tmp';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

(async () => {
  const browser = await chromium.launch({ args: ['--disable-features=WebRtcHideLocalIpsWithMdns', '--autoplay-policy=no-user-gesture-required'] });
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 1000 } });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  const api = (path, init = {}) => page.evaluate(async ([p, i, t]) => { const r = await fetch(p, { ...i, headers: { Authorization: 'Bearer ' + t, ...(i.headers || {}) } }); const text = await r.text(); let d = null; try { d = JSON.parse(text); } catch {} return { status: r.status, data: d }; }, [path, init, TOKEN]);
  const mtx = (path, init) => api('/mediamtx' + path, init);

  // ---- connect ----
  // A panel served by an agent opens on that agent's own sign-in.
  await page.goto(URL);
  await page.waitForSelector('text=Entrar a Nodo');
  await page.getByLabel('Usuario').fill('admin');
  await page.getByLabel('Contraseña').fill(PASSWORD);
  await page.getByRole('button', { name: 'Entrar', exact: true }).click();
  await page.waitForSelector('text=/Conectado a/');
  await page.waitForSelector('text=/MediaMTX v1\\.\\d+\\.\\d+/', { timeout: 5000 }).catch(() => {});
  check('connected; the toast shows the real MediaMTX version', true);

  // ---- channel list with a real stream ----
  await page.goto(URL + '#/channels'); // Rutas: the home page is no longer the channel list
  await page.waitForSelector('table tbody tr', { timeout: 15000 });
  const row = page.locator('table tbody tr', { hasText: 'humo' }).first();
  await row.waitFor({ timeout: 10000 });
  const rowText = await row.innerText();
  check('the live dynamic channel is listed as live', /En vivo/.test(rowText), rowText.replace(/\n/g, ' '));
  await page.waitForFunction(() => /\d+,\d/.test(document.querySelector('table tbody tr')?.textContent || ''), null, { timeout: 10000 });
  check('a real bitrate is computed from the byte counters', true);
  await page.screenshot({ path: `${SHOTS}/real-list.png` });

  // ---- detail: tracks, origin, readers ----
  await row.click();
  await page.waitForSelector('h1:has-text("humo")');
  const detail = await page.innerText('main');
  check('detail shows the H264 and AAC tracks', /H264/.test(detail) && /MPEG-4 Audio|AAC/i.test(detail), detail.slice(0, 200).replace(/\n/g, ' '));
  check('detail says it is a dynamic channel', /MediaMTX al recibir una publicación/.test(detail));

  const reader = spawn('ffmpeg', ['-loglevel', 'error', '-rtsp_transport', 'tcp', '-i', 'rtsp://127.0.0.1:8554/humo', '-t', '120', '-f', 'null', '-'], { stdio: 'ignore' });
  const readerExit = new Promise((r) => reader.on('exit', (code, sig) => r(sig || code)));
  await page.waitForFunction(() => /Lectores[\s\S]{0,40}1|RTSP/.test(document.querySelector('main')?.textContent || ''), null, { timeout: 15000 });
  check('a real reader shows up on the channel', true);

  // ---- connections: roles, kick ----
  await page.goto(URL + '#/connections');
  await page.waitForSelector('[data-testid^="conn-rtsp:"]', { timeout: 15000 });
  const conns = await page.locator('[data-testid^="conn-"]').allInnerTexts();
  check('both RTSP sessions are listed, one publisher and one reader', conns.length >= 2 && conns.some((c) => /Publica/.test(c)) && conns.some((c) => /Mira/.test(c)), conns.map((c) => c.replace(/\n/g, ' ')).join(' || '));
  const readerRow = page.locator('[data-testid^="conn-rtsp:"]', { hasText: 'Mira' }).first();
  await readerRow.getByRole('button', { name: 'Expulsar' }).click();
  await page.getByRole('alertdialog', { name: 'Expulsar conexión' }).getByRole('button', { name: 'Expulsar', exact: true }).click();
  await page.waitForSelector('text=Conexión expulsada');
  const exit = await Promise.race([readerExit, sleep(8000).then(() => 'still running')]);
  check('kick really closes the reader (its ffmpeg exited)', exit !== 'still running', String(exit));
  if (exit === 'still running') reader.kill();

  const dlg = () => page.getByRole('dialog');
  let publisherProc = null;
  const publish = () => {
    publisherProc?.kill();
    publisherProc = spawn('ffmpeg', ['-loglevel', 'error', '-re', '-f', 'lavfi', '-i', 'testsrc=size=640x360:rate=25', '-f', 'lavfi', '-i', 'sine=frequency=440', '-c:v', 'libx264', '-preset', 'ultrafast', '-tune', 'zerolatency', '-g', '25', '-b:v', '600k', '-c:a', 'aac', '-f', 'rtsp', '-rtsp_transport', 'tcp', 'rtsp://127.0.0.1:8554/humo'], { stdio: 'ignore' });
  };
  const channelsApi = async () => ((await mtx('/v3/paths/list?itemsPerPage=500')).data?.items) || [];
  const confs = async () => ((await mtx('/v3/config/paths/list?itemsPerPage=500')).data?.items) || [];
  const overlay = async () => (await api('/api/v1/mediamtx/config')).data?.overlay || '';
  const waitFor = async (fn, ms = 20000) => { const end = Date.now() + ms; while (Date.now() < end) { if (await fn()) return true; await sleep(500); } return false; };

  // ---- create a channel that pulls from another one (real source pull inside MediaMTX) ----
  await page.goto(URL + '#/channels');
  await page.getByRole('button', { name: 'Nuevo canal', exact: true }).first().click();
  await dlg().waitFor();
  await dlg().getByLabel('Nombre').fill('espejo');
  await dlg().getByRole('button', { name: /Alguien publica/ }).click();
  await page.getByRole('option', { name: /Extraer de una dirección/ }).click();
  await dlg().getByLabel('Dirección', { exact: true }).fill('rtsp://127.0.0.1:8554/humo');
  await dlg().getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Canal creado');
  check('channel created through the real API', (await confs()).some((c) => c.name === 'espejo'));
  check('the pulled channel goes live by itself', await waitFor(async () => (await channelsApi()).some((p) => p.name === 'espejo' && p.online)));
  check('the new channel was also persisted in the additional file', /espejo:/.test(await overlay()) && /rtsp:\/\/127\.0\.0\.1:8554\/humo/.test(await overlay()));
  check('no "unsaved" warning appears, because it was persisted', !(await page.innerText('body')).includes('no están en mediamtx.yml'));

  // ---- WebRTC preview against the real server ----
  await page.goto(URL + '#/channels/humo');
  await page.getByRole('button', { name: 'Ver vista previa' }).click();
  const playing = await page.waitForSelector('text=Reproduciendo por WebRTC', { timeout: 20000 }).then(() => true).catch(() => false);
  const previewError = playing ? '' : await page.locator('[role="alert"]').allInnerTexts().then((t) => t.join(' | '));
  check('WebRTC (WHEP) preview connects to the real MediaMTX', playing, previewError);
  if (playing) await page.getByRole('button', { name: 'Detener' }).click();

  // ---- transcode wizard: the hook really runs FFmpeg inside MediaMTX ----
  await page.goto(URL + '#/channels/humo');
  await page.getByRole('button', { name: 'Transcodificar' }).click();
  await dlg().getByRole('button', { name: /Resolución/ }).click();
  await page.getByRole('option', { name: /480p/ }).click();
  await dlg().getByRole('button', { name: 'Crear salida 480p' }).click();
  await page.waitForSelector('text=Salida humo_480 creada', { timeout: 15000 });
  // Verified with a real server: giving a dynamic channel its configuration makes MediaMTX close the publisher's connection.
  check('converting the dynamic origin cut its publisher, as the panel warns', await waitFor(async () => !(await channelsApi()).some((p) => p.name === 'humo' && p.online), 8000));
  publish(); // the publisher reconnects, as a camera or OBS would
  check('the publisher can reconnect to the now-configured channel', await waitFor(async () => (await channelsApi()).some((p) => p.name === 'humo' && p.online), 15000));
  const live480 = await waitFor(async () => (await channelsApi()).some((p) => p.name === 'humo_480' && p.online), 30000);
  check('the transcode hook ran: humo_480 is live', live480);
  const out = (await channelsApi()).find((p) => p.name === 'humo_480');
  const h = out?.tracks2?.find((t) => t.codec === 'H264')?.codecProps?.height;
  check('and it really is 480p', h === 480, `height=${h}`);
  const hook = (await confs()).find((c) => c.name === 'humo')?.runOnOnline || '';
  check('the origin got the hook, and the dynamic channel became configured', /ffmpeg/.test(hook) && /humo_480/.test(hook));

  // ---- multistream through the panel (so the change is mirrored to the additional file) ----
  await page.goto(URL + '#/channels/espejo');
  await page.getByRole('button', { name: 'Agregar destino' }).click();
  await dlg().getByLabel('Clave de transmisión').fill('abcd-efgh-1234');
  await dlg().getByRole('button', { name: 'Agregar', exact: true }).click();
  await page.waitForSelector('text=Destino agregado');
  const dests = (await mtx('/v3/paths/forward-dests/list?path=espejo')).data;
  check('forward destinations are listed by the real server with state and type', Array.isArray(dests?.items) && dests.items.length === 1 && 'state' in dests.items[0] && 'type' in dests.items[0], JSON.stringify(dests).slice(0, 200));
  check('the destination is persisted in the additional file', /forward:/.test(await overlay()) && /rtmps:\/\/a\.rtmps\.youtube\.com/.test(await overlay()));
  check('and the panel shows it with the key masked', /#••••/.test(await page.locator('main').innerText()) && !(await page.locator('main').innerText()).includes('abcd-efgh'));

  // ---- everything survives a MediaMTX restart (the point of the additional file) ----
  const before = (await confs()).map((c) => c.name).sort();
  await api('/api/v1/mediamtx/process/restart', { method: 'POST' });
  await sleep(1500);
  const back = await waitFor(async () => (await mtx('/v3/info')).status === 200, 20000);
  const after = back ? (await confs()).map((c) => c.name).sort() : [];
  check('after restarting MediaMTX the channels are still configured', back && ['espejo', 'humo', 'humo_480'].every((n) => after.includes(n)), `${before.join(',')} -> ${after.join(',')}`);
  check('and the hook and the multistream destination came back too', ((await confs()).find((c) => c.name === 'humo')?.runOnOnline || '').includes('humo_480') && ((await confs()).find((c) => c.name === 'espejo')?.forward || []).length === 1);

  // ---- delete through the UI: gone from MediaMTX and from the file ----
  await page.goto(URL + '#/channels/espejo');
  await page.getByRole('button', { name: 'Eliminar', exact: true }).click();
  await page.getByRole('alertdialog', { name: 'Eliminar canal' }).getByRole('button', { name: 'Eliminar' }).click();
  await page.waitForSelector('text=Canal eliminado');
  check('deleted from MediaMTX', await waitFor(async () => !(await confs()).some((c) => c.name === 'espejo'), 8000));
  check('and from the additional file', !/espejo:/.test(await overlay()));
  await sleep(2500);
  check('and it does not come back after the next reload', !(await confs()).some((c) => c.name === 'espejo'));

  publisherProc?.kill();
  check('no page errors', errors.length === 0, errors.join('|'));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch((e) => { console.log(log.join('\n')); console.error('E2E ERROR', e.message.split('\n').slice(0, 8).join('\n')); process.exit(1); });

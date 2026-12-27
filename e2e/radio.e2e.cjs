// Nodo Radio against a real «Radio» agent that the test starts with an empty data directory (demo mode: no license).
// A station is made from the form, a booth goes on the air (FFmpeg as an Icecast source, when FFmpeg is installed),
// the guide gives the booth's details, an output and a relay are added, the license card shows the demo, the demo
// stops a second station. Then the public page, the recordings, HLS, the waiting audios, the alerts, the audience and the
// booths' installer; the pages fit a phone, and the station is removed.
// NODO_RADIO_BIN=/path/to/nodo-agent-radio node e2e/radio.e2e.cjs   (build: go build ./cmd/nodo-radio)
const { chromium } = require('playwright');
const { spawn, spawnSync } = require('child_process');
const fs = require('fs');
const http = require('http');
const os = require('os');
const path = require('path');
const BIN = process.env.NODO_RADIO_BIN || '/tmp/nodo-radio';
const PORT = process.env.NODO_PORT || '9987';
const RADIO = Number(process.env.NODO_RADIO_PORT || '18000');
const URL = `http://127.0.0.1:${PORT}/`;
const PASSWORD = 'correct horse battery'; // test value for a throwaway agent
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
// installer is the least of a Windows program that says it is the booth's installer, version 9.8.7.
const installer = () => {
  const utf16 = (s) => { const b = Buffer.from(s + '\0', 'utf16le'); return Buffer.concat([b, Buffer.alloc((4 - (b.length % 4)) % 4)]); };
  const next = Buffer.from([0x44, 0, 9, 0, 1, 0]);
  const rsrc = Buffer.concat(['FileDescription', 'Instalador de Nodo Radio Cabina', 'ProductVersion', '9.8.7'].flatMap((s, i) => (i % 2 ? [utf16(s), next] : [utf16(s)])));
  const at = 64 + 4 + 20 + 40;
  const b = Buffer.alloc(at); b.write('MZ'); b.writeUInt32LE(64, 0x3c); b.write('PE\0\0', 64, 'latin1');
  b.writeUInt16LE(1, 70); // one section, no optional header
  b.write('.rsrc', 88); b.writeUInt32LE(rsrc.length, 96); b.writeUInt32LE(rsrc.length, 104); b.writeUInt32LE(at, 108);
  return Buffer.concat([b, rsrc]);
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const hasFFmpeg = spawnSync('ffmpeg', ['-hide_banner', '-version'], { stdio: 'ignore' }).status === 0;

async function until(what, cond, ms = 15000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(200)) {
    if (await cond().catch(() => false)) return true;
  }
  throw new Error(`timed out: ${what}`);
}

(async () => {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), 'nodo-radio-'));
  const agent = spawn(BIN, ['-listen', `127.0.0.1:${PORT}`, '-data', data], { stdio: 'ignore' });
  let booth = null;
  const alerts = [];
  const hook = http.createServer((q, r) => { let b = ''; q.on('data', (d) => { b += d; }); q.on('end', () => { alerts.push(b); r.end('ok'); }); });
  const stop = () => { if (booth) booth.kill(); agent.kill(); hook.close(); };
  try {
    let token = '';
    await until('the agent token', async () => { token = fs.readFileSync(path.join(data, 'token'), 'utf8').trim(); return token !== ''; });
    await until('the agent', () => fetch(URL).then((r) => r.ok));
    const api = (method, p, body) => fetch(URL + 'api/v1/' + p, {
      method, headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined,
    }).then(async (r) => ({ status: r.status, body: await r.json().catch(() => null) }));
    // Ports out of the way of a real radio on this machine.
    const { body: cur } = await api('GET', 'radio/settings');
    const put = await api('PUT', 'radio/settings', { port: RADIO, shoutcastPort: -1, burstMs: cur.burstMs, metaInt: cur.metaInt, maxListeners: 0, srtPort: 0 });
    if (put.status !== 200) throw new Error(`radio settings: ${put.status} ${JSON.stringify(put.body)}`);
    await until('the radio port', () => fetch(`http://127.0.0.1:${RADIO}/status-json.xsl`).then((r) => r.ok));
    await api('POST', 'auth/setup', { username: 'admin', password: PASSWORD });

    const browser = await chromium.launch();
    const page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
    const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
    await page.goto(URL);
    await page.waitForSelector('text=Entrar a Nodo');
    check('the sign-in shows the Nodo Radio brand', (await page.title()) === 'Nodo Radio' && /favicon-radio/.test(await page.locator('link[rel=icon]').getAttribute('href')) && await page.getByRole('heading', { name: 'Entrar a Nodo Radio' }).isVisible());
    await page.getByLabel('Contraseña').fill(PASSWORD);
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await page.getByTestId('radio-home').waitFor({ timeout: 15000 });
    check('the Radio edition opens on the radio home', true);
    check('and the menu and the tab carry its name', /^Nodo Radio/.test(await page.getByTestId('sidebar').innerText()) && /Nodo Radio$/.test(await page.title()));

    await page.goto(URL + '#/radio/stations');
    await page.getByTestId('radio-license-banner').waitFor();
    check('without a license the stations say it is a demo', /Modo demo/.test(await page.getByTestId('radio-license-banner').innerText()));

    // A station from the form: the mount point comes from the name.
    await page.getByTestId('radio-add').first().click();
    await page.getByTestId('radio-form-name').fill('Radio Prueba');
    await page.getByTestId('radio-form-save').click();
    await page.getByTestId('radio-station-radio-prueba').waitFor();
    check('a new station shows up with its mount point from the name', true);
    check('with no booth it is off the air', /Fuera del aire/.test(await page.getByTestId('radio-state-radio-prueba').innerText()));
    // The guide opens by itself after making the station, and gives what the booth's program asks for.
    await page.getByTestId('radio-guide').waitFor();
    await page.getByTestId('radio-guide-butt').click();
    await page.getByTestId('radio-guide-phone').click();
    await page.locator('[data-testid=radio-guide-qr] svg').waitFor();
    await page.getByTestId('radio-guide-typed').click();
    await page.getByTestId('radio-guide-host').waitFor();
    check('the guide has the code for a phone', await page.getByTestId('radio-guide-phone-card').isVisible() && (await page.getByTestId('radio-guide-host').innerText()).trim().endsWith(':' + RADIO));
    await page.getByTestId('radio-guide-butt').click();
    const port = await page.getByTestId('radio-guide-port').innerText();
    const mount = await page.getByTestId('radio-guide-mount').innerText();
    const password = (await page.getByTestId('radio-guide-password').innerText()).trim();
    check('the guide gives the radio port and the mount point', port.trim() === String(RADIO) && /radio-prueba/.test(mount), `${port} ${mount}`);
    check('the guide gives the booth password', password.length >= 8);
    await page.keyboard.press('Escape');
    await until('the add button waits at the demo limit', () => page.getByTestId('radio-add').isDisabled());
    check('the demo allows one station: «Nueva emisora» waits', true);

    if (hasFFmpeg) {
      booth = spawn('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-re', '-f', 'lavfi', '-i', 'sine=frequency=440', '-ac', '2',
        '-c:a', 'libmp3lame', '-b:a', '128k', '-content_type', 'audio/mpeg', '-f', 'mp3',
        `icecast://source:${password}@127.0.0.1:${RADIO}/radio-prueba`], { stdio: 'ignore' });
      await until('the booth on the air', async () => /Al aire/.test(await page.getByTestId('radio-state-radio-prueba').innerText()));
      check('a booth with the guide\'s details puts the station on the air', true);
      // Listeners use the address with the station's key; the short one (the mount point) is off for a new station.
      const { body: list } = await api('GET', 'radio/stations');
      const path = list.find((x) => x.id === 'radio-prueba').listenPath;
      check('the listeners\' address carries a key', /^\/radio-prueba-[a-z2-7]{16}$/.test(path), path);
      const listen = await fetch(`http://127.0.0.1:${RADIO}${path}`);
      const reader = listen.body.getReader();
      const first = await reader.read();
      reader.cancel();
      check('listeners get audio on the radio port', listen.status === 200 && first.value && first.value.length > 0);
      const short = await fetch(`http://127.0.0.1:${RADIO}/radio-prueba`);
      check('the short address is closed', short.status === 404);
    } else {
      log.push('SKIP no ffmpeg: the booth and listening checks did not run');
    }

    // An output and a relay from the edit form.
    await page.getByRole('button', { name: 'Acciones de Radio Prueba' }).click();
    await page.getByRole('menuitem', { name: 'Editar' }).click();
    await page.getByTestId('radio-form').waitFor();
    await page.getByTestId('radio-form-add-output').click();
    await page.getByTestId('radio-form-add-input').click();
    const relayToggle = page.locator('[data-testid^="radio-input-relay-"]').last();
    await relayToggle.click();
    await page.locator('[data-testid^="radio-relay-url-"]').last().fill('http://127.0.0.1:9/nothing');
    await page.getByTestId('radio-form-save').click();
    await page.getByTestId('radio-outputs-radio-prueba').waitFor();
    check('the output is listed on the card with its address', /radio-prueba-aac48/.test(await page.getByTestId('radio-outputs-radio-prueba').innerText()));
    if (hasFFmpeg) {
      await until('the output on the air', async () => /Al aire/.test(await page.getByTestId('radio-output-state-radio-prueba-radio-prueba-aac48').innerText()), 20000);
      check('FFmpeg encodes the output from what is on the air', true);
    }
    await until('the relay error', async () => (await page.locator('[data-testid^="radio-relay-error-radio-prueba-"]').count()) > 0, 20000);
    check('a relay that cannot connect says so on its layer', /No conecta/.test(await page.locator('[data-testid^="radio-relay-error-radio-prueba-"]').first().innerText()));

    // The rest of the edit form: a public page, the recording and the waiting audios.
    const edit = async () => {
      await page.getByRole('button', { name: 'Acciones de Radio Prueba' }).click();
      await page.getByRole('menuitem', { name: 'Editar' }).click();
      await page.getByTestId('radio-form').waitFor();
    };
    if (hasFFmpeg) {
      const waiting = ['Volvemos pronto', 'Cortina'].map((n, i) => {
        const f = path.join(data, `${n}.mp3`);
        spawnSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-y', '-f', 'lavfi', '-i', `sine=frequency=${300 + 200 * i}:duration=4`, '-ac', '2', '-c:a', 'libmp3lame', '-b:a', '128k', f], { stdio: 'ignore' });
        return f;
      });
      await edit();
      await page.getByTestId('radio-page-editor').getByText('Tener página pública').click();
      await page.getByTestId('radio-record').getByText('Grabar todo lo que sale al aire').click();
      await page.getByTestId('radio-hold-file').setInputFiles(waiting);
      await page.getByText('2 audios listos').waitFor();
      check('two waiting audios are uploaded', (await page.getByTestId('radio-hold').locator('li').count()) === 2);
      await page.getByTestId('radio-form-save').click();
      await page.getByTestId('radio-form').waitFor({ state: 'detached' });

      await page.getByTestId('radio-recordings-radio-prueba').click();
      await until('the recording', async () => /Grabando desde/.test(await page.getByTestId('radio-recording-state').innerText()));
      check('what is on the air is recorded', true);
      await page.keyboard.press('Escape');

      await page.getByTestId('radio-page-radio-prueba').click();
      await page.getByTestId('radio-page-open').waitFor();
      await page.keyboard.press('Escape');
      const pub = await (await browser.newContext({ viewport: { width: 375, height: 812 } })).newPage();
      pub.on('pageerror', (e) => errors.push('public: ' + e));
      await pub.goto(`http://127.0.0.1:${RADIO}/escuchar/radio-prueba`);
      await pub.locator('#play').click();
      await pub.locator('body.playing').waitFor({ timeout: 15000 });
      check('the public page plays the station', true);
      check('and fits a phone', (await pub.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)) <= 0);

      const { body: now } = await api('GET', 'radio/stations');
      const listenPath = now[0].listenPath;
      let master = '';
      await until('HLS', async () => { const r = await fetch(`http://127.0.0.1:${RADIO}${listenPath}.m3u8`); master = await r.text(); return r.ok; }, 30000);
      const playlist = await fetch(`http://127.0.0.1:${RADIO}/${master.split('\n').find((l) => l && l[0] !== '#')}`).then((r) => r.text());
      check('phones get HLS: a list of segments', /#EXTINF/.test(playlist));

      booth.kill();
      booth = null;
      await until('the waiting audio on the air', async () => /Audio de espera/.test(await page.getByTestId('radio-state-radio-prueba').innerText()), 30000);
      check('without the booth the waiting audio takes the air', true);
      await sleep(2500);
      check('and the public page goes on', await pub.locator('body.playing').isVisible());
      await pub.close();
    }

    // The audience, with its page empty or not.
    await page.goto(URL + '#/radio/audience');
    await page.getByTestId('radio-audience-report').waitFor();
    check('the audience page opens', true);

    // Alerts to a webhook, and the installer for the booths.
    await new Promise((r) => { hook.listen(0, '127.0.0.1', r); });
    await page.goto(URL + '#/radio/settings');
    await page.getByTestId('radio-alerts-webhook').fill(`http://127.0.0.1:${hook.address().port}/aviso`);
    await page.getByTestId('radio-alerts-save').click();
    await until('the saved alerts', () => page.getByTestId('radio-alerts-test').isEnabled());
    await page.getByTestId('radio-alerts-test').click();
    await until('the test alert', async () => alerts.length > 0);
    check('a test alert reaches the webhook', alerts[0].length > 10, alerts[0].slice(0, 80));
    const file = page.getByTestId('radio-cabina-file');
    await file.setInputFiles({ name: 'otro.exe', mimeType: 'application/octet-stream', buffer: Buffer.from('MZ but no program') });
    await page.getByText('Ese archivo no es un instalador').waitFor();
    check('a file that is not the booth\'s installer is refused', true);
    await file.setInputFiles({ name: 'setup.exe', mimeType: 'application/octet-stream', buffer: installer() });
    await until('the installer', async () => /9\.8\.7/.test(await page.getByTestId('radio-cabina').innerText()));
    const offer = await fetch(`http://127.0.0.1:${RADIO}/nodo/cabina?mount=radio-prueba`, { headers: { Authorization: 'Basic ' + Buffer.from('source:' + password).toString('base64') } }).then((r) => r.json());
    check('the booths are offered its version', offer.version === '9.8.7', JSON.stringify(offer).slice(0, 80));
    check('nobody else is', (await fetch(`http://127.0.0.1:${RADIO}/nodo/cabina?mount=radio-prueba`)).status === 401);

    // The license card shows the demo and what it uses.
    await page.goto(URL + '#/licenses');
    await page.getByTestId('radio-license').waitFor();
    check('the license card says demo', /Demo/.test(await page.getByTestId('radio-license-mode').innerText()));
    const card = await page.getByTestId('radio-license').innerText();
    check('the license card counts the station against the demo', /1 de 1/.test(card), card.replace(/\s+/g, ' ').slice(0, 200));
    check('a build without the service says it cannot check licenses', /sin la dirección del servicio/.test(card));

    // A phone: nothing scrolls sideways.
    await page.setViewportSize({ width: 375, height: 812 });
    for (const [part, id] of [['audience', 'radio-audience-report'], ['settings', 'license-link'], ['stations', 'radio-station-radio-prueba']]) {
      await page.goto(URL + '#/radio/' + part);
      await page.getByTestId(id).waitFor();
      await page.waitForTimeout(500);
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      check(`the ${part} fit a phone`, wide <= 0, `${wide}px`);
    }
    await page.setViewportSize({ width: 1280, height: 900 });

    // Removing the station.
    await page.getByRole('button', { name: 'Acciones de Radio Prueba' }).click();
    await page.getByRole('menuitem', { name: 'Eliminar' }).click();
    await page.getByRole('alertdialog').getByRole('button', { name: 'Eliminar' }).click();
    await until('the station gone', async () => (await page.getByTestId('radio-station-radio-prueba').count()) === 0);
    check('a removed station leaves the list', true);
    const left = await api('GET', 'radio/stations');
    check('and the agent', Array.isArray(left.body) && left.body.length === 0);

    check('no page errors', errors.length === 0, errors.join('|'));
    console.log(log.join('\n'));
    await browser.close();
    stop();
    process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
  } catch (e) {
    console.log(log.join('\n'));
    console.error('E2E ERROR', String(e.message).split('\n').slice(0, 6).join('\n'));
    stop();
    process.exit(1);
  }
})();

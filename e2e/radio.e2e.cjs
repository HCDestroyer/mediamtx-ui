// Nodo Radio against a real «Radio» agent that the test starts with an empty data directory (demo mode: no license).
// A station is made from the form, a booth goes on the air (FFmpeg as an Icecast source, when FFmpeg is installed),
// the guide gives the booth's details, an output and a relay are added, the license card shows the demo, the demo
// stops a second station, the page fits a phone, and the station is removed.
// NODO_RADIO_BIN=/path/to/nodo-agent-radio node e2e/radio.e2e.cjs   (build: go build ./cmd/nodo-radio)
const { chromium } = require('playwright');
const { spawn, spawnSync } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');
const BIN = process.env.NODO_RADIO_BIN || '/tmp/nodo-radio';
const PORT = process.env.NODO_PORT || '9987';
const RADIO = Number(process.env.NODO_RADIO_PORT || '18000');
const URL = `http://127.0.0.1:${PORT}/`;
const PASSWORD = 'correct horse battery'; // test value for a throwaway agent
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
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
  const stop = () => { if (booth) booth.kill(); agent.kill(); };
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
    await page.getByLabel('Contraseña').fill(PASSWORD);
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await page.getByTestId('radio-home').waitFor({ timeout: 15000 });
    check('the Radio edition opens on the radio home', true);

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
    await until('the add button waits at the demo limit', () => page.getByTestId('radio-add').isDisabled());
    check('the demo allows one station: «Nueva emisora» waits', true);

    // The guide gives what the booth's program asks for.
    await page.getByTestId('radio-guide-radio-prueba').click();
    await page.getByTestId('radio-guide').waitFor();
    await page.getByTestId('radio-guide-butt').click();
    const port = await page.getByTestId('radio-guide-port').innerText();
    const mount = await page.getByTestId('radio-guide-mount').innerText();
    const password = (await page.getByTestId('radio-guide-password').innerText()).trim();
    check('the guide gives the radio port and the mount point', port.trim() === String(RADIO) && /radio-prueba/.test(mount), `${port} ${mount}`);
    check('the guide gives the booth password', password.length >= 8);
    await page.keyboard.press('Escape');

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

    // The license card shows the demo and what it uses.
    await page.goto(URL + '#/radio/settings');
    await page.getByTestId('radio-license').waitFor();
    check('the license card says demo', /Demo/.test(await page.getByTestId('radio-license-mode').innerText()));
    const card = await page.getByTestId('radio-license').innerText();
    check('the license card counts the station against the demo', /1 de 1/.test(card), card.replace(/\s+/g, ' ').slice(0, 200));
    check('a build without the service says it cannot check licenses', /sin la dirección del servicio/.test(card));

    // A phone: nothing scrolls sideways.
    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto(URL + '#/radio/stations');
    await page.getByTestId('radio-station-radio-prueba').waitFor();
    await page.waitForTimeout(500);
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    check('the stations fit a phone', wide <= 0, `${wide}px`);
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

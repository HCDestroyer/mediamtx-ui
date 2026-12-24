// Nodo Radio Cabina, as its cloud booth: that it says «al aire» only when a server takes its sound (no outputs, a server
// that goes away and comes back), and what the automation does besides songs: stopping after one, another station for a
// while, the identification over the music and a cart in a loop. The setup goes by the booth's API; needs FFmpeg.
// NODO_RADIO_BIN=/path/to/nodo-radio NODO_BOOTH_BIN=/path/to/nodo-radio-encoder node e2e/booth-air.e2e.cjs
const { chromium } = require('playwright');
const { spawn, spawnSync } = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const http = require('http');
const os = require('os');
const path = require('path');
const AGENT = process.env.NODO_RADIO_BIN || '/tmp/nodo-radio';
const BOOTH = process.env.NODO_BOOTH_BIN || '/tmp/nodo-radio-encoder';
const PORT = Number(process.env.NODO_PORT || '9958');
const RADIO = Number(process.env.NODO_RADIO_PORT || '18130');
const AGENT_URL = `http://127.0.0.1:${PORT}/`;
const URL = `http://127.0.0.1:${PORT + 1}/`;
const PASSWORD = crypto.randomBytes(12).toString('hex'); // of a throwaway booth
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function until(what, cond, ms = 15000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(200)) {
    if (await cond().catch(() => false)) return true;
  }
  throw new Error(`timed out: ${what}`);
}

const tone = (file, hz, secs, title) => {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const r = spawnSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-y', '-f', 'lavfi', '-i', `sine=frequency=${hz}:duration=${secs}`, '-ac', '2',
    '-metadata', `title=${title}`, '-c:a', 'libmp3lame', '-b:a', '128k', file], { stdio: 'ignore' });
  if (r.status !== 0) throw new Error('this test needs FFmpeg');
  return file;
};

(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nodo-booth-air-'));
  const runAgent = () => spawn(AGENT, ['-listen', `127.0.0.1:${PORT}`, '-data', path.join(dir, 'agent')], { stdio: 'ignore' });
  let agent = runAgent();
  let booth = null;
  let other = null;
  let page = null;
  const stop = () => { if (booth) booth.kill(); if (other) { other.closeAllConnections(); other.close(); } agent.kill(); };
  try {
    const music = path.join(dir, 'música');
    for (const [i, n] of ['Uno', 'Dos', 'Tres'].entries()) tone(path.join(music, 'Éxitos', `${i}.mp3`), 300 + i * 100, 40, n);
    tone(path.join(music, 'Identificaciones', 'id.mp3'), 900, 2, 'Esta es la radio');
    const bed = tone(path.join(dir, 'fondo.mp3'), 700, 3, 'Fondo');

    // Another station: the same sound for ever, at about its pace.
    const sound = fs.readFileSync(bed);
    other = http.createServer((req, res) => {
      res.writeHead(200, { 'Content-Type': 'audio/mpeg' });
      res.write(sound); res.write(sound);
      const t = setInterval(() => res.write(sound), 2800);
      res.on('close', () => clearInterval(t));
    });
    await new Promise((r) => other.listen(0, '127.0.0.1', r));
    const otherUrl = `http://127.0.0.1:${other.address().port}/vivo`;

    let token = '';
    await until('the agent token', async () => { token = fs.readFileSync(path.join(dir, 'agent', 'token'), 'utf8').trim(); return token !== ''; });
    await until('the agent', () => fetch(AGENT_URL).then((r) => r.ok));
    const agentApi = (method, p, body) => fetch(AGENT_URL + 'api/v1/' + p, {
      method, headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined,
    }).then((r) => r.json());
    const cur = await agentApi('GET', 'radio/settings');
    await agentApi('PUT', 'radio/settings', { port: RADIO, shoutcastPort: -1, burstMs: cur.burstMs, metaInt: cur.metaInt, maxListeners: 0, srtPort: 0 });
    await agentApi('POST', 'radio/stations', { id: 'prueba', name: 'Radio Prueba', inputs: [{ id: 'main', name: 'Estudio', priority: 10 }] });
    const key = (await agentApi('GET', 'radio/stations'))[0].inputs[0].password;

    const settings = path.join(dir, 'booth', 'cabina.json');
    fs.mkdirSync(path.dirname(settings));
    spawnSync(BOOTH, ['password', '-settings', settings], { input: PASSWORD + '\n' });
    booth = spawn(BOOTH, ['serve', '-listen', `127.0.0.1:${PORT + 1}`, '-settings', settings, '-ffmpeg', 'ffmpeg'], { stdio: 'ignore' });
    await until('the booth', () => fetch(URL).then((r) => r.ok));

    const browser = await chromium.launch({ args: ['--mute-audio'] });
    page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
    page.setDefaultTimeout(15000);
    const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
    const T = (id) => page.getByTestId(id);
    const nav = (id) => T('booth-nav-' + id).click();
    const badge = () => T('booth-onair-badge').first().innerText();
    const pick = async (id, name) => { await T(id).getByRole('button').click(); await page.getByRole('option', { name, exact: true }).click(); };
    await page.goto(URL);
    await T('booth-password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await T('booth-onair').waitFor();
    // The booth's own API, with the page's session.
    const api = (method, p, body) => page.evaluate(async ([m, u, b]) => {
      const r = await fetch('/api/' + u, { method: m, headers: { 'Content-Type': 'application/json' }, body: b ? JSON.stringify(b) : undefined });
      if (!r.ok) throw new Error(`${u}: ${r.status} ${await r.text()}`);
      return r.json();
    }, [method, p, body]);

    // With nowhere to send the sound, there is no going on the air.
    check('without outputs the button is off, and says why', await T('booth-onair').isDisabled() && /alida/.test(await T('booth-onair').innerText()));
    check('and the service refuses it too', await api('POST', 'onair', { on: true }).then(() => false, (e) => /409/.test(e.message)));
    const set = await api('GET', 'settings');
    await api('PUT', 'settings', { ...set, input: 'auto', outputs: [{ id: 'o1', name: 'Principal', url: `icecast://source:${key}@127.0.0.1:${RADIO}/prueba`, codec: 'mp3', kbps: 128 }] });
    await api('PUT', 'library', { folders: [music] });
    await until('the music', async () => (await api('GET', 'library?limit=10')).total === 4);
    await page.reload();
    await T('booth-onair').waitFor();

    // «Al aire» only while a server takes it.
    await T('booth-onair').click(); await T('booth-confirm-remove').click();
    await until('on the air', async () => (await badge()) === 'Al aire', 20000);
    check('with the server there it says «Al aire»', true);
    agent.kill();
    await until('no connection', async () => /Sin conexión/.test(await badge()), 20000);
    check('the server goes away: it no longer says so', !/al aire/i.test(await badge()), await badge());
    agent = runAgent();
    await until('on the air again', async () => (await badge()) === 'Al aire', 40000);
    check('the server comes back: neither did the booth give up', true);

    // The identification, every song at its start.
    await nav('auto');
    await T('booth-auto-tab-rotation').click();
    await pick('booth-ident-every', 'En cada tema');
    await T('booth-ident-category').waitFor();
    check('the identifications\' category is proposed', /Identificaciones/.test(await T('booth-ident-category').innerText()));
    await pick('booth-ident-after', 'Al empezar el tema');
    await until('it saved', async () => { const v = await api('GET', 'ident'); return v.every === 1 && v.after === 0 && v.category === 'Identificaciones'; });
    if ((await api('GET', 'time')).voices.length > 1) {
      await T('booth-time-voice-mujer').click();
      await until('the woman says the time', async () => (await api('GET', 'time')).voice === 'mujer');
      check('the voice of the time is chosen', true);
    } else {
      check('with one voice there is nothing to choose', !(await T('booth-time-voice').count()));
    }
    await T('booth-auto-tab-player').click();
    await T('booth-auto-play').click();
    await T('booth-auto-now').waitFor();
    const kinds = async () => ((await api('GET', 'auto')).log || []).map((l) => l.kind || 'song');
    await until('the identification', async () => (await kinds()).includes('ident'));
    check('the identification sounds over the song', (await kinds()).includes('song'));

    // Another station, now, and back to the music.
    await T('booth-auto-relay').click();
    check('without an address there is nothing to connect to', await T('booth-relay-now').isDisabled());
    await T('booth-relay-url').fill(otherUrl);
    await T('booth-relay-time-30').click();
    await T('booth-relay-now').click();
    await until('the other station', async () => /^127\.0\.0\.1:/.test(await T('booth-auto-now').innerText()) && (await kinds()).includes('relay'));
    check('another station goes on the air, with its time left', /faltan (29|30):/.test(await T('booth-auto-now').innerText()), (await T('booth-auto-now').innerText()).replace(/\s+/g, ' '));
    await T('booth-auto-next').click();
    await until('the music', async () => /Uno|Dos|Tres/.test(await T('booth-auto-now').innerText()));
    // Saved with a name, and with no end.
    await T('booth-auto-relay').click();
    await T('booth-relay-url').fill(otherUrl);
    await T('booth-relay-name').fill('Noticias');
    await T('booth-relay-save').click();
    await T('booth-relay-saved').waitFor();
    check('it is saved with its name', (await api('GET', 'relays')).some((r) => r.name === 'Noticias' && r.url === otherUrl));
    await T('booth-relay').getByRole('button', { name: 'Cancelar' }).click();
    await T('booth-auto-relay').click();
    await T('booth-relay-saved').click();
    check('picked, it needs nothing else', !(await T('booth-relay-now').isDisabled()) && (await T('booth-relay-url').inputValue()) === otherUrl);
    if (process.env.BOOTH_SHOTS) for (const [w, h] of [[1366, 900], [375, 812]]) {
      await page.setViewportSize({ width: w, height: h }); await sleep(500);
      await T('booth-relay-now').scrollIntoViewIfNeeded(); await sleep(700);
      check(`it fits in ${w}`, await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
      await page.screenshot({ path: `${process.env.BOOTH_SHOTS}/relay-${w}.png` });
    }
    await page.setViewportSize({ width: 1366, height: 900 });
    await T('booth-relay-now').click();
    await until('the saved station', async () => /Noticias/.test(await T('booth-auto-now').innerText()));
    check('it stays until it is taken away', /hasta que la quites/.test(await T('booth-auto-now').innerText()) && await T('booth-auto-after').isDisabled(), (await T('booth-auto-now').innerText()).replace(/\s+/g, ' '));
    await T('booth-auto-next').click();
    await until('the music', async () => /Uno|Dos|Tres/.test(await T('booth-auto-now').innerText()));
    check('and the music comes back', true);

    // An event with it.
    await nav('events');
    await T('booth-events-add').click();
    await pick('booth-event-action', 'Conectar con otra radio');
    check('an event asks for the address before it is saved', await T('booth-event-save').isDisabled());
    await T('booth-relay-url').fill('https://radio.example/noticias');
    await T('booth-event-save').click();
    await T('booth-events').waitFor();
    check('an event connects with another station', /radio\.example\/noticias · 60 min/.test(await T('booth-events').innerText()));

    // A cart in a loop: it goes on after its three seconds.
    await nav('carts');
    await T('booth-carts-edit').click();
    await T('booth-cart-path-0').fill(bed);
    await page.getByRole('switch', { name: /Repetir hasta/ }).first().click({ force: true });
    await T('booth-carts-save').click();
    await T('booth-cart-0').click();
    await until('the loop', async () => /En bucle/.test(await T('booth-cart-0').innerText()));
    await sleep(5000);
    check('a key in a loop goes on after its end', /En bucle/.test(await T('booth-cart-0').innerText()));
    await T('booth-cart-0').click();
    await until('its end', async () => !/En bucle/.test(await T('booth-cart-0').innerText()));
    check('and goes out when it is pressed again', true);

    // Stopping after the song: it says so, and it can be taken back.
    await nav('auto');
    await T('booth-auto-after').click();
    await T('booth-auto-stopping').waitFor();
    await T('booth-auto-after').click();
    await T('booth-auto-stopping').waitFor({ state: 'detached' });
    check('stopping after the song can be taken back', (await api('GET', 'auto')).playing);

    check('no page errors', errors.length === 0, errors.join('|'));
    console.log(log.join('\n'));
    await browser.close();
    stop();
    process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
  } catch (e) {
    console.log(log.join('\n'));
    console.error('E2E ERROR', String(e.message).split('\n').slice(0, 8).join('\n'));
    if (page) console.error('ON THE PAGE', (await page.locator('body').innerText().catch(() => '')).replace(/\s+/g, ' ').slice(0, 600));
    stop();
    process.exit(1);
  }
})();

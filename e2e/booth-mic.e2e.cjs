// Nodo Radio Cabina: the microphone's levels, its trial off the air, mute and own listening (silent: volume 0); «now
// playing» automatic or manual; and the songs another station says while it is retransmitted. Needs FFmpeg; the own
// listening is checked only where there is a sound output (Windows).
// NODO_BOOTH_BIN=/path/to/nodo-radio-encoder [PW_CHANNEL=chrome] [NODO_SHOTS=dir] node e2e/booth-mic.e2e.cjs
const { chromium } = require('playwright');
const { spawn, spawnSync } = require('child_process');
const fs = require('fs'), path = require('path'), os = require('os'), http = require('http');
const BOOTH = process.env.NODO_BOOTH_BIN || '/tmp/nodo-radio-encoder';
const PORT = Number(process.env.NODO_PORT || '18777');
const URL = `http://127.0.0.1:${PORT}/`;
const PASSWORD = require('crypto').randomBytes(12).toString('hex');
const log = []; const check = (n, ok, x = '') => { log.push(ok); console.log(ok ? 'PASS' : 'FAIL', n, x); };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const until = async (what, f, ms = 12000) => { for (const e = Date.now() + ms; Date.now() < e; await sleep(100)) if (await f().catch(() => false)) return true; throw new Error('timed out: ' + what); };
(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nodo-mic-')); let booth, other, browser;
  try {
    fs.mkdirSync(path.join(dir, 'm'));
    for (let i = 0; i < 3; i++) spawnSync('ffmpeg', ['-loglevel', 'error', '-y', '-f', 'lavfi', '-i', `sine=frequency=${300 + i * 100}:duration=60`, '-ac', '2', '-metadata', `title=Tema ${i}`, '-b:a', '128k', path.join(dir, 'm', i + '.mp3')]);
    // Another station that says its songs (ICY), changing every ~4 s.
    const mp3 = fs.readFileSync(path.join(dir, 'm', '0.mp3')); let song = 'Los Otros - Primera';
    other = http.createServer((q, r) => {
      const meta = 4000; r.writeHead(200, { 'Content-Type': 'audio/mpeg', 'icy-name': 'Radio Vecina', 'icy-metaint': String(meta) });
      let at = 0, said = '';
      const t = setInterval(() => { // 16000 bytes/s
        const b = Buffer.alloc(meta); for (let i = 0; i < meta; i++) b[i] = mp3[at++ % mp3.length];
        r.write(b);
        if (said !== song) { said = song; const s = Buffer.from(`StreamTitle='${song}';`); const n = Math.ceil(s.length / 16); const m = Buffer.alloc(1 + n * 16); m[0] = n; s.copy(m, 1); r.write(m); } else r.write(Buffer.from([0]));
      }, 250);
      r.on('close', () => clearInterval(t));
    });
    await new Promise((r) => other.listen(0, '127.0.0.1', r));
    const set = path.join(dir, 'cabina.json');
    spawnSync(BOOTH, ['password', '-settings', set], { input: PASSWORD + '\n' });
    booth = spawn(BOOTH, ['serve', '-listen', `127.0.0.1:${PORT}`, '-settings', set, '-ffmpeg', 'ffmpeg'], { stdio: 'ignore' });
    await until('booth', () => fetch(URL).then((r) => r.ok));
    browser = await chromium.launch({ channel: process.env.PW_CHANNEL, args: ['--mute-audio'] });
    const page = await (await browser.newContext({ viewport: { width: 1366, height: 1000 } })).newPage(); page.setDefaultTimeout(10000);
    const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
    const T = (id) => page.getByTestId(id);
    const shot = (name, more) => process.env.NODO_SHOTS && page.screenshot({ path: path.join(process.env.NODO_SHOTS, name), ...more });
    const api = (m, p, b) => page.evaluate(async ([m, u, b]) => { const r = await fetch('/api/' + u, { method: m, headers: { 'Content-Type': 'application/json' }, body: b ? JSON.stringify(b) : undefined }); const t = await r.text(); if (!r.ok) throw new Error(u + ' ' + r.status + ' ' + t); return t ? JSON.parse(t) : null; }, [m, p, b]);
    await page.goto(URL); await T('booth-password').fill(PASSWORD); await page.getByRole('button', { name: 'Entrar', exact: true }).click(); await T('booth-onair').waitFor();
    const s = await api('GET', 'settings'); await api('PUT', 'settings', { ...s, input: 'auto' });
    await shot('mic-air.png');
    await T('booth-title-manual').click(); await sleep(400);
    check('manual title is kept', (await api('GET', 'settings')).titleFixed === true);
    await shot('mic-manual.png');
    await T('booth-title-auto').click(); await sleep(300);
    check('and automatic again', !(await api('GET', 'settings')).titleFixed);
    await T('booth-nav-auto').click(); await T('booth-mic-device').waitFor();
    const mic = () => api('GET', 'mic');
    await T('booth-mic-device').getByRole('button').click(); await page.getByRole('option', { name: 'Tono de prueba (1 kHz)' }).click();
    await until('device', async () => (await mic()).device === 'tone:1000');
    check('choosing it opens nothing', !(await mic()).on && !(await mic()).test);
    await T('booth-mic-test').click(); await T('booth-mic-state').waitFor();
    check('trying says so', (await T('booth-mic-state').innerText()) === 'En prueba' && !(await mic()).on);
    const base = (await sleep(300), await mic(), await sleep(300), (await mic()).peak);
    const slider = T('booth-mic-gain').getByRole('slider'); await slider.focus();
    for (let i = 0; i < 6; i++) await page.keyboard.press('ArrowRight');
    await until('gain 6', async () => (await mic()).gain === 6);
    await sleep(300); await mic(); await sleep(300); const up = (await mic()).peak;
    check('the slider raises the voice 6 dB', Math.abs(up - base - 6) < 0.5, `${base.toFixed(1)} -> ${up.toFixed(1)}`);
    await page.keyboard.press('End'); await T('booth-mic-clip').waitFor(); check('too loud shows', true);
    // Dragging: several values, one hand; ends where it was let go.
    const box = await T('booth-mic-gain').locator('[data-slot="slider-track"]').boundingBox();
    await page.mouse.move(box.x + box.width - 2, box.y + box.height / 2); await page.mouse.down();
    for (let i = 0; i <= 20; i++) { await page.mouse.move(box.x + box.width * (1 - i * 0.03), box.y + box.height / 2); await sleep(25); }
    await page.mouse.up(); await sleep(2500);
    const shown = await T('booth-mic-gain').locator('[data-slot="slider-output"]').innerText(), kept = (await mic()).gain;
    check('dragged, the page and the booth agree', shown.replace('−', '-').replace('+', '') === `${kept} dB` && Math.abs(kept) <= 1, `${shown} / ${kept}`);
    await T('booth-mic-duck').getByRole('slider').focus(); await page.keyboard.press('End'); await until('duck 0', async () => (await mic()).duck === 0);
    check('the music may stay', /No baja/.test(await T('booth-mic-duck').innerText()));
    await api('POST', 'mic/levels', { duck: -20, gain: 0, listenVolume: 0 }); // silent in the real headphones
    if ((await api('GET', 'devices')).supported) {
      await page.getByText('Escuchar mi voz', { exact: true }).click();
      await T('booth-mic-listen-device').waitFor(); await until('listening', async () => { const m = await mic(); return m.ear && (m.ear.name || m.ear.error); });
      check('own listening uses a real device', !!(await mic()).ear.name, (await mic()).ear.error || '');
    } else check('no sound output, no listening offered', await page.getByText('Escuchar mi voz', { exact: true }).count() === 0);
    await sleep(500); await shot('mic-test.png', { fullPage: true });
    await T('booth-mic-toggle').click(); await until('air', async () => (await mic()).on);
    await sleep(400); check('on the air says so', /al aire/i.test(await T('booth-mic-state').innerText()));
    await T('booth-mic-mute').click(); await until('muted', async () => (await mic()).muted); await sleep(400);
    check('muted says so', (await T('booth-mic-state').innerText()) === 'En silencio');
    await T('booth-mic-mute').click(); await until('unmuted', async () => !(await mic()).muted);
    await page.setViewportSize({ width: 375, height: 812 }); await sleep(500);
    check('375 px fits', await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    await T('booth-mic-toggle').scrollIntoViewIfNeeded(); await shot('mic-phone.png');
    await T('booth-mic-gain').scrollIntoViewIfNeeded(); await shot('mic-phone2.png');
    await page.setViewportSize({ width: 1366, height: 1000 });
    await T('booth-mic-toggle').click(); await until('closed', async () => !(await mic()).on); check('closed, the headphones are let go', !((await mic()).ear || {}).name || (await sleep(500), !((await mic()).ear || {}).name));
    // Another station's songs.
    await api('POST', 'auto/relay', { url: `http://127.0.0.1:${other.address().port}/vivo`, minutes: 5, now: true });
    const title = async () => (await api('GET', 'state')).status.title;
    await until('first song', async () => /Primera/.test(await title()), 20000);
    song = 'Los Otros - Segunda';
    await until('second song', async () => /Segunda/.test(await title()), 20000);
    check('the other station’s songs become ours', true, await title());
    await sleep(1200); await shot('mic-relay.png');
    check('no page errors', errors.length === 0, errors.join('|'));
  } catch (e) { check('run', false, e.message); } finally { if (browser) await browser.close(); if (booth) booth.kill(); if (other) { other.closeAllConnections(); other.close(); } await sleep(500); try { fs.rmSync(dir, { recursive: true, force: true }); } catch {} console.log(log.filter(Boolean).length + '/' + log.length); process.exitCode = log.every(Boolean) ? 0 : 1; }
})();

// The TV edition carrying Nodo Radio, against a real agent that was just started with an empty data directory: the
// radio comes turned off, an administrator turns it on, a booth goes on the air, and it is turned off again, while a TV
// channel plays the whole time without a cut.
// NODO_URL=http://127.0.0.1:9986/ NODO_AGENT_TOKEN=tok123 node e2e/tv-radio.e2e.cjs   (agent: go build ./cmd/nodo-tv)
// The channel's input is NODO_TS, a file the agent can read (MPEG-TS, a few seconds). Needs FFmpeg on the PATH.
const { chromium } = require('playwright');
const { spawn } = require('child_process');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9986/';
const TOKEN = process.env.NODO_AGENT_TOKEN || 'tok123';
const TS = process.env.NODO_TS || '/tmp/channel.ts';
const RADIO = Number(process.env.NODO_RADIO_PORT || '18010');
const SHOTS = process.env.NODO_SHOTS; // a directory for the pictures; none without it
const PASSWORD = 'correct horse battery'; // test value for a throwaway agent
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function until(what, cond, ms = 15000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(150)) if (await cond().catch(() => false)) return true;
  throw new Error(`timed out: ${what}`);
}
const api = (method, p, body) => fetch(URL + 'api/v1/' + p, {
  method, headers: { Authorization: 'Bearer ' + TOKEN, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined,
}).then(async (r) => ({ status: r.status, body: await r.json().catch(() => null) }));

(async () => {
  let booth = null; let browser = null; const viewer = new AbortController();
  try {
    await until('the agent', () => fetch(URL).then((r) => r.ok));
    const info = (await api('GET', 'info')).body;
    check('the TV edition lists the radio as turned off', info.edition === 'tv' && info.modules.includes('radio') && info.modules.includes('iptv') && (info.off || []).includes('radio'));
    const first = (await api('GET', 'radio/settings')).body;
    check('it opens no port and keeps clear of MediaMTX\'s SRT port', first.off === true && first.listening.length === 0 && first.srtPort === 10890);

    // A channel that plays from here to the end. The longest wait between two pieces tells whether it was cut.
    const made = await api('POST', 'services', { id: 'canal', name: 'Canal', enabled: true, inputs: [{ url: 'file://' + TS }], outputs: [],
      profile: { serviceId: 1, pmtPid: 4096, streams: [{ pid: 256, kind: 'video' }, { pid: 257, kind: 'audio', fallbackAny: true }] } });
    if (made.status !== 201) throw new Error('service: ' + JSON.stringify(made));
    await api('PUT', 'play/config', { ...(await api('GET', 'play/config')).body, enabled: true });
    let bytes = 0; let last = 0; let gap = 0; let ended = '';
    await until('the channel', () => fetch(URL + 'play/canal', { signal: viewer.signal }).then((r) => {
      if (!r.ok) { void r.body.cancel(); return false; }
      void (async () => {
        try { for await (const b of r.body) { const now = Date.now(); if (last) gap = Math.max(gap, now - last); last = now; bytes += b.length; } ended = 'ended'; } catch (e) { ended = String(e); }
      })();
      return true;
    }));
    await until('the channel\'s picture', async () => bytes > 100000);

    await api('POST', 'auth/setup', { username: 'admin', password: PASSWORD });
    browser = await chromium.launch(process.env.NODO_CHANNEL ? { channel: process.env.NODO_CHANNEL } : {});
    const page = await (await browser.newContext({ viewport: { width: 1366, height: 900 } })).newPage();
    const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
    const shot = async (name) => { if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}.png` }); };
    const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    await page.goto(URL);
    await page.getByLabel('Contraseña').fill(PASSWORD);
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await page.getByTestId('sidebar').getByText('Abonados', { exact: true }).waitFor();
    const link = (tab) => page.locator(`[data-testid=sidebar] a[href="#/radio/${tab}"]`);
    check('the panel is the TV\'s, with no stations in the menu', /^Nodo(?! Radio)/.test((await page.getByTestId('sidebar').innerText()).trim()) && (await link('stations').count()) === 0 && (await link('audience').count()) === 0);
    await page.goto(URL + '#/radio/stations');
    await page.getByTestId('radio-off').waitFor();
    check('the stations page says the radio is off', true);

    await page.goto(URL + '#/radio/settings');
    await page.getByTestId('radio-power').waitFor();
    check('turned off, the settings are only the switch', (await page.getByTestId('radio-settings-save').count()) === 0);
    await shot('1-off');
    // The port of a real radio on this machine stays free; the panel keeps the switch as it is.
    const ports = await api('PUT', 'radio/settings', { port: RADIO, shoutcastPort: -1, burstMs: first.burstMs, metaInt: first.metaInt, maxListeners: 0, srtPort: 10890 });
    if (ports.status !== 200) throw new Error('settings: ' + JSON.stringify(ports));
    await page.reload();
    await page.getByTestId('radio-power').getByText('Nodo Radio en este servidor').click();
    await page.getByTestId('radio-settings-save').waitFor();
    await link('stations').waitFor();
    const on = (await api('GET', 'radio/settings')).body;
    check('turning it on opens the ports and the menu at once', !on.off && on.listening.length === 1 && Boolean(on.srt) && !on.error, JSON.stringify([on.listening, on.srt, on.error]));
    check('its audience is told apart from the TV\'s', /Oyentes/.test(await link('audience').innerText()));
    check('its settings are in its own group, and say where the license goes', /Ajustes de radio/.test(await link('settings').innerText()) && await page.getByTestId('license-link').isVisible());
    await shot('2-on');
    // Another administrator's tab, open since before: it learns that the radio went off and on when it is looked at again.
    const power = (off) => api('PUT', 'radio/settings', { port: RADIO, shoutcastPort: -1, burstMs: first.burstMs, metaInt: first.metaInt, maxListeners: 0, srtPort: 10890, off });
    const look = () => page.evaluate(() => window.dispatchEvent(new Event('focus')));
    await power(true); await look();
    await link('stations').waitFor({ state: 'detached' });
    await power(false); await look();
    await link('stations').waitFor();
    check('a tab that was open learns of the radio by itself', true);

    // A station for Nodo Play: every subscriber unless it is said otherwise.
    const pack = await api('POST', 'iptv/packages', { name: 'Básico', screens: 1, maxDevices: 1, active: true, bouquets: [] });
    if (pack.status >= 300) throw new Error('package: ' + JSON.stringify(pack));
    await page.goto(URL + '#/iptv/radios');
    await page.getByTestId('iptv-radio-add').click();
    await page.getByTestId('iptv-radio-name').fill('Radio Uno');
    await page.getByTestId('iptv-radio-url').fill('http://radio.example:8000/vivo');
    const dialog = page.getByRole('dialog');
    await dialog.getByText('Quién la escucha', { exact: true }).first().click();
    const save = dialog.getByRole('button', { name: 'Guardar', exact: true });
    check('a new radio is for every subscriber', await dialog.getByRole('switch', { name: /Todos los abonados/ }).isChecked() && await save.isEnabled());
    await dialog.getByText('Todos los abonados', { exact: true }).click();
    check('with neither everybody nor a package there is nothing to save', await save.isDisabled() && /al menos un paquete/.test(await page.getByTestId('iptv-radio-left-out').innerText()));
    await dialog.getByText('Básico', { exact: true }).click();
    check('and choosing packages says who is left out', await save.isEnabled() && /sin paquete no la ven/.test(await page.getByTestId('iptv-radio-left-out').innerText()));
    await shot('6-radio-who');
    await dialog.getByText('Todos los abonados', { exact: true }).click();
    await save.click();
    await until('the radio saved', async () => (await api('GET', 'iptv/radios')).body.length === 1);
    check('for everybody it is saved with no package', (await api('GET', 'iptv/radios')).body[0].packages.length === 0);

    // Every license in one page. The service is played here: this build knows an address where nobody answers, or none.
    await page.goto(URL + '#/licenses');
    await page.getByTestId('tv-license').waitFor(); await page.getByTestId('radio-license').waitFor();
    check('the licenses of the TV and the radio are together', /Sin licencia/.test(await page.getByTestId('tv-license-mode').innerText()) && /Demo/.test(await page.getByTestId('radio-license-mode').innerText()));
    if ((await api('GET', 'radio/license')).body.canCheck) {
      await shot('5-licenses-none');
      await page.getByTestId('tv-license').getByText('Usar la misma clave en Nodo Radio').click();
      await page.getByTestId('tv-license-key').fill('clave-de-prueba-0001');
      await page.getByTestId('tv-license-save').click();
      await until('both saved', async () => (await api('GET', 'iptv/config')).body.license === 'set' && Boolean((await api('GET', 'radio/license')).body.hint));
      await until('both shown', async () => /Guardada/.test(await page.getByTestId('tv-license-mode').innerText()) && /Sin confirmar/.test(await page.getByTestId('radio-license-mode').innerText()));
      check('one key is saved in both, and an unanswered check says so', /No se pudo leer/.test(await page.getByTestId('tv-license').innerText()));
      const now = Math.round(Date.now() / 1000); const plan = { stations: 5, listeners: 500, outputs: 10 };
      await page.route('**/api/v1/iptv/relay-catalog', (r) => r.fulfill({ json: { servers: [{ id: 'a', name: 'Norte' }, { id: 'b', name: 'Sur' }] } }));
      await page.route('**/api/v1/radio/license', (r) => r.fulfill({ json: { mode: 'active', plan, limits: plan, demo: { stations: 1, listeners: 10, outputs: 1 }, until: now + 7 * 86400, checked: now, hint: '0001', canCheck: true, used: { stations: 1, listeners: 12, outputs: 0 } } }));
      await page.reload();
      await until('the plan', async () => /Activa/.test(await page.getByTestId('radio-license-mode').innerText()));
      check('a license that holds says what it gives', /2 servidores/.test(await page.getByTestId('tv-license').innerText()) && /1 de 5/.test(await page.getByTestId('radio-license').innerText()));
      for (const w of [1366, 375]) {
        await page.setViewportSize({ width: w, height: 900 }); await page.waitForTimeout(600);
        check(`the licenses fit ${w} px`, (await sideways()) <= 0);
        await shot(`5-licenses-${w}`);
      }
      await page.setViewportSize({ width: 1366, height: 900 });
      await page.unroute('**/api/v1/iptv/relay-catalog'); await page.unroute('**/api/v1/radio/license');
      await page.reload();
      for (const id of ['tv-license', 'radio-license']) {
        await page.getByTestId(id + '-remove').click();
        await page.getByRole('alertdialog').getByRole('button', { name: 'Quitar licencia' }).click();
        await page.getByTestId(id + '-remove').waitFor({ state: 'detached' });
      }
      check('and both can be taken away', !(await api('GET', 'iptv/config')).body.license && !(await api('GET', 'radio/license')).body.hint);
    }

    const st = (await api('POST', 'radio/stations', { id: 'prueba', name: 'Radio Prueba', inputs: [{ id: 'a', name: 'Cabina', password: 'booth-test-1' }] }));
    if (st.status !== 201) throw new Error('station: ' + JSON.stringify(st));
    await page.goto(URL + '#/');
    await page.getByText('emisoras de radio sin cabina al aire').waitFor();
    check('the start page is the TV\'s, with the radio among the day\'s things', await page.getByText('Qué está al aire, con qué cabina y cuántos escuchan.').isVisible() && (await page.getByTestId('radio-home').count()) === 0);
    await shot('3-home');

    booth = spawn('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-re', '-f', 'lavfi', '-i', 'sine=frequency=440', '-ac', '2', '-c:a', 'libmp3lame', '-b:a', '128k',
      '-content_type', 'audio/mpeg', '-f', 'mp3', `icecast://source:booth-test-1@127.0.0.1:${RADIO}/prueba`], { stdio: 'ignore' });
    const station = async () => (await api('GET', 'radio/stations')).body.find((s) => s.id === 'prueba');
    await until('the booth on the air', async () => (await station()).live.onAir);
    const listen = await fetch(`http://127.0.0.1:${RADIO}${(await station()).listenPath}`);
    let audio = 0;
    void (async () => { try { for await (const b of listen.body) audio += b.length; } catch { /* the radio was turned off */ } audio = -audio; })();
    await until('a listener hears it', async () => audio > 60000);
    check('a booth is on the air and a listener hears it beside the TV channel', !ended);

    for (const [w, h] of [[1366, 900], [375, 812]]) {
      await page.setViewportSize({ width: w, height: h });
      for (const p of ['', 'radio/stations', 'radio/audience', 'radio/settings']) {
        await page.goto(URL + '#/' + p); await sleep(500);
        const over = await sideways();
        if (over > 0) check(`#/${p} fits ${w} px`, false, `${over} px over`);
        await shot(`4-${w}-${p.replace('/', '-') || 'home'}`);
      }
      check(`the pages fit ${w} px`, true);
    }

    // Off again, from the phone: it asks first.
    await page.goto(URL + '#/radio/settings');
    await page.getByTestId('radio-power').getByText('Nodo Radio en este servidor').click();
    await page.getByRole('alertdialog').getByRole('button', { name: 'Apagar', exact: true }).click();
    await until('the radio off', async () => (await api('GET', 'info')).body.off?.includes('radio'));
    await until('the listener let go', async () => audio < 0);
    const closed = await fetch(`http://127.0.0.1:${RADIO}/`).then(() => false, () => true);
    check('turned off, the port closes and the station stays saved', closed && (await station())?.name === 'Radio Prueba');

    const before = bytes; await sleep(1500);
    check('the TV channel played through all of it', !ended && bytes > before && gap < 1000, `${(bytes / 1e6).toFixed(1)} MB, longest wait ${gap} ms ${ended}`);
    check('no script errors', errors.length === 0, errors.join(' | '));
  } catch (e) {
    check('finished', false, String(e));
  } finally {
    if (booth) booth.kill();
    viewer.abort();
    if (browser) await browser.close();
  }
  console.log(log.join('\n'));
  process.exitCode = log.some((l) => l.startsWith('FAIL')) ? 1 : 0;
})();

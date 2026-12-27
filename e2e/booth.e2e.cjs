// Nodo Radio Cabina, as its cloud booth, against a real «Radio» agent; the test starts both with empty folders. The
// booth asks for its password, takes the music of a folder, plays it by itself, sends it to the station and says what
// plays; then lists, advertising with its report, events, carts, the copy of the settings, and every page on a phone.
// Needs FFmpeg on the PATH.
// NODO_RADIO_BIN=/path/to/nodo-radio NODO_BOOTH_BIN=/path/to/nodo-radio-encoder node e2e/booth.e2e.cjs
//   (build: go build ./cmd/nodo-radio in agent, go build -o nodo-radio-encoder . in apps/radio-encoder)
const { chromium } = require('playwright');
const { spawn, spawnSync } = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const AGENT = process.env.NODO_RADIO_BIN || '/tmp/nodo-radio';
const BOOTH = process.env.NODO_BOOTH_BIN || '/tmp/nodo-radio-encoder';
const PORT = Number(process.env.NODO_PORT || '9988');
const RADIO = Number(process.env.NODO_RADIO_PORT || '18100');
const AGENT_URL = `http://127.0.0.1:${PORT}/`;
const URL = `http://127.0.0.1:${PORT + 1}/`;
const SHOTS = process.env.SHOTS || '';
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

const tone = (file, hz, secs, title, artist = '') => {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const r = spawnSync('ffmpeg', ['-hide_banner', '-loglevel', 'error', '-y', '-f', 'lavfi', '-i', `sine=frequency=${hz}:duration=${secs}`, '-ac', '2',
    '-metadata', `title=${title}`, '-metadata', `artist=${artist}`, '-c:a', 'libmp3lame', '-b:a', '128k', file], { stdio: 'ignore' });
  if (r.status !== 0) throw new Error('this test needs FFmpeg');
  return file;
};

(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nodo-booth-'));
  const agent = spawn(AGENT, ['-listen', `127.0.0.1:${PORT}`, '-data', path.join(dir, 'agent')], { stdio: 'ignore' });
  let booth = null;
  let page = null;
  const stop = () => { if (booth) booth.kill(); agent.kill(); };
  try {
    const music = path.join(dir, 'música');
    tone(path.join(music, 'Éxitos', '1.mp3'), 300, 25, 'Uno', 'Ana');
    tone(path.join(music, 'Éxitos', '2.mp3'), 400, 25, 'Dos', 'Beto');
    tone(path.join(music, 'Baladas', '3.mp3'), 500, 25, 'Tres', 'Caro');
    const spot = tone(path.join(dir, 'cuñas', 'espiga.mp3'), 700, 2, 'Cuña');

    // A station to send to.
    let token = '';
    await until('the agent token', async () => { token = fs.readFileSync(path.join(dir, 'agent', 'token'), 'utf8').trim(); return token !== ''; });
    await until('the agent', () => fetch(AGENT_URL).then((r) => r.ok));
    const api = (method, p, body) => fetch(AGENT_URL + 'api/v1/' + p, {
      method, headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined,
    }).then(async (r) => ({ status: r.status, body: await r.json().catch(() => null) }));
    const { body: cur } = await api('GET', 'radio/settings');
    await api('PUT', 'radio/settings', { port: RADIO, shoutcastPort: -1, burstMs: cur.burstMs, metaInt: cur.metaInt, maxListeners: 0, srtPort: 0 });
    const made = await api('POST', 'radio/stations', { id: 'prueba', name: 'Radio Prueba', inputs: [{ id: 'main', name: 'Estudio', priority: 10 }] });
    if (made.status >= 300) throw new Error(`station: ${made.status} ${JSON.stringify(made.body)}`);
    const station = async () => (await api('GET', 'radio/stations')).body[0];
    const key = (await station()).inputs[0].password;

    const settings = path.join(dir, 'booth', 'cabina.json');
    fs.mkdirSync(path.dirname(settings));
    const set = spawnSync(BOOTH, ['password', '-settings', settings], { input: PASSWORD + '\n' });
    check('the booth takes its password from the standard input', set.status === 0 && !fs.readFileSync(settings, 'utf8').includes(PASSWORD));
    // It starts on the test tone: a new booth would listen to this computer's microphone.
    fs.writeFileSync(settings, JSON.stringify({ ...JSON.parse(fs.readFileSync(settings, 'utf8')), input: 'tone' }));
    booth = spawn(BOOTH, ['serve', '-listen', `127.0.0.1:${PORT + 1}`, '-settings', settings, '-ffmpeg', 'ffmpeg'], { stdio: 'ignore' });
    await until('the booth', () => fetch(URL).then((r) => r.ok));

    const browser = await chromium.launch({ args: ['--mute-audio'] });
    page = await (await browser.newContext({ viewport: { width: 1280, height: 900 }, acceptDownloads: true })).newPage();
    page.setDefaultTimeout(15000);
    const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
    const T = (id) => page.getByTestId(id);
    // On a phone, what is not at the thumb is under «Más».
    const nav = async (id) => {
      if (!(await T('booth-nav-' + id).isVisible()) && await T('booth-nav-more').isVisible()) await T('booth-nav-more').click();
      await T('booth-nav-' + id).click();
    };

    // With SHOTS=<folder>, pictures of the screens on a computer and on a phone, to look at.
    const shot = async (name) => {
      for (const [k, size] of Object.entries({ pc: { width: 1280, height: 900 }, phone: { width: 375, height: 760 } })) {
        await page.setViewportSize(size);
        await sleep(400);
        await page.screenshot({ path: path.join(SHOTS, `booth-${name}-${k}.png`) });
      }
      await page.setViewportSize({ width: 1280, height: 900 });
      await sleep(300);
    };

    // The way in.
    await page.goto(URL);
    check('nothing is told without the password', (await fetch(URL + 'api/state')).status === 401);
    await T('booth-password').fill('not the password');
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await page.getByText('La clave no es esa').waitFor();
    check('a wrong password is refused', true);
    await T('booth-password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await T('booth-onair').waitFor();
    check('the right one opens the booth', true);

    // The music, and the automation as what goes on the air.
    await nav('library'); // with no folders yet, it opens on them
    if (SHOTS) await shot('library-empty');
    await T('booth-library-folder').fill(music);
    await T('booth-library-add').click();
    await until('the tracks', async () => (await T('booth-library-tracks').locator('li').count()) === 3, 30000);
    check('a folder of music is read, with its tags', /Uno/.test(await T('booth-library-tracks').innerText()));
    check('its subfolders are categories', /Baladas/.test(await T('booth-library-categories').innerText()));

    // A category made where it is needed, a clock with nothing yet, and filled with songs of two folders. The files of
    // the person stay where they are.
    const files = () => fs.readdirSync(music, { recursive: true }).map(String).sort().join('|');
    const filesBefore = files();
    await nav('auto');
    await T('booth-auto-tab-rotation').click();
    if (SHOTS) await shot('rotation-empty');
    await T('booth-clocks-first').click();
    await T('booth-clock-name-0').fill('Otra hora');
    await page.getByRole('button', { name: String((new Date().getHours() + 12) % 24).padStart(2, '0'), exact: true }).click();
    await T('booth-category-new').first().click();
    await T('booth-category-name').fill('éxitos');
    await T('booth-category-create').click();
    await page.getByText('Ya hay una categoría con ese nombre').waitFor();
    check('a category is not made twice', true);
    await T('booth-category-name').fill('Mañaneras');
    await T('booth-category-create').click();
    const songs = T('booth-category-songs');
    await songs.getByText('Tres').click();
    await songs.getByText('Uno').click();
    await songs.getByText('2 temas').waitFor();
    if (SHOTS) await shot('category-songs');
    await T('booth-category-save').click();
    await songs.waitFor({ state: 'detached' });
    await page.getByText('Mañaneras', { exact: true }).first().waitFor();
    if (SHOTS) await shot('clock');
    await T('booth-clocks-save').click();
    await T('booth-clocks').getByText('1. Mañaneras').waitFor();
    check('a category is made and filled from the rotation clock', true);
    await T('booth-auto-tab-player').click();
    await nav('library');
    await T('booth-library-tab-categories').click();
    const cats = T('booth-categories');
    await until('the category in the library', async () => /Mañaneras\s+2 temas/.test(await cats.innerText()));
    if (SHOTS) await shot('categories');
    await T('booth-category-new').click();
    await T('booth-category-name').fill('De prueba');
    await T('booth-category-create').click();
    await page.getByRole('button', { name: 'Cancelar', exact: true }).click();
    await cats.getByText('Sin temas todavía').waitFor();
    check('one with no songs yet stays', /De prueba/.test(await cats.innerText()));
    await cats.locator('li', { hasText: 'De prueba' }).getByTestId('booth-category-remove').click();
    await T('booth-confirm-remove').click();
    await cats.getByText('De prueba').waitFor({ state: 'detached' });
    check('and can be removed', true);
    check('the files are where they were', files() === filesBefore);
    await T('booth-library-tab-tracks').click();

    await nav('audio');
    await T('booth-input').getByRole('button').click();
    await page.getByRole('option', { name: 'Automatización de la cabina' }).click();

    // The station: with nothing to send to, «Al aire» leads to where it is added, and its address fills everything.
    await nav('onAir');
    if (SHOTS) await shot('on-air-empty');
    await T('booth-add-output').click();
    const form = T('booth-output-form');
    if (SHOTS) await shot('output-empty');
    await T('booth-output-paste').fill(`http://127.0.0.1:${RADIO}/prueba`);
    await form.getByText('le falta la clave').waitFor();
    check('an address without the password says so', !(await T('booth-output-save').isEnabled()));
    await T('booth-output-paste').fill(`icecast://source:${key}@127.0.0.1:${RADIO}/prueba?name=${encodeURIComponent('Radio Prueba · Estudio')}`);
    await form.getByText('127.0.0.1, emisora prueba').waitFor();
    check('the pasted address fills everything, the name too', await T('booth-output-name').inputValue() === 'Radio Prueba · Estudio');
    await T('booth-output-test').click();
    await T('booth-probe-result').waitFor();
    check('and is tested right there', !(await station()).live.onAir && !/no aceptó|no contesta|rechazó/.test(await T('booth-probe-result').innerText()));
    if (SHOTS) await shot('output-tested');
    await T('booth-output-by-hand').click();
    check('its server can be changed by hand', await T('booth-output-host').inputValue() === '127.0.0.1');
    await T('booth-output-name').fill('Principal');
    await form.getByRole('radio', { name: 'MP3' }).click();
    await T('booth-output-save').click();
    await form.waitFor({ state: 'detached' });
    await T('booth-output-go').waitFor();
    if (SHOTS) await shot('outputs');
    await nav('network');
    await T('booth-network-tab-test').click();
    await T('booth-probe').click();
    await T('booth-probe-result').waitFor();
    check('the connection is tested without going on the air', !(await station()).live.onAir && !/no aceptó|no contesta|rechazó/.test(await T('booth-probe-result').innerText()));
    await nav('auto');
    await T('booth-auto-play').click();
    await T('booth-auto-now').waitFor();
    await nav('onAir');
    await T('booth-onair').click();
    await page.getByRole('button', { name: 'Cancelar', exact: true }).click();
    await sleep(1500);
    check('a stray click does not go on the air', !(await station()).live.onAir);
    await T('booth-onair').click(); await T('booth-confirm-remove').click();
    await until('the station on the air', async () => (await station()).live.onAir, 20000);
    check('the booth puts the station on the air', true);
    await until('the title', async () => /^(Ana|Beto|Caro) - (Uno|Dos|Tres)$/.test((await station()).live.title || ''), 20000);
    check('with the song that plays as its title', true, (await station()).live.title);

    // Skipping, and a list.
    await nav('auto');
    const before = (await station()).live.title;
    await T('booth-auto-next').click();
    await until('another title', async () => { const t = (await station()).live.title; return t && t !== before; }, 20000);
    check('«Siguiente» goes to another song, title included', true);
    await nav('lists');
    await T('booth-lists-add').click();
    await T('booth-list-name').fill('Programa de la tarde');
    await T('booth-list-search').fill('Tres');
    await page.getByLabel(/^Agregar Caro/).click();
    await T('booth-list-save').click();
    await T('booth-lists').waitFor();
    check('a list is saved', /Programa de la tarde/.test(await T('booth-lists').innerText()));

    // A spot in a break, played now, and its line in the report.
    await nav('ads');
    await T('booth-ads-tab-spots').click();
    await T('booth-spot-add').click();
    await T('booth-spot-advertiser').fill('La Espiga');
    await T('booth-spot-path').fill(spot);
    await T('booth-spot-save').click();
    await T('booth-spots').waitFor();
    await T('booth-ads-tab-breaks').click();
    await T('booth-break-add').click();
    await T('booth-break-name').fill('Tanda');
    await T('booth-break-add-spot').click();
    const choice = page.getByRole('option').first();
    if (await choice.isVisible().catch(() => false)) await choice.click();
    await T('booth-break-save').click();
    await T('booth-breaks').waitFor();
    await T('booth-break-play').first().click();
    await nav('auto');
    await sleep(500);
    await T('booth-auto-next').click(); // the break waits for the song's end
    await sleep(6000);
    await nav('ads');
    await T('booth-ads-tab-report').click();
    await until('the spot in the report', async () => /La Espiga/.test(await T('booth-report-totals').innerText()), 15000);
    check('a spot that went out is in its advertiser\'s report', /1 emisión/.test(await T('booth-report-totals').innerText()), (await T('booth-report-totals').innerText()).replace(/\s+/g, ' ').slice(0, 100));

    // The time: said now over the music, and every hour, with the booth's own voice.
    await nav('auto');
    await T('booth-auto-time').click();
    await T('booth-auto-tab-log').click();
    await until('the time in the log', async () => /La hora \(\d\d:\d\d\)/.test(await T('booth-auto-log').innerText()), 15000);
    check('the booth says the time over the music', (await station()).live.onAir);
    await T('booth-auto-tab-player').click();
    await nav('events');
    await T('booth-events-add').click();
    await T('booth-event-action').getByRole('button').click();
    await page.getByRole('option', { name: 'Decir la hora' }).click();
    check('saying the time asks for no files', await T('booth-event-path').count() === 0);
    await T('booth-event-save').click();
    await T('booth-events').waitFor();
    check('and is every hour', /10:00/.test(await T('booth-events').innerText()) && /Cada hora/.test(await T('booth-events').innerText()));

    // An event and a cart.
    await nav('events');
    await T('booth-events-add').click();
    await T('booth-event-time').fill('06:30');
    await T('booth-event-path').fill(spot);
    await T('booth-event-save').click();
    await T('booth-events').waitFor();
    check('an event is saved with its hour', /06:30/.test(await T('booth-events').innerText()));
    await nav('carts');
    await T('booth-carts-edit').click();
    await T('booth-cart-path-0').fill(path.join(music, 'Baladas', '3.mp3'));
    await T('booth-carts-save').click();
    await T('booth-cart-0').click();
    await until('the cart', () => T('booth-carts-stop').isEnabled());
    check('a cart sounds over the music', true);
    await T('booth-carts-stop').click();
    await until('the cart to stop', () => T('booth-carts-stop').isDisabled());
    check('and stops', (await station()).live.onAir);

    // The copy of the settings.
    await nav('settings');
    await T('booth-settings-tab-backup').click();
    const [dl] = await Promise.all([page.waitForEvent('download'), T('booth-backup-save').click()]);
    const copy = path.join(dir, 'copia.json');
    await dl.saveAs(copy);
    const saved = JSON.parse(fs.readFileSync(copy, 'utf8'));
    check('the copy carries the outputs and leaves the booth\'s password', saved.settings.outputs.length === 1 && !saved.settings.login);
    const restore = async () => { await T('booth-backup-file').setInputFiles(copy); await T('booth-confirm-remove').click(); };
    await restore();
    await page.getByText('sácala del aire antes').waitFor();
    check('it is not restored on the air', true);
    await nav('onAir');
    await T('booth-onair').click(); await T('booth-confirm-remove').click();
    await until('off the air', async () => !(await station()).live.onAir, 20000);
    check('the booth leaves the air', true);
    await nav('settings');
    await restore();
    await page.getByText('Copia restaurada').waitFor();
    check('off the air it is', true);

    // A phone: nothing scrolls sideways.
    await page.setViewportSize({ width: 375, height: 812 });
    for (const id of ['onAir', 'auto', 'carts', 'events', 'ads', 'library', 'lists', 'audio', 'outputs', 'network', 'settings']) {
      await nav(id);
      let wide = 0;
      const tabs = page.locator('main').getByRole('tab');
      for (let i = 0; i < Math.max(1, await tabs.count()); i++) {
        if (await tabs.count()) await tabs.nth(i).click();
        await page.waitForTimeout(300);
        wide = Math.max(wide, await page.evaluate(() => Math.max(...[document.documentElement, ...document.querySelectorAll('main, [role=tablist]')].map((e) => e.scrollWidth - e.clientWidth))));
      }
      check(`«${id}» fits a phone`, wide <= 0, `${wide}px`);
    }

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

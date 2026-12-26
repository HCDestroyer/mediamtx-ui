// The page of Nodo Enlace against a simulated program: node e2e/enlace.e2e.cjs <address the program gives>
const { chromium } = require('playwright');
const [url, shots] = [process.argv[2], process.env.NODO_SHOTS];
let failed = 0;
const check = (name, ok, more = '') => { if (!ok) failed++; console.log(`${ok ? 'PASS' : 'FAIL'}: ${name}${ok ? '' : ` ${more}`}`); };

const wave = (of, n = 40) => Array.from({ length: n }, (_, i) => Math.round((of + Math.sin(i / 3 + of) * of * 0.2) * 100) / 100);
const link = (id, name, kind, state, mbps, share, rttMs, lossPct) => ({ id, name, kind, use: '', state, mbps, share, rttMs, lossPct, bytes: mbps * 9e6, history: wave(mbps) });
const net = (id, name, kind, ip, more = {}) => ({ id, name, kind, ip, use: '', virtual: false, gateway: true, ...more });

const plan = (height, video, by) => ({ encoder: { id: 'nvenc', name: 'NVIDIA GeForce GTX 1650', hevc: false }, preset: 'p5', width: height * 16 / 9, height, rate: { num: 30, den: 1 }, video, audio: 160, by });

function program() {
  const s = {
    gear: { cpu: 'Intel Core i7-8700K', threads: 12, memoryMB: 22693, gpus: [{ name: 'NVIDIA GeForce GTX 1650', maker: 'nvidia', memoryMB: 3935 }] }, plan: plan(1080, 5550, 'links'), short: false, measuring: false, canHevc: true,
    version: '0.1.0', settings: { address: '', port: 9710, obsHost: '127.0.0.1:4455' }, hasObsPassword: false, running: false, obs: { connected: false, streaming: false, ready: false, dropped: 0, frames: 0 },
    networks: [net('Wi-Fi', 'Wi-Fi', 'wifi', '192.168.1.20'), net('Ethernet', 'Ethernet', 'cable', '10.0.0.5'), net('Ethernet 3', 'Teléfono por USB', 'mobile', '192.168.42.10'),
      net('vEthernet (WSL)', 'vEthernet (WSL)', 'other', '172.20.0.1', { virtual: true, use: 'off' })],
  };
  const calls = [];
  const state = () => {
    const live = s.running && s.obs.streaming;
    const on = (n) => n.use !== 'off';
    s.networks.forEach((n) => { n.use = s.settings.uses?.[n.id] ?? (n.virtual ? 'off' : ''); });
    const rates = { 'Wi-Fi': [3.1, 52, 24, 0.4], Ethernet: [1.9, 31, 46, 0], 'Ethernet 3': [1.0, 17, 88, 2.3] };
    s.status = !s.running ? undefined : {
      listen: '127.0.0.1:9710', connected: true, source: live, since: Math.floor(Date.now() / 1000) - 754, mbps: live ? 6 : 0, bytes: 5.4e8,
      links: s.networks.map((n) => ({ ...link(n.id, n.name, n.kind, !on(n) ? 'off' : live ? 'live' : 'idle', ...(rates[n.id] ?? [0, 0, 0, 0])), use: n.use })),
    };
    s.source = s.settings.address ? { url: 'srt://127.0.0.1:9710?latency=2000000&mode=caller&passphrase=abcdefghjk23&pkt_size=1316&streamid=movil', port: 9710, streamid: 'movil', passphrase: 'abcdefghjk23', latency: 2000, server: 'tv.example:5000', lan: s.settings.network ? '192.168.1.20' : undefined } : undefined;
    return s;
  };
  return { s, calls, answer: async (route) => {
    const r = route.request();
    const path = new URL(r.url()).pathname.replace('/api/', '');
    if (r.method() !== 'GET') calls.push(path);
    let error = '';
    if (path === 'settings') {
      const { obsPassword, ...set } = r.postDataJSON();
      if (set.address && !set.address.startsWith('srtla://')) error = 'the address is not one of a reception';
      else {
        Object.assign(s.settings, set);
        if (obsPassword) s.hasObsPassword = true;
        s.obs = { ...s.obs, connected: Boolean(set.obs && s.hasObsPassword), version: '31.0.0', dropped: 2, error: set.obs && !s.hasObsPassword ? 'OBS did not take the password' : undefined };
      }
    } else if (path === 'connect') s.running = true;
    else if (path === 'measure') {
      s.measuring = true;
      setTimeout(() => {
        s.measuring = false;
        s.settings.measured = [{ id: 'Wi-Fi', name: 'Wi-Fi', mbps: 8.4 }, { id: 'Ethernet', name: 'Ethernet', mbps: 3.1 }, { id: 'Ethernet 3', name: 'Teléfono por USB', mbps: 0 }];
        s.settings.measuredAt = 1782400000;
        s.plan = { ...plan(1080, 7450), rate: { num: 60, den: 1 } };
      }, 1200);
    } else if (path === 'obs/find') {
      s.settings.obs = true;
      s.hasObsPassword = true;
      s.obs = { ...s.obs, connected: true, version: '32.0.1', profile: 'Mis eventos', error: undefined };
    } else if (path === 'obs/restore') s.obs = { ...s.obs, ready: false, own: false, profile: 'Mis eventos' };
    else if (path === 'obs/lighten') {
      s.obs.trouble = undefined;
      s.settings.using = s.plan = plan(720, 3500, 'computer');
    }
    else if (path === 'disconnect') s.running = false;
    else if (path === 'obs/setup') {
      s.obs = { ...s.obs, ready: true, own: true, profile: 'Nodo Enlace' };
      s.settings.using = s.plan;
      s.settings.userProfile = 'Mis eventos';
    }
    else if (path === 'obs/start') s.obs.streaming = true;
    else if (path === 'obs/stop') s.obs.streaming = false;
    await route.fulfill(error ? { status: 422, json: { error } } : { json: state() });
  } };
}

(async () => {
  const browser = await chromium.launch();
  for (const [name, viewport] of [['desktop', { width: 1180, height: 800 }], ['narrow', { width: 420, height: 760 }]]) {
    const page = await (await browser.newContext({ viewport, locale: 'es' })).newPage();
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    page.on('console', (m) => { if (m.type() === 'error' && !/422/.test(m.text())) errors.push(m.text()); });
    const p = program();
    await page.route('**/api/**', p.answer);
    await page.goto(url);
    const wide = async (what) => check(`${name}: ${what} fits the width`, await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
    const shot = async (what) => { if (shots) await page.screenshot({ path: `${shots}/enlace-${name}-${what}.png`, fullPage: true }); };
    const how = () => page.getByTestId('status').getAttribute('data-how');

    await page.getByTestId('status').waitFor();
    check(`${name}: without a destination it cannot connect`, await page.getByTestId('connect').isDisabled());
    check(`${name}: the real networks are in sight, the virtual ones apart`, (await page.locator('[data-testid=link]:visible').count()) === 3 && await page.getByTestId('rest').isVisible());
    await wide('the first time'); await shot('first');
    await page.getByTestId('address').fill('http://tv.example');
    await page.getByTestId('address-save').click();
    check(`${name}: an address of something else is explained`, await page.getByText('Esa dirección no es de una recepción').first().waitFor({ timeout: 3000 }).then(() => true, () => false));
    await page.getByTestId('address').fill('srtla://tv.example:5000?streamid=movil&passphrase=abcdefghjk23&latency=2000');
    await page.getByTestId('address-save').click();
    await page.getByTestId('server').waitFor();
    check(`${name}: the destination shows its server and not its key`, (await page.getByTestId('server').textContent()) === 'tv.example:5000');
    await page.getByTestId('connect').click();
    await page.waitForFunction(() => document.querySelector('[data-testid=status]').dataset.how === 'ready');

    await page.getByText('Controlar OBS desde aquí').click();
    await page.getByTestId('obs-login').waitFor();
    await page.getByTestId('obs-manual').click();
    check(`${name}: OBS can also be told by hand`, await page.getByTestId('obs-password').waitFor({ timeout: 3000 }).then(() => true, () => false));
    await wide('the sign in of OBS'); await shot('login');
    await page.getByTestId('obs-find').click();
    await page.getByTestId('obs-setup').click();
    await wide('the question'); await page.waitForTimeout(300); await shot('ask');
    check(`${name}: OBS is not touched before saying yes`, !p.calls.includes('obs/setup'));
    check(`${name}: the question says the quality`, await page.getByRole('alertdialog').getByText('1080p · 30 cuadros · 5,6 Mbps').or(page.getByRole('alertdialog').getByText('1080p · 30 cuadros · 5,5 Mbps')).isVisible());
    await page.getByRole('alertdialog').getByRole('button', { name: 'Configurar OBS para usar Enlace' }).click();
    await page.getByTestId('obs-restore').waitFor();
    check(`${name}: without measuring it says so`, await page.getByText('aún no se han medido').isVisible());
    await page.getByTestId('measure').click();
    await page.getByText('Midiendo').waitFor();
    await page.getByTestId('measured').waitFor();
    check(`${name}: the links together, and the one that did not answer`, await page.getByText('Juntas dan 11,5 Mbps').isVisible() && await page.getByText('No respondió').isVisible());
    await page.getByTestId('outdated').waitFor();
    await wide('what was measured'); await shot('measured');
    await page.getByTestId('apply').click();
    await page.getByTestId('outdated').waitFor({ state: 'detached' });
    await page.getByRole('radio', { name: 'Más movimiento' }).click();
    await page.waitForTimeout(200);
    check(`${name}: what the picture is for`, p.s.settings.want === 'motion' && await page.getByText('Para deportes').isVisible());
    await page.getByTestId('obs-start').click();
    await page.waitForFunction(() => document.querySelector('[data-testid=status]').dataset.how === 'live');
    await page.waitForTimeout(400);
    check(`${name}: each link says what it carries`, (await page.locator('[data-testid=link][data-state=live]').count()) === 3 && await page.getByText('52 % de la señal').isVisible());
    await wide('while it streams'); await shot('live');

    check(`${name}: nothing to measure while it streams`, await page.getByTestId('measure').isDisabled());
    p.s.obs.video = 3200;
    check(`${name}: it says that the quality went down`, await page.getByText('Bajó a 3,2 Mbps').waitFor({ timeout: 4000 }).then(() => true, () => false));
    p.s.obs.trouble = 'encode';
    await page.getByTestId('obs-trouble').waitFor();
    await wide('a computer that does not manage'); await shot('trouble');
    await page.getByTestId('obs-lighten').click();
    check(`${name}: the cut is told first`, await page.getByText('se corta unos segundos').isVisible() && !p.calls.includes('obs/lighten'));
    await page.getByRole('alertdialog').getByRole('button', { name: 'Usar una más ligera' }).click();
    await page.getByTestId('obs-trouble').waitFor({ state: 'detached' });
    p.s.settings.fixed = true;
    p.s.short = true;
    check(`${name}: links that are not enough are told`, await page.getByTestId('short').waitFor({ timeout: 4000 }).then(() => true, () => false));
    p.s.short = false;

    const phone = page.locator('[data-testid=link][data-id="Ethernet 3"]');
    await phone.getByRole('radio', { name: 'Reserva' }).click();
    await page.waitForTimeout(200);
    check(`${name}: a link is left in reserve`, p.s.settings.uses['Ethernet 3'] === 'reserve' && p.s.settings.address.startsWith('srtla://'));
    for (const id of ['Ethernet', 'Ethernet 3']) await page.locator(`[data-testid=link][data-id="${id}"]`).getByRole('radio', { name: 'No usar' }).click();
    await page.waitForFunction(() => document.querySelector('[data-testid=status]').dataset.how === 'weak');
    check(`${name}: with one link left it warns`, (await how()) === 'weak');

    await page.getByRole('radio', { name: 'vMix y otros' }).click();
    check(`${name}: the data for the others`, await page.getByTestId('other').getByText('abcdefghjk23', { exact: true }).isVisible() && /^srt:\/\/127\.0\.0\.1:9710/.test(await page.getByTestId('source-url').textContent()));
    check(`${name}: and the quality that suits it`, await page.getByTestId('advised').getByText('1280 × 720').isVisible());
    await page.getByTestId('more').click();
    await page.getByText('Recibir también de otros equipos de la red').click();
    await page.getByTestId('lan').waitFor();
    await page.waitForTimeout(400);
    await wide('the options'); await shot('other');
    await page.getByTestId('connect').click();
    await page.waitForFunction(() => document.querySelector('[data-testid=status]').dataset.how === 'off');
    check(`${name}: no errors in the page`, errors.length === 0, errors.join(' | '));
    await page.close();
  }
  await browser.close();
  console.log(failed ? `${failed} FAILED` : 'all passed');
  process.exit(failed ? 1 : 0);
})().catch((e) => { console.log('FAIL:', e.message); process.exit(1); });

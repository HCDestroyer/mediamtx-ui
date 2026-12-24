// The remote control of Nodo Radio Cabina: a booth with its own computer's screen, and a phone that pairs with it over
// TLS as the app does (the code, both proofs, its token), drives the air, speaks over it, and is taken out.
//
// NODO_BOOTH_BIN=/path/to/nodo-radio-encoder node e2e/booth-remote.e2e.cjs
const { chromium } = require('playwright');
const { spawn, spawnSync } = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const https = require('https');
const net = require('net');
const os = require('os');
const path = require('path');

const BOOTH = process.env.NODO_BOOTH_BIN || '/tmp/nodo-radio-encoder';
const PORT = Number(process.env.NODO_PORT || '9992');
const URL_ = `http://127.0.0.1:${PORT}/`;
const PASSWORD = crypto.randomBytes(12).toString('hex'); // of a throwaway booth
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);
const until = async (what, f, ms = 10000) => {
  const end = Date.now() + ms;
  for (;;) {
    try { if (await f()) return; } catch { /* not yet */ }
    if (Date.now() > end) throw new Error('timeout: ' + what);
    await new Promise((r) => setTimeout(r, 150));
  }
};

// call is the app's own request: it takes any certificate and says which one it saw.
const call = (port, p, body) => new Promise((resolve, reject) => {
  let finger = '';
  const req = https.request({ host: '127.0.0.1', port, path: p, method: 'POST', agent: false, rejectUnauthorized: false, headers: { 'Content-Type': 'application/json' } }, (res) => {
    let b = '';
    res.on('data', (d) => { b += d; });
    res.on('end', () => resolve({ status: res.statusCode, body: b, finger }));
  });
  req.on('socket', (s) => s.on('secureConnect', () => { finger = crypto.createHash('sha256').update(s.getPeerCertificate().raw).digest('hex'); }));
  req.on('error', reject);
  req.end(JSON.stringify(body));
});
const proof = (code, side, finger, nonce, theirs) => crypto.createHmac('sha256', code).update([side, finger, nonce, theirs].join('\n')).digest('hex');

(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nodo-remote-'));
  // A server that takes whatever it is sent: without one the booth is not on the air.
  const sink = net.createServer((c) => { c.once('data', () => c.write('HTTP/1.0 200 OK\r\n\r\n')); c.on('data', () => {}); c.on('error', () => {}); });
  await new Promise((r) => sink.listen(0, '127.0.0.1', r));
  const settings = path.join(dir, 'cabina.json');
  spawnSync(BOOTH, ['password', '-settings', settings], { input: PASSWORD + '\n' });
  const booth = spawn(BOOTH, ['serve', '-remote', '-listen', `127.0.0.1:${PORT}`, '-settings', settings, '-ffmpeg', 'ffmpeg'], { stdio: 'ignore' });
  let page = null;
  try {
    await until('the booth', () => fetch(URL_).then((r) => r.ok));
    const browser = await chromium.launch({ args: ['--mute-audio', '--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'] });
    const errors = [];
    page = await (await browser.newContext({ viewport: { width: 1280, height: 900 } })).newPage();
    page.setDefaultTimeout(15000);
    page.on('pageerror', (e) => errors.push(String(e)));
    const T = (id) => page.getByTestId(id);
    await page.goto(URL_);
    await T('booth-password').fill(PASSWORD);
    await page.getByRole('button', { name: 'Entrar', exact: true }).click();
    await T('booth-nav-settings').click();
    await T('booth-settings-tab-remote').click();
    // Not this computer's microphone: a tone.
    await page.evaluate(async (port) => {
      const s = await (await fetch('/api/settings')).json();
      const outputs = [{ id: 'o1', name: 'Principal', url: `icecast://source:x@127.0.0.1:${port}/vivo`, codec: 'mp3', kbps: 96 }];
      await fetch('/api/settings', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ...s, input: 'tone', outputs }) });
    }, sink.address().port);

    // The computer shows a code.
    const card = T('booth-remote');
    check('the remote control is off until someone turns it on', !(await T('booth-remote-pair').isVisible()));
    await card.getByText('Permitir celulares').click();
    await T('booth-remote-pair').click();
    await T('booth-remote-pairing').locator('svg').first().waitFor();
    const code = (await T('booth-remote-code').innerText()).replaceAll('-', '').trim();
    const port = Number((await T('booth-remote-address').innerText()).split(':').pop());
    check('it shows a QR, its address and a key', code.length === 12 && port > 1024);
    if (process.env.NODO_SHOTS) await page.screenshot({ path: path.join(process.env.NODO_SHOTS, 'remote-pair.png') });

    // The phone pairs.
    const nonce = crypto.randomBytes(16).toString('hex');
    const hello = await call(port, '/api/pair/hello', { nonce });
    const { nonce: theirs, proof: shown } = JSON.parse(hello.body);
    check('the booth proves it knows the key, over its certificate', shown === proof(code, 'booth', hello.finger, nonce, theirs));
    const bad = await call(port, '/api/pair', { nonce, proof: proof('ABCDEFGHJKLM', 'phone', hello.finger, nonce, theirs), name: 'Otro' });
    check('a wrong key does not pair', bad.status === 403);
    const paired = await call(port, '/api/pair', { nonce, proof: proof(code, 'phone', hello.finger, nonce, theirs), name: 'Celular de Ana' });
    check('the right one gives the phone its own token', paired.status === 200);
    await T('booth-remote-phones').getByText('Celular de Ana').waitFor();
    check('the computer lists it', true);

    // The phone's screen: the app puts the token as a cookie and opens the booth's own interface.
    const phone = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, ignoreHTTPSErrors: true });
    const base = `https://127.0.0.1:${port}/`;
    await phone.addCookies([{ name: 'nodo_booth', value: JSON.parse(paired.body).token, url: base, secure: true, httpOnly: true }]);
    const p = await phone.newPage();
    p.setDefaultTimeout(15000);
    p.on('pageerror', (e) => errors.push('phone: ' + e));
    const P = (id) => p.getByTestId(id);
    await p.goto(base);
    await P('booth-onair').waitFor();
    check('the phone opens the booth without a password', true);
    await P('booth-nav-more').click();
    await p.waitForTimeout(400); // the sheet comes up
    check('without what belongs to the computer', await P('booth-nav-lists').isVisible() && !(await P('booth-nav-outputs').count()) && !(await P('booth-nav-settings').count()));
    if (process.env.NODO_SHOTS) await p.screenshot({ path: path.join(process.env.NODO_SHOTS, 'phone-more.png') });
    check('the back button closes the menu first', await p.evaluate(() => window.cabinaBack()) === true);
    await P('booth-nav-lists').waitFor({ state: 'hidden' });
    for (const id of ['lists', 'library', 'ads']) {
      if (!(await P('booth-nav-' + id).isVisible())) await P('booth-nav-more').click();
      await P('booth-nav-' + id).click();
      await p.waitForTimeout(400);
      check(`«${id}» fits the phone`, (await p.evaluate(() => Math.max(...[document.documentElement, ...document.querySelectorAll('main')].map((e) => e.scrollWidth - e.clientWidth)))) <= 0);
    }
    check('the back button goes to the first page', await p.evaluate(() => window.cabinaBack()) === true);
    await P('booth-onair').click(); await P('booth-confirm-remove').click();
    await T('booth-nav-onAir').click();
    await until('the air', async () => (await T('booth-onair-badge').first().innerText()) === 'Al aire');
    check('the phone puts the booth on the air', true);
    check('and there it leaves the app', await p.evaluate(() => window.cabinaBack()) === false);

    // Speaking.
    await P('booth-talk-toggle').click();
    await p.getByText('Dejar de hablar').waitFor();
    const voice = () => p.evaluate(() => fetch('/api/talk').then((r) => r.json()));
    let peak = -100;
    await until('its voice', async () => { peak = Math.max(peak, (await voice()).peak); return peak > -40; });
    check('the phone speaks over the air', true, `${peak.toFixed(1)} dB`);
    await p.waitForTimeout(4000);
    check('and keeps speaking', (await voice()).on && await p.getByText('Dejar de hablar').isVisible());
    if (process.env.NODO_SHOTS) await p.screenshot({ path: path.join(process.env.NODO_SHOTS, 'phone-talk.png') });
    await P('booth-talk-toggle').click();
    await until('the end of the voice', async () => !(await voice()).on);
    check('until it stops', true);

    // The computer takes it out.
    await T('booth-nav-settings').click();
    await T('booth-settings-tab-remote').click();
    await T('booth-remote-phones').getByRole('button', { name: 'Quitar' }).click();
    await T('booth-confirm-remove').click();
    await p.getByText('ya no está vinculado').waitFor();
    check('a phone taken out is told so', true);

    check('no page errors', errors.length === 0, errors.join('|'));
    console.log(log.join('\n'));
    await browser.close();
    booth.kill();
    process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
  } catch (e) {
    console.log(log.join('\n'));
    if (page && process.env.NODO_SHOTS) await page.screenshot({ path: path.join(process.env.NODO_SHOTS, 'remote-fail.png') }).catch(() => undefined);
    console.error('FAIL', e.message);
    booth.kill();
    process.exit(1);
  }
})();

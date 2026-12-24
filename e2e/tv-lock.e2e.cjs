// The TV web's locked controls: the padlock stays where it is while it is held, its ring says how long is left, and
// the notice goes away by itself. Any agent with the iptv module; the lock works on every screen, so no subscriber.
// NODO_TV_URL=http://127.0.0.1:9985/tv/ node e2e/tv-lock.e2e.cjs
const { chromium } = require('playwright');
const TV = process.env.NODO_TV_URL || 'http://127.0.0.1:9985/tv/';
const SHOTS = process.env.NODO_SHOTS; // a directory for the pictures; none without it
const KEY = 'nodo.tv.lock';
let bad = 0;
const check = (name, ok, x = '') => { console.log(`${ok ? 'PASS' : 'FAIL'} ${name} ${x}`); if (!ok) bad++; };

(async () => {
  const browser = await chromium.launch(process.env.NODO_CHANNEL ? { channel: process.env.NODO_CHANNEL } : {});
  try {
    const page = await (await browser.newContext({ viewport: { width: 1280, height: 720 } })).newPage();
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    const shot = (n) => (SHOTS ? page.screenshot({ path: `${SHOTS}/lock-${n}.png` }) : null);
    const lock = () => page.evaluate((k) => localStorage.setItem(k, '1'), KEY);
    const locked = () => page.evaluate((k) => localStorage.getItem(k) === '1', KEY);
    const done = () => page.evaluate(() => {
      const s = document.querySelector('.lock-ring').style;
      return 1 - parseFloat(s.strokeDashoffset) / parseFloat(s.strokeDasharray);
    });
    const pad = page.locator('.lock-pad');
    const words = page.locator('.lock-words');
    await page.goto(TV);
    await page.waitForTimeout(1500);

    await lock();
    await page.mouse.click(300, 200);
    const place = await pad.boundingBox();
    check('a click shows the padlock and how to unlock', !!place && /mantenga el candado/.test(await words.innerText()));
    await shot('1-notice');
    await page.waitForTimeout(3300);
    check('nobody touches it: it hides, still locked', !(await pad.isVisible()) && await locked());

    const x = place.x + place.width / 2;
    const y = place.y + place.height / 2;
    await page.mouse.click(300, 200);
    await page.mouse.move(x, y);
    await page.mouse.down();
    for (let i = 0; i < 6; i++) { await page.waitForTimeout(230); await page.mouse.move(x + (i % 2) * 3, y); }
    const held = await pad.boundingBox();
    check('held, the padlock stays in its place', held.x === place.x && held.y === place.y);
    const part = await done();
    check('its ring says how much is done', part > 0.3 && part < 0.8, part.toFixed(2));
    await shot('2-held');
    await page.mouse.up();
    check('let go before time, it stays locked and the ring empties', await locked() && await done() === 0);
    await page.waitForTimeout(3300);
    check('and the notice hides again', !(await pad.isVisible()));

    await page.mouse.click(300, 200);
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.waitForTimeout(1000);
    await page.mouse.move(x + 150, y - 120);
    await page.waitForTimeout(2300);
    check('held 3 s it unlocks, even if the hand moves off it', !(await locked()));
    await shot('3-open');
    await page.mouse.up();
    await page.waitForTimeout(3300);
    check('and it goes away', !(await pad.isVisible()));

    await lock();
    await page.keyboard.press('ArrowUp');
    check('with the remote it says to hold OK', /mantenga OK/.test(await words.innerText()));
    await page.keyboard.down('Enter');
    await page.waitForTimeout(3300);
    await page.keyboard.up('Enter');
    check('OK held 3 s unlocks', !(await locked()));
    check('no script errors', errors.length === 0, errors.join(' | '));
  } finally {
    await browser.close();
  }
  process.exit(bad ? 1 : 0);
})().catch((e) => { console.log('FAIL', e.message); process.exit(1); });

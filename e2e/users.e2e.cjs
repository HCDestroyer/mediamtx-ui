// Profile, 2FA enrolment and user management against the demo agent.
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:4173/';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
  await ctx.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  const page = await ctx.newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e)));
  await page.goto(URL + '#/channels'); // the sample data button lives in Rutas when there is no server
  await page.getByRole('button', { name: 'Probar con datos de ejemplo' }).click();
  await page.waitForSelector('text=/3 de 5 en vivo/', { timeout: 10000 });

  await page.goto(URL + '#/profile');
  await page.getByTestId('profile-user').waitFor();
  check('profile shows the account', (await page.getByTestId('profile-user').innerText()) === 'admin');
  check('2FA starts off', /Desactivada/.test(await page.getByTestId('2fa-state').innerText()));

  await page.getByRole('button', { name: 'Activar 2FA' }).click();
  await page.getByTestId('2fa-qr').waitFor();
  check('QR and manual secret are shown', /JBSWY3DPEHPK3PXP/.test(await page.getByTestId('2fa-secret').innerText()));
  await page.getByLabel('Código').fill('000000');
  await page.getByRole('button', { name: 'Activar', exact: true }).click();
  await page.waitForSelector('text=El código no es correcto.');
  check('a wrong code is refused', true);
  await page.getByLabel('Código').fill('123456');
  await page.getByRole('button', { name: 'Activar', exact: true }).click();
  await page.getByTestId('recovery-codes').waitFor();
  check('recovery codes appear once', (await page.getByTestId('recovery-codes').locator('li').count()) === 10);
  await page.getByRole('button', { name: 'Ya los guardé' }).click();
  await page.waitForFunction(() => /Activada/.test(document.querySelector('[data-testid="2fa-state"]')?.textContent ?? ''));
  check('2FA turns on', true);

  await page.goto(URL + '#/users');
  await page.waitForSelector('h1:has-text("Usuarios")');
  await page.waitForSelector('text="operador"');
  check('users are listed', true);
  await page.getByRole('button', { name: 'Nuevo usuario' }).click();
  await page.getByLabel('Nombre de usuario').fill('vista');
  await page.locator('input[type=password]').fill('una-clave-larga');
  await page.getByRole('button', { name: 'Crear usuario' }).click();
  await page.waitForSelector('text="vista"');
  check('a user is created', true);

  console.log(log.join('\n'));
  console.log('page errors:', errors.length ? errors.join(' | ') : 'none');
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) || errors.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });

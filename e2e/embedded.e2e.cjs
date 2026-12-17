// Runs against a nodo-agent binary built with scripts/build-agent.sh: the panel and the API share one origin.
// NODO_URL=http://127.0.0.1:9980/ NODO_AGENT_TOKEN=... node e2e/embedded.e2e.cjs
const { chromium } = require('playwright');
const URL = process.env.NODO_URL || 'http://127.0.0.1:9980/';
const TOKEN = process.env.NODO_AGENT_TOKEN || 'tok123';
const log = [];
const check = (n, ok, x = '') => log.push(`${ok ? 'PASS' : 'FAIL'} ${n} ${x}`);

(async () => {
  const browser = await chromium.launch();
  const page = await (await browser.newContext({ viewport: { width: 1280, height: 800 } })).newPage();
  const errors = []; page.on('pageerror', (e) => errors.push(String(e))); page.on('requestfailed', (r) => { if (!r.url().includes(':9997')) errors.push('REQFAIL ' + r.url()); }); // :9997 is a MediaMTX that does not run in this test
  await page.addInitScript(() => localStorage.setItem('nodo:auth-skipped', '1'));
  // a panel served by the agent goes straight to the agent: no "create your access" screen, no server list
  await page.goto(URL);
  await page.waitForSelector('text=Falta crear el primer usuario', { timeout: 10000 });
  check('an agent without users says how to create the first one', (await page.locator('code').innerText()).includes('nodo-agent passwd'));
  check('the local-lock setup screen is not in the way', (await page.getByText('Crea tu acceso').count()) === 0);

  // the first account is created on the agent (here through its API with the token, like `nodo-agent passwd`)
  // read the body too: the navigation right after would otherwise abort it and count as a failed request
  const created = await page.evaluate(async ([tk]) => { const r = await fetch('/api/v1/auth/setup', { method: 'POST', headers: { Authorization: 'Bearer ' + tk, 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'admin', password: 'correct horse battery' }) }); await r.text(); return r.status; }, [TOKEN]);
  check('first account created on the agent', created === 200 || created === 201, String(created));

  await page.goto(URL);
  await page.waitForSelector('text=Entrar a Nodo', { timeout: 10000 });
  check('now it asks for the agent sign-in', true);
  await page.getByLabel('Contraseña').fill('wrong password!');
  await page.getByRole('button', { name: 'Entrar', exact: true }).click();
  await page.waitForSelector('text=Usuario o contraseña incorrectos');
  check('a wrong password is refused', true);
  await page.getByLabel('Contraseña').fill('correct horse battery');
  await page.getByRole('button', { name: 'Entrar', exact: true }).click();
  await page.waitForSelector('text=/Conectado a Este equipo/');
  check('login with username and password enters the agent', true);

  const dialog = page.getByRole('dialog');

  // the panel remembers it: a reload goes straight in
  await page.goto(URL + '#/services');
  await page.waitForSelector('text=Todavía no hay servicios', { timeout: 10000 });
  check('a reload opens the panel without asking again', (await page.getByText('Entrar a Nodo').count()) === 0);


  await page.getByRole('button', { name: 'Nuevo servicio' }).click();
  await dialog.waitFor();
  await dialog.getByLabel('Nombre').fill('Prueba');
  // the address field, not its "Opciones de la dirección 1" button
  await dialog.getByRole('textbox', { name: 'Dirección 1', exact: true }).fill('udp://239.8.8.8:5000');
  await dialog.getByRole('button', { name: 'Guardar' }).click();
  await page.waitForSelector('text=Servicio guardado');
  await page.getByTestId('service-prueba').waitFor();
  check('service created through the real agent', true);
  await page.getByTestId('service-prueba').getByRole('button', { name: 'Eliminar' }).click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Eliminar' }).click();
  await page.waitForSelector('text=Servicio eliminado');
  check('service deleted', true);

  // change the agent password from Settings: the stored credentials follow, so the panel keeps working
  await page.goto(URL + '#/settings');
  await page.getByRole('button', { name: 'Cambiar contraseña', exact: true }).first().click();
  const pw = page.getByRole('dialog');
  await pw.waitFor();
  await pw.getByRole('button', { name: 'Guardar contraseña' }).click();
  await page.waitForSelector('text=Escribe la contraseña actual.');
  await pw.getByLabel('Contraseña actual').fill('not the password');
  await pw.getByLabel('Contraseña nueva', { exact: true }).fill('second horse battery');
  await pw.getByLabel('Repetir contraseña').fill('second horse battery');
  await pw.getByRole('button', { name: 'Guardar contraseña' }).click();
  await page.waitForSelector('text=La contraseña actual no es correcta.');
  check('wrong current password is refused', true);
  await pw.getByLabel('Contraseña actual').fill('correct horse battery');
  await pw.getByRole('button', { name: 'Guardar contraseña' }).click();
  await page.waitForSelector('text=Contraseña del agente actualizada');
  check('password changed on the real agent', true);
  await page.goto(URL + '#/services');
  await page.waitForSelector('text=Todavía no hay servicios', { timeout: 10000 });
  check('the panel keeps working with the stored new password', true);

  // HTTP play configured from the panel against the real agent: the TS and Go sides must agree
  await page.goto(URL + '#/play');
  const toggle = (name) => page.locator('label', { hasText: name }).first().click();
  await page.getByRole('button', { name: 'Guardar cambios' }).waitFor();
  await toggle('Activar la reproducción HTTP');
  await toggle('Pedir usuario');
  // the page is split in sections: users, then pools and rules under "Acceso"
  await page.getByRole('tab', { name: 'Usuarios' }).click();
  await page.getByLabel('Nombre del usuario').fill('ana');
  await page.getByRole('button', { name: 'Agregar usuario' }).click();
  await page.getByRole('tab', { name: 'Acceso' }).click();
  await page.getByRole('button', { name: 'Agregar pool' }).click();
  await page.getByLabel('Nombre del pool').fill('lan');
  await page.getByLabel('Direcciones (una por línea) lan').fill('10.0.0.0/8');
  await page.getByRole('button', { name: 'Guardar cambios' }).click();
  await page.waitForSelector('text=Configuración aplicada');
  await page.getByRole('tab', { name: 'Usuarios' }).click();
  const copy = page.getByTestId('user-ana').getByRole('button', { name: /Copiar token/ });
  await copy.waitFor();
  check('real agent accepted the play configuration and generated the token', true);
  // Outside the page: the 401 carries a Basic challenge, and a page fetch would open Chrome's login prompt.
  const probe = async (path, headers) => { const r = await page.request.get(new globalThis.URL(path, URL).href, { headers: headers || {}, failOnStatusCode: false }); return [r.status(), (await r.text()).slice(0, 20)]; };
  check('playlist needs the token', (await probe('/play/playlist.m3u'))[0] === 401);
  const { token } = await page.evaluate(async ([tk]) => { const r = await fetch('/api/v1/play/config', { headers: { Authorization: 'Bearer ' + tk } }); const c = await r.json(); return { token: c.users[0].token }; }, [TOKEN]);
  const withToken = await probe('/play/playlist.m3u?token=' + token);
  check('playlist answers with the user token', withToken[0] === 200 && withToken[1].startsWith('#EXTM3U'), JSON.stringify(withToken));
  // block loopback (where this browser connects from) with a rule, from the UI
  await page.getByRole('tab', { name: 'Acceso' }).click();
  await page.getByRole('button', { name: 'Agregar regla' }).click();
  await page.getByLabel('IP o rango 1').fill('127.0.0.0/8');
  await page.getByRole('combobox', { name: 'Acción 1' }).click().catch(async () => { await page.getByRole('button', { name: 'Acción 1' }).click(); });
  await page.getByRole('option', { name: 'Bloquear' }).click();
  await page.getByRole('button', { name: 'Guardar cambios' }).click();
  await page.waitForSelector('text=Configuración aplicada');
  check('a blocked address gets 403 even with a valid token', (await probe('/play/playlist.m3u?token=' + token))[0] === 403);

  check('no page errors or failed requests', errors.length === 0, errors.join('|'));
  console.log(log.join('\n'));
  await browser.close();
  process.exit(log.some((l) => l.startsWith('FAIL')) ? 1 : 0);
})().catch((e) => { console.log(log.join('\n')); console.error(e.message.split('\n').slice(0, 6).join('\n')); process.exit(1); });

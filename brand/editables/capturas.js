// Captura el panel de NODO en modo demo (http://127.0.0.1:5173) con Chrome headless de Remotion + CDP.
const {spawn} = require('child_process'); const fs = require('fs'); const path = require('path'); const WebSocket = require('ws');
const chromeDir = path.join(__dirname, '..', 'node_modules', '.remotion', 'chrome-headless-shell', 'win64');
const exe = (function f(d){for (const e of fs.readdirSync(d,{withFileTypes:true})){const p=path.join(d,e.name); if(e.isDirectory()){const r=f(p); if(r) return r;} else if(e.name==='chrome-headless-shell.exe') return p;}})(chromeDir);
const out = path.join(__dirname, '..', 'public', 'nodo', 'capturas'); const sleep = ms => new Promise(r => setTimeout(r, ms));
(async () => {
  const proc = spawn(exe, ['--remote-debugging-port=9333', '--no-sandbox', '--hide-scrollbars', 'about:blank'], {stdio: 'ignore'});
  await sleep(2500);
  const tabs = await (await fetch('http://127.0.0.1:9333/json')).json();
  const ws = new WebSocket(tabs.find(t => t.type === 'page').webSocketDebuggerUrl); await new Promise(r => ws.on('open', r));
  let id = 0; const pend = {}; ws.on('message', m => { const d = JSON.parse(m); if (d.id && pend[d.id]) { pend[d.id](d); delete pend[d.id]; } });
  const send = (method, params = {}) => new Promise(r => { const i = ++id; pend[i] = r; ws.send(JSON.stringify({id: i, method, params})); });
  const ev = async expr => (await send('Runtime.evaluate', {expression: expr, awaitPromise: true, returnByValue: true})).result?.result?.value;
  const clickText = t => ev(`(()=>{const b=[...document.querySelectorAll('button,a')].find(x=>(x.innerText||x.getAttribute('aria-label')||'').trim().startsWith(${JSON.stringify(t)}));if(b){b.click();return true}return false})()`);
  const shot = async (name, w, h, dpr, hash) => {
    await send('Emulation.setDeviceMetricsOverride', {width: w, height: h, deviceScaleFactor: dpr, mobile: w < 600});
    await ev(`location.hash=${JSON.stringify(hash)}`); await sleep(1800);
    const r = await send('Page.captureScreenshot', {format: 'png'});
    fs.writeFileSync(path.join(out, name + '.png'), Buffer.from(r.result.data, 'base64')); console.log(name);
  };
  await send('Page.enable'); await send('Emulation.setDeviceMetricsOverride', {width: 1440, height: 900, deviceScaleFactor: 1.5, mobile: false});
  await send('Page.navigate', {url: 'http://127.0.0.1:5173/#/channels'}); await sleep(2500);
  await clickText('Ahora no'); await sleep(800); await clickText('Probar con datos de ejemplo'); await sleep(1500);
  for (let i = 0; i < 3; i++) { const t = await ev(`[...document.querySelectorAll('button')].map(b=>b.getAttribute('aria-label')||'').find(x=>x.startsWith('Tema'))`); if (/oscuro/i.test(t || '')) break; await clickText('Tema'); await sleep(400); }
  await ev(`document.documentElement.classList.remove('light');document.documentElement.classList.add('dark');document.documentElement.setAttribute('data-theme','dark')`);
  console.log('tema:', await ev(`[...document.querySelectorAll('button')].map(b=>b.getAttribute('aria-label')||'').find(x=>x.startsWith('Tema'))`));
  const routes = [['panel-inicio','#/'],['panel-iptv','#/iptv'],['panel-abonados','#/iptv/subscribers'],['panel-equipos','#/iptv/devices'],['panel-calidad','#/iptv/quality'],['panel-rutas','#/channels'],['panel-canal','#/channels/canal63'],['panel-conexiones','#/connections'],['panel-servicios','#/services'],['panel-multicast','#/multicast']];
  for (const [n, h] of routes) await shot(n, 1440, 900, 1.5, h);
  for (const [n, h] of [['movil-inicio','#/'],['movil-iptv','#/iptv'],['movil-rutas','#/channels'],['movil-canal','#/channels/canal63']]) await shot(n, 390, 844, 3, h);
  ws.close(); proc.kill();
})().catch(e => { console.error(e); process.exit(1); });

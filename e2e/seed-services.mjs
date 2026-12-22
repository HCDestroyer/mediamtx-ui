// Creates a few services on a test agent for the agent-based e2e tests (iptv, multicast): any input, they need not run.
// NODO_URL=http://127.0.0.1:9984/ NODO_AGENT_TOKEN=tok123 node e2e/seed-services.mjs
const URL = (process.env.NODO_URL || 'http://127.0.0.1:9984/').replace(/\/$/, '');
const TOKEN = process.env.NODO_AGENT_TOKEN || 'tok123';
// The ids and channel numbers are the ones the tests look for (Noticias 24 is the second channel and carries LCN 3).
const services = [
  { id: 'canal-local', name: 'Canal Local HD', number: 2 },
  { id: 'noticias', name: 'Noticias 24', number: 3 },
  { id: 'deportes', name: 'Deportes FHD', number: 5 },
  { id: 'cine', name: 'Cine Clásico', number: 7 },
];
for (const [i, { id, name, number }] of services.entries()) {
  const n = 11 + i;
  const body = {
    id, name, number, enabled: false,
    inputs: [{ url: `udp://127.0.0.1:410${n}#pnr=${100 + n}` }],
    outputs: [], // the multicast test checks the outputs it adds
    profile: { serviceId: 100 + n, pmtPid: 4096, streams: [{ pid: 256, kind: 'video' }, { pid: 257, kind: 'audio', lang: 'spa', fallbackAny: true }] },
  };
  const r = await fetch(URL + '/api/v1/services', { method: 'POST', headers: { Authorization: 'Bearer ' + TOKEN, 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  console.log(`${name}: ${r.status}`);
  if (r.status !== 201) process.exitCode = 1;
}

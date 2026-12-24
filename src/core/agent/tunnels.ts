/** Helpers for the Túneles card: parsing the networks people type and describing a peer. */

/** "a.b.c.d/n" with every number in range. The agent checks the rest (masked, no overlaps). */
export function isIPv4Cidr(text: string): boolean {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})$/.exec(text);
  if (!m) return false;
  const [a, b, c, d, bits] = m.slice(1).map(Number) as [number, number, number, number, number];
  return [a, b, c, d].every((n) => n <= 255) && bits >= 1 && bits <= 32;
}

/** Splits a list typed with commas, spaces or new lines; `bad` holds what is not an IPv4 network. */
export function parseNetworkList(text: string): { networks: string[]; bad: string[] } {
  const items = text.split(/[\s,;]+/).map((s) => s.trim()).filter(Boolean);
  const networks: string[] = [];
  const bad: string[] = [];
  for (const item of items) {
    if (!isIPv4Cidr(item)) bad.push(item);
    else if (!networks.includes(item)) networks.push(item);
  }
  return { networks, bad };
}

/** "host" or "host:port" without spaces or characters a shell or RouterOS would read. Empty is fine (= detected). */
export function isEndpoint(text: string): boolean {
  if (text === "") return true;
  return /^[A-Za-z0-9.-]+(:\d{1,5})?$/.test(text) && !/^[.-]/.test(text);
}

/** Seconds since the last handshake, or null when there has been none. */
export function handshakeAge(lastHandshake: number | undefined, nowSec: number): number | null {
  if (!lastHandshake) return null;
  return Math.max(0, nowSec - lastHandshake);
}

/** "12 s", "4 min", "3 h", "2 d". */
export function shortAge(seconds: number): string {
  if (seconds < 60) return `${Math.round(seconds)} s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} h`;
  return `${Math.floor(seconds / 86400)} d`;
}

/** Bytes in the largest unit that keeps the number short. */
export function shortBytes(n: number): string {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = n;
  let i = 0;
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i++;
  }
  return `${i === 0 || value >= 100 ? Math.round(value) : value.toFixed(1)} ${units[i]}`;
}

/** Whether pasted text is a Nodo join code (the client form accepts nothing else). */
export function looksLikeJoinCode(text: string): boolean {
  return text.replace(/\s+/g, "").startsWith("nodo-wg1:");
}

/** A join code as a link, for the QR a phone reads: its own camera opens the app (apps/radio-android) with it. */
export function joinLink(code: string): string {
  return `nodocabina://tunel?c=${code.trim()}`;
}

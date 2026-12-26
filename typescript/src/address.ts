/** of the first 34 bytes of a friendly address */
function crc16(b: ArrayLike<number>): number {
  let c = 0;
  for (let i = 0; i < 34; i++) { c ^= b[i]! << 8; for (let k = 0; k < 8; k++) c = c & 0x8000 ? ((c << 1) ^ 0x1021) & 0xffff : (c << 1) & 0xffff; }
  return c;
}
/** any form of an address → '0:<64 hex>' (the masterchain: '-1:…'); null: it is none, or one of a test network */
export function rawAddress(a: unknown): string | null {
  const x = typeof a === 'string' ? a.trim() : '';
  if (/^(0|-1):[0-9a-fA-F]{64}$/.test(x)) return x.toLowerCase();
  if (!/^[A-Za-z0-9+/_-]{48}$/.test(x)) return null;
  let b: Uint8Array;
  try { b = Uint8Array.from(atob(x.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0)); } catch { return null; }
  if (((b[34]! << 8) | b[35]!) !== crc16(b) || (b[0] !== 0x11 && b[0] !== 0x51) || (b[1] !== 0 && b[1] !== 255)) return null;
  return `${b[1] === 255 ? -1 : 0}:${Array.from(b.subarray(2, 34), (y) => y.toString(16).padStart(2, '0')).join('')}`;
}
/** '0:<64 hex>' → 'EQ…', as people know a coin's address; anything else as it is */
export function friendlyAddress(a: string): string {
  const r = /^(0|-1):([0-9a-fA-F]{64})$/.exec(a);
  if (!r) return a;
  const b = [0x11, r[1] === '0' ? 0 : 255, ...r[2]!.match(/../g)!.map((x) => parseInt(x, 16))], c = crc16(b);
  return btoa(String.fromCharCode(...b, c >> 8, c & 255)).replace(/\+/g, '-').replace(/\//g, '_');
}

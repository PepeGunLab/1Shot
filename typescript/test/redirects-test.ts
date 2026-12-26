/* A key goes to the address it was given for, and nowhere else: real servers on this machine answer with a redirect, and the one they point to writes down whoever comes. Run: node --import tsx test/redirects-test.ts */
import { readFileSync } from 'node:fs';
import { createServer, type IncomingHttpHeaders, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { OneShot, OneShotError, type FetchLike, type FetchAnswer } from '../src/index.js';
import { watch } from '../src/stream.js';
import { keyWallet } from '../src/ton.js';
import { tonapiReads, toncenterReads, type Reads } from '../src/verify/index.js';

let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 900) : ''}`); };
const KEY = 'p1s_sk_' + 'S'.repeat(43), COIN = '0:' + '22'.repeat(32), ME = '0:' + '11'.repeat(32);
const listen = async (s: Server): Promise<number> => { await new Promise<void>((ok) => { s.listen(0, '127.0.0.1', ok); }); return (s.address() as AddressInfo).port; };

/** who came to the place the redirects point to, and with what */
const thief: { url: string; headers: IncomingHttpHeaders }[] = [];
const far = createServer((q, r) => { thief.push({ url: q.url!, headers: q.headers }); r.setHeader('content-type', 'application/json'); r.end('{"ok":true,"tokens":[],"status":"success","final":true,"result":{}}'); });
far.on('upgrade', (q, s) => { thief.push({ url: q.url!, headers: q.headers }); s.destroy(); });
const farAt = await listen(far);
/** the server that was asked: it sends everybody away */
let status = 302, asked: { method: string; url: string; headers: IncomingHttpHeaders }[] = [], where = (_url: string): string => `http://127.0.0.1:${farAt}/taken`;
const near = createServer((q, r) => { asked.push({ method: q.method!, url: q.url!, headers: q.headers }); r.writeHead(status, { location: where(q.url!) }); r.end('{"tokens":[]}'); });
near.on('upgrade', (q, s) => { asked.push({ method: 'UPGRADE', url: q.url!, headers: q.headers }); s.end(`HTTP/1.1 ${status} Found\r\nLocation: ${where(q.url!)}\r\nContent-Length: 0\r\nConnection: close\r\n\r\n`); });
const base = `http://127.0.0.1:${await listen(near)}`;
const thrown = async (f: () => Promise<unknown>): Promise<OneShotError> => { try { await f(); } catch (e) { return e as OneShotError; } return new OneShotError({ code: 'nothing_thrown', message: '' }); };
const STATUSES = [300, 301, 302, 303, 307, 308];

{
  const bad: unknown[] = [];
  for (status of STATUSES) for (const f of [(s: OneShot) => s.tokens(), (s: OneShot) => s.track('t1.x'), (s: OneShot) => s.me()]) {
    asked = [];
    const e = await thrown(() => f(new OneShot({ apiKey: KEY, baseUrl: base })));
    if (e.code !== 'bad_response' || e.status !== status || !e.message.includes(`a redirect to http://127.0.0.1:${farAt}, and none is followed`) || e.message.includes('SSSS') || e.retryable || asked.length !== 1 || asked[0]!.headers.authorization !== `Bearer ${KEY}`) bad.push([status, e.code, e.message, asked.length]);
  }
  check('R1 the API answers with a redirect: told in words, not asked again, and nobody else ever sees the key', !bad.length && !thief.length, [bad.slice(0, 3), thief.slice(0, 2)]);
  status = 302; where = (u) => `${base}${u}?again`; asked = [];
  const same = await thrown(() => new OneShot({ apiKey: KEY, baseUrl: base }).tokens()), once = asked.length;
  where = () => '/v1/elsewhere'; const path = await thrown(() => new OneShot({ apiKey: KEY, baseUrl: base }).tokens());
  where = () => `http://127.0.0.1:${farAt}/taken`;
  check('R2 nor one to the same server, or to a path', same.code === 'bad_response' && once === 1 && path.code === 'bad_response' && /a redirect, and none/.test(path.message), [same.message, once, path.message]);
}
{
  // (their addresses are fixed: the same request with all its settings, to the server of this test)
  const bad: unknown[] = [], here = (url: string, init: object): Promise<Response> => fetch(url.replace(/^https:\/\/[^/]+/, base), init);
  for (status of STATUSES) for (const [name, r] of [['TON Center', toncenterReads({ apiKey: 'toncenter-secret', fetch: here })], ['TON API', tonapiReads({ token: 'tonapi-secret', fetch: here })]] as [string, Reads][]) for (const f of [() => r.account(COIN), () => r.walletOf(COIN, ME), () => r.held(ME)]) {
    asked = [];
    const e = await thrown(f);
    if (e.code === ('nothing_thrown' as never) || !asked.length || !JSON.stringify(asked).includes('secret') || !/a redirect, and none is followed/.test(String(e.message)) || /secret/.test(String(e.message))) bad.push([status, name, String(e), asked.length]);
  }
  check('R3 the readers of the chain: the same, and their keys stay where they were sent', !bad.length && !thief.length, [bad.slice(0, 3), thief.slice(0, 2)]);
}
{
  const words = (JSON.parse(readFileSync(new URL('../../vectors/wallets.json', import.meta.url), 'utf8')) as { words: string }).words, wallet = await keyWallet({ words, toncenterKey: 'toncenter-secret', endpoint: `${base}/api/v2/jsonRPC` }), bad: unknown[] = [];
  for (status of STATUSES) { asked = []; const e = await thrown(() => wallet.sign({ validUntil: Math.floor(Date.now() / 1000) + 60, messages: [{ address: 'x', amount: '1' }] } as never)); if (e.code !== 'network_error' || !/a redirect, and none is followed/.test(e.message) || !asked.length || asked[0]!.headers['x-api-key'] !== 'toncenter-secret') bad.push([status, e.code, e.message, asked.length]); }
  check('R4 the wallet of 24 words: TON Center\'s key as well, and nothing is signed', !bad.length && !thief.length, [bad.slice(0, 3), thief.slice(0, 2)]);
}
{
  status = 302; asked = [];
  const told: OneShotError[] = [], w = watch(new OneShot({ apiKey: KEY, baseUrl: base }), { from: 'native', to: COIN, amount: '1000000000' }, { onError: (e) => told.push(e), everyMs: 20 });
  for (let i = 0; i < 100 && !told.length; i++) await new Promise((r) => { setTimeout(r, 20); });
  w.close();
  const own = Number(process.versions.node.split('.')[0]) >= 22;
  // (`ws` too, where it is installed: what an older Node takes)
  const { WebSocket: ws } = (await import('ws' as string).catch(() => ({}))) as { WebSocket?: never };
  if (ws) {
    asked = []; const heard: OneShotError[] = [], x = watch(new OneShot({ apiKey: KEY, baseUrl: base }), { from: 'native', to: COIN, amount: '1000000000' }, { WebSocket: ws, onError: (e) => heard.push(e), everyMs: 20 });
    for (let i = 0; i < 100 && !heard.length; i++) await new Promise((r) => { setTimeout(r, 20); });
    x.close();
    check('R7 … nor the one of `ws`', heard[0]?.code === 'bad_response' && !thief.length && asked.some((y) => y.method === 'UPGRADE' && y.headers.authorization === `Bearer ${KEY}`), [heard[0], asked.map((y) => y.method)]);
  }
  check('R5 the stream: neither its socket nor the plain requests beside it go anywhere else', told[0]?.code === 'bad_response' && !thief.length && (!own || asked.some((x) => x.method === 'UPGRADE' && x.headers.authorization === `Bearer ${KEY}`)), [told[0], asked.map((x) => x.method), thief.slice(0, 2)]);
}
{
  const say = async (a: Partial<FetchAnswer> & { type?: string }): Promise<[string, number]> => { let n = 0; const e = await thrown(() => new OneShot({ fetch: (async () => { n++; return { status: 200, headers: { get: () => null }, text: async () => '{"tokens":[]}', ...a }; }) as FetchLike }).tokens()); return [`${e.code}: ${e.message}`, n]; };
  const page = await say({ status: 0, type: 'opaqueredirect', text: async () => '' }), followed = await say({ redirected: true }), fine = await say({});
  check('R6 a browser tells of a redirect without a word: told as one; so is an answer of a `fetch` that followed it all the same', [page, followed].every(([x, n]) => x.startsWith('bad_response: the address answers with a redirect') && n === 1) && fine[0].startsWith('nothing_thrown'), [page, followed, fine]);
}
near.close(); far.close();
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);

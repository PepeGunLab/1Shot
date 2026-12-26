/** What the check asks of the chain, answered by servers that are not ours: Orbs' gateway, TON Center, TON API. */
import { bytesOf, Cell, unhex } from './cell.js';
import type { Account, Reads } from './check.js';

/** nobody answered: nothing is known, so nothing is proven */
export class Unread extends Error { readonly unread = true; }
export interface ReadsOptions {
  /** for one question; 6 000 */ timeoutMs?: number;
  /** your own fetch. (A redirect is not followed, so that a key stays where it was sent: it has to keep to that) */ fetch?: (url: string, init: { method: string; headers: Record<string, string>; body?: string; signal: AbortSignal; redirect?: 'manual' }) => Promise<{ ok: boolean; status: number; json(): Promise<unknown>; redirected?: boolean }>;
}

/** a contract's cells as a server writes them: with an index or without a checksum, a cell twice. (The strict reader of cell.ts is for the messages alone) */
export function anyBag(b: Uint8Array): Cell {
  const bad = (): never => { throw new Error('no bag of cells'); };
  let p = 0;
  const int = (n: number): number => { let v = 0; for (let i = 0; i < n; i++) { if (p >= b.length) bad(); v = v * 256 + b[p++]!; } return v; };
  if (int(4) !== 0xb5ee9c72) bad();
  const flags = int(1), size = flags & 7, off = int(1);
  if (flags & 0x18 || size < 1 || size > 3 || off < 1 || off > 4) bad();
  const n = int(size), roots = int(size), absent = int(size);
  int(off);
  const root = int(size);
  if (roots !== 1 || absent !== 0 || root >= n || n > 20_000) bad();
  if (flags & 0x80) p += n * off;
  const raw: { d: Uint8Array; bits: number; refs: number[]; x: boolean }[] = [];
  for (let i = 0; i < n; i++) {
    const d1 = int(1), d2 = int(1), k = d1 & 7, len = (d2 + 1) >> 1;
    if (d1 & 0xf0 || k > 4 || p + len > b.length) bad();
    const d = b.slice(p, p + len);
    p += len;
    let bits = 8 * len;
    if (d2 & 1) { const last = d[len - 1]!; if (!last) bad(); let z = 0; while (!((last >> z) & 1)) z++; bits -= z + 1; d[len - 1] = last & (last - 1); }
    const refs: number[] = [];
    for (let j = 0; j < k; j++) { const r = int(size); if (r <= i || r >= n) bad(); refs.push(r); }
    raw.push({ d, bits, refs, x: (d1 & 8) !== 0 });
  }
  const cells: Cell[] = [];
  for (let i = n - 1; i >= 0; i--) cells[i] = new Cell(raw[i]!.d, raw[i]!.bits, raw[i]!.refs.map((r) => cells[r]!), raw[i]!.x);
  return cells[root]!;
}
/** a bag with one cell and an address in it: what «whose wallet» is asked with */
export function addressBag(raw: string): string {
  const [w, h] = raw.split(':') as [string, string], v = (4n << 264n) | (BigInt(w === '-1' ? 255 : 0) << 256n) | BigInt('0x' + h), d = unhex(((v << 5n) | 16n).toString(16).padStart(68, '0'));
  return btoa(String.fromCharCode(0xb5, 0xee, 0x9c, 0x72, 1, 1, 1, 1, 0, 36, 0, 0, 67, ...d));
}

const GAP_MS = 1_100, nap = (ms: number): Promise<void> => new Promise((ok) => setTimeout(ok, ms));
const bag64 = (s: string): Cell => anyBag(bytesOf(s)), bagHex = (s: string): Cell => anyBag(unhex(s));
const form = (): never => { throw new Error('an answer of another form'); };
const text = (v: unknown): string => (typeof v === 'string' && v ? v : form());
/** a whole number as these servers write it: '0x1f', or '31' */
const number = (v: unknown): bigint => (typeof v === 'string' && /^(0x[0-9a-f]{1,64}|\d{1,80})$/i.test(v) ? BigInt(v) : form());
const stateOf = (s: unknown, code: unknown, data: unknown, bag: (x: string) => Cell, balance: unknown): Account | null => (s === 'active' ? { code: bag(text(code)), data: bag(text(data)), ...(/^\d+$/.test(String(balance)) ? { balance: BigInt(String(balance)) } : {}) } : typeof s === 'string' && /^(uninit|uninitialized|nonexist|frozen)$/.test(s) ? null : form());
/** 0 and 1 are fine, 11 is «I have no such question»; anything else says that this server could not run it, which says nothing about the contract */
const ran = (exit: unknown): boolean => { if (exit === 0 || exit === 1) return true; if (exit === 11) return false; if (typeof exit !== 'number') return form(); throw new Error(`could not be run: ${exit}`); };

type Json = any; // eslint-disable-line @typescript-eslint/no-explicit-any
interface Source { /** asked without a key, one question a second: whose line it stands in */ line: string | null; account(a: string): Promise<Account | null>; walletOf(m: string, o: string): Promise<string | null>; held(w: string): Promise<bigint | null>; /** how far the network is by this one's word */ head(): Promise<number> }
function http(o: ReadsOptions): (url: string, headers: Record<string, string>, body?: unknown) => Promise<Json> {
  const f = o.fetch ?? (globalThis as unknown as { fetch: NonNullable<ReadsOptions['fetch']> }).fetch;
  return async (url, headers, body) => {
    const ac = new AbortController(), t = setTimeout(() => ac.abort(), o.timeoutMs ?? 6_000);
    try {
      const r = await f(url, { method: body ? 'POST' : 'GET', headers: { ...headers, ...(body ? { 'content-type': 'application/json' } : {}) }, ...(body ? { body: JSON.stringify(body) } : {}), signal: ac.signal, redirect: 'manual' });
      if (r.redirected || r.status === 0 || (r.status >= 300 && r.status < 400)) throw new Error('a redirect, and none is followed');
      if (!r.ok) throw new Error(`answer ${r.status}`);
      return await r.json();
    } finally { clearTimeout(t); }
  };
}
/** the network's height by somebody else's word: a gateway answers for another network now and then, or stands still */
type Height = () => Promise<{ n: number; at: number }>;
/** TON Center's API, version 2: its own server and Orbs' gateway speak it */
function v2(url: string, headers: Record<string, string>, slow: boolean, ask: ReturnType<typeof http>, height: Height | null): Source {
  const line = slow ? new URL(url).host : null;
  const call = async (method: string, params: Record<string, unknown>): Promise<Json> => (await ask(url, headers, { id: 1, jsonrpc: '2.0', method, params })).result;
  const near = async (r: Json): Promise<void> => {
    if (!height) return;
    const h = await height(), n = r?.block_id?.seqno;
    if (typeof n !== 'number' || n < h.n - 1000 || n > h.n + 1000 + (Date.now() - h.at) / 200) throw new Error('a server of another network, or far behind');
  };
  const run = async (address: string, method: string, stack: unknown[], now = false): Promise<Json[] | null> => { const r = await call('runGetMethod', { address, method, stack }); if (now) await near(r); return ran(r?.exit_code) ? (Array.isArray(r.stack) ? r.stack : form()) : null; };
  return {
    line,
    account: async (a) => { const r = await call('getAddressInformation', { address: a }); await near(r); return stateOf(r.state, r.code, r.data, bag64, r.balance); },
    walletOf: async (m, o) => { const s = await run(m, 'get_wallet_address', [['tvm.Slice', addressBag(o)]]); return s && s[0] ? bag64(text(s[0][1]?.bytes)).read().addr() : null; },
    held: async (w) => { const s = await run(w, 'get_wallet_data', [], true); return s && s[0]?.[0] === 'num' ? number(s[0][1]) : null; },
    head: async () => (await call('getMasterchainInfo', {}))?.last?.seqno ?? form(),
  };
}
function tonapi(url: string, headers: Record<string, string>, slow: boolean, ask: ReturnType<typeof http>): Source {
  const at = (a: string): string => `${url}/v2/blockchain/accounts/${encodeURIComponent(a)}`;
  return {
    line: slow ? new URL(url).host : null,
    account: async (a) => { const r = await ask(at(a), headers); return stateOf(r.status, r.code, r.data, bagHex, r.balance); },
    walletOf: async (m, o) => { const r = await ask(`${at(m)}/methods/get_wallet_address?args=${encodeURIComponent(o)}`, headers); return ran(r.exit_code) ? bagHex(text(r.stack?.[0]?.cell)).read().addr() : null; },
    held: async (w) => { const r = await ask(`${at(w)}/methods/get_wallet_data`, headers); return ran(r.exit_code) ? number(r.stack?.[0]?.num) : null; },
    head: async () => (await ask(`${url}/v2/blockchain/masterchain-head`, headers)).seqno ?? form(),
  };
}

const PATIENCE_MS = 700, HEIGHT_LASTS_MS = 300_000, WALLET_LASTS_MS = 600_000;
/** when each server that is asked without a key may be asked again: one line for the whole program, whoever asks */
const free = new Map<string, number>();
/**
 * One question, the servers in turn: the next one is asked when the one before failed, says there is nothing, or is silent for a while. Two different ones say that there is nothing: there is nothing. With one
 * server its own word is taken. Whose wallet is whose is asked once in ten minutes: only a coin whose own code is changed names another one.
 */
function inTurn(sources: readonly Source[]): Reads {
  const wallets = new Map<string, { at: number; p: Promise<string | null> }>();
  const line = async (s: Source): Promise<void> => { if (!s.line) return; const t = Date.now(), at = Math.max(t, free.get(s.line) ?? 0); free.set(s.line, at + GAP_MS); if (at > t) await nap(at - t); };
  let turn = 0;
  const first = <T>(of: (s: Source) => Promise<T | null>): Promise<T | null> => {
    const rest = sources.slice(1), k = rest.length ? turn++ % rest.length : 0, order = [sources[0]!, ...rest.slice(k), ...rest.slice(0, k), sources[0]!], enough = sources.length > 1 ? 2 : 1;
    return new Promise((ok, no) => {
      const nothing = new Set<Source>();
      let i = 0, open = 0, done = false, last = '', t: ReturnType<typeof setTimeout> | undefined;
      const next = (): void => {
        clearTimeout(t);
        if (done) return;
        if (nothing.size >= enough) { done = true; ok(null); return; }
        if (i >= order.length) { if (!open) { done = true; no(new Unread(nothing.size ? 'only one server says that there is nothing' : `nobody could be asked (${last || 'no answer'})`)); } return; }
        const s = order[i++]!;
        open++;
        line(s).then(() => (done ? null : of(s))).then((v) => { open--; if (done) return; if (v !== null) { done = true; clearTimeout(t); ok(v); } else { nothing.add(s); next(); } }, (e: unknown) => { open--; last = String((e as Error)?.message ?? e).slice(0, 60); next(); });
        t = setTimeout(next, PATIENCE_MS);
      };
      next();
    });
  };
  return {
    account: (a) => first((s) => s.account(a)),
    walletOf: (m, o) => {
      const k = `${m}|${o}`, known = wallets.get(k);
      if (known && Date.now() - known.at < WALLET_LASTS_MS) return known.p;
      if (wallets.size > 5_000) wallets.clear();
      const now = { at: Date.now(), p: first((s) => s.walletOf(m, o)) }, gone = (): void => { if (wallets.get(k) === now) wallets.delete(k); };
      wallets.set(k, now);
      now.p.then((v) => { if (v === null) gone(); }, gone);
      return now.p;
    },
    held: async (w) => { const v = await first((s) => s.held(w)); if (v === null) throw new Unread('nobody says how much is held'); return v; },
  };
}

let shared: Reads | null = null;
/**
 * Three public servers, no key: Orbs' gateway, TON Center, TON API. Good for a page or a bot of one person; a service with many swaps does better with a key of its own (`toncenterReads`, `tonapiReads`).
 *
 * Whom you trust with it: the first of them that answers is believed, the others are asked when it fails, is silent or says that there is nothing. That a pool is a real one follows from its code and its address, so nobody can make one up;
 * what it holds now, whose wallet is whose and how much a wallet holds is that one server's word. A false word lets a transaction pass only together with a service that lies to you in the same way. For more than that ask a node of your own:
 * `Reads` is three short questions.
 */
export function publicReads(o: ReadsOptions = {}): Reads {
  if (shared && !o.fetch && !o.timeoutMs) return shared;
  const ask = http(o), center = v2('https://toncenter.com/api/v2/jsonRPC', {}, true, ask, null), api = tonapi('https://tonapi.io', {}, true, ask);
  let head: ReturnType<Height> | null = null, known = 0;
  // (asked anew every five minutes: by a word of an hour ago a gateway that stands still would no longer be noticed. While the new one is on its way or cannot be had, the old one is still a word on it)
  const height: Height = () => {
    if (head && Date.now() - known > HEIGHT_LASTS_MS) { known = Date.now(); const was = head; void heights().then((h) => { head = Promise.resolve(h); }, () => { head = was; }); }
    if (!head) { known = Date.now(); head = heights().catch((e) => { head = null; throw e; }); }
    return head;
  };
  const heights: Height = () => Promise.any([api.head(), center.head()].map((p) => p.then((n) => (typeof n === 'number' && n > 1e7 ? { n, at: Date.now() } : form()))));
  const reads = inTurn([v2('https://ton.access.orbs.network/route/1/mainnet/toncenter-api-v2/jsonRPC', {}, false, ask, height), center, api]);
  return o.fetch || o.timeoutMs ? reads : (shared = reads);
}
/** TON Center with your own key, or a server of your own that speaks its API v2 (`endpoint`: the address of `jsonRPC`) */
export const toncenterReads = (o: ReadsOptions & { apiKey?: string; endpoint?: string } = {}): Reads => inTurn([v2(o.endpoint ?? 'https://toncenter.com/api/v2/jsonRPC', o.apiKey ? { 'x-api-key': o.apiKey } : {}, !o.apiKey && !o.endpoint, http(o), null)]);
/** TON API with your own token */
export const tonapiReads = (o: ReadsOptions & { token?: string; endpoint?: string } = {}): Reads => inTurn([tonapi((o.endpoint ?? 'https://tonapi.io').replace(/\/+$/, ''), o.token ? { authorization: `Bearer ${o.token}` } : {}, !o.token && !o.endpoint, http(o))]);

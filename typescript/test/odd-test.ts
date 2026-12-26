/* Answers that are not what the contract says, in every place of them: told as `bad_response` (or as another error of this library), never as a mistake of the language; and once a wallet has signed, nothing hides which swap it was, or how
 * it ended. Against a made-up server, no network. Run: node --import tsx test/odd-test.ts */
import { GRAM, OneShot, OneShotError, type FetchAnswer, type Quote, type SwapParams, type SwapResult } from '../src/index.js';
import { unsound } from '../src/fit.js';
import { timing } from '../src/swap.js';
import { watch, type SocketLike } from '../src/stream.js';
import { explain } from '../src/words.js';

let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 1200) : ''}`); };
const ME = '0:' + '11'.repeat(32), COIN = '0:' + '22'.repeat(32), now = Math.floor(Date.now() / 1000);
timing.everyMs = 1;

type Json = null | boolean | number | string | Json[] | { [k: string]: Json };
const ODD: (Json | undefined)[] = [undefined, null, 0, -1, 1.5, '', 'x', '-1', '1e3', true, [], {}, [null], [5], { a: null }];
/** the same answer with one place of it changed, every place in its turn */
function* mutants(x: Json, path: (string | number)[] = []): Generator<{ at: string; now: Json | undefined; x: Json | undefined }> {
  if (path.length) for (const o of ODD) yield { at: path.join('.'), now: o, x: o };
  if (x && typeof x === 'object') for (const k of Array.isArray(x) ? x.keys() : Object.keys(x)) {
    const inner = (x as Record<string, Json>)[k as string]!;
    for (const m of mutants(inner, [...path, k])) { const copy = (Array.isArray(x) ? [...x] : { ...x }) as Record<string, Json>; if (m.x === undefined) { if (Array.isArray(copy)) copy.splice(Number(k), 1); else delete copy[k as string]; } else copy[k as string] = m.x; yield { ...m, x: copy }; }
  }
}
const answer = (body: unknown, status = 200): FetchAnswer => ({ status, headers: { get: () => null }, text: async () => JSON.stringify(body) });
const door = (f: (path: string, n: number) => unknown): OneShot => { let n = 0; return new OneShot({ retries: 0, fetch: async (url) => { const a = f(new URL(url).pathname.replace(/^\/v1\//, ''), ++n); return a instanceof Response ? { status: a.status, headers: a.headers, text: () => a.text() } : answer(a); } }); };
const coin = { asset: COIN, friendly: 'EQ', symbol: 'X', decimals: 9, check: { verdict: 'ok', buyTaxBps: 0, sellTaxBps: 0 }, gramLiquidityNano: '5', graduated: true }, gram = { asset: 'native', friendly: 'native', symbol: 'GRAM', decimals: 9, check: null, gramLiquidityNano: null, graduated: null };
const QUOTE = { quoteId: 'q1', expiresAt: now + 30, side: 'sell', wallet: ME, from: coin, to: gram, amountIn: '5000000000', amountOut: '99900000000', minAmountOut: '96900000000', slippageBps: 300, priceImpactBps: 12, route: { kind: 'split', legs: [{ dex: 'stonfi', venue: 'stonfi-v2', pool: COIN, shareBps: 6000, amountIn: '3', amountOut: '4', stop: { asset: ME, symbol: 'USD₮', decimals: 6 } }, { dex: 'moon', venue: 'moon-clmm', pool: COIN, shareBps: 4000, amountIn: '3', amountOut: '4', stop: null }] },
  defaultPool: { dex: 'dedust', venue: 'dedust-v2', pool: COIN, amountOut: '5' }, savedNano: '7', transaction: { messageCount: 3, attachedNano: '5', requiredBalanceNano: '5', networkFeeNano: '5' }, fees: { platformFeeNano: '100000000', partnerFeeNano: '0', how: 'separate-message' }, gramUsd: 1.2, blockTime: now, mustAccept: ['honeypot'], warnings: ['taxed', 'high_price_impact'] } as unknown as { [k: string]: Json };
const TX = { validUntil: now + 100, from: ME, network: '-239', messages: [{ address: 'EQ', amount: '5', payload: 'te6' }, { address: 'EQ', amount: '6' }] };
const BUILD = { trackId: 't1', buildId: 'b1', wallet: { address: ME, exists: true }, side: 'sell', amountIn: '5000000000', minAmountOut: '96900000000', expiresAt: now + 100, transaction: TX } as unknown as Json;
const TRACK = { trackId: 't1', status: 'refunded', final: true, received: [{ asset: 'native', symbol: 'GRAM', decimals: 9, amount: '7000000000', exact: true }], returned: [{ asset: COIN, symbol: 'X', decimals: 9, amount: '9' }], legs: [{ dex: 'moon', status: 'refunded', reason: 'graduated', received: { asset: 'native', symbol: 'GRAM', decimals: 9, amount: '7' } }, { dex: 'stonfi', status: 'success', reason: null, received: null }], txHash: 'aa', validUntil: now + 100, updatedAt: now } as unknown as Json;

const raw: string[] = [], codes: Record<string, number> = {};
let ways = 0;
/** what came of it: an error that is none of this library's is a mistake here */
const of = async <T>(what: string, m: { at: string; now: unknown }, f: () => Promise<T>): Promise<T | OneShotError> => {
  ways++;
  try { const r = await f(); codes.fine = (codes.fine ?? 0) + 1; return r; }
  catch (e) { if (!(e instanceof OneShotError)) { raw.push(`${what} ${m.at} = ${JSON.stringify(m.now)}: ${String(e)}`); return new OneShotError({ code: 'raw', message: String(e) }); } codes[e.code] = (codes[e.code] ?? 0) + 1; return e; }
};
const P: Omit<SwapParams, 'sign'> = { from: COIN, to: GRAM, amount: '5000000000', wallet: ME, slippageBps: 300, verify: false, accept: ['honeypot'], maxImpactBps: 10_000 };

{ // reading: every place of every answer
  const calls: [string, Json, (s: OneShot) => Promise<unknown>][] = [
    ['quote', QUOTE, async (s) => { const q = await s.quote({ from: COIN, to: GRAM, amount: '5000000000', wallet: ME, slippageBps: 300 }); for (const l of ['en', 'ru', 'zh'] as const) explain(q, l); unsound(q, q.route.legs.length); return q; }],
    ['tokens', { tokens: [{ address: COIN, symbol: 'X', decimals: 9 }], nextCursor: null, gramUsd: 1 }, async (s) => { await s.tokens(); await s.tokensByAddress([COIN]); return s.find('X'); }],
    ['token', { address: COIN, symbol: 'X', decimals: 9 }, async (s) => { await s.find(COIN); return s.amount(COIN, '2'); }],
    ['pools', { pools: [{ dex: 'moon' }], nextCursor: null }, async (s) => { for await (const x of s.allPools()) return x; return null; }],
    ['balances', { native: '5', [COIN]: null }, (s) => s.balances(ME, ['native', COIN])],
    ['build', BUILD, (s) => s.build(QUOTE as unknown as Quote)],
    ['unlock', { locked: true, trackId: 't1', transaction: TX } as unknown as Json, (s) => s.unlockTransaction(ME, COIN)],
    ['track', TRACK, (s) => s.track('t1')],
  ];
  const told: string[] = [];
  for (const [what, body, f] of calls) {
    for (const m of [...mutants(body), ...[null, 5, 'x', [], [5], true].map((x) => ({ at: '', now: x as Json, x: x as Json }))]) {
      const r = await of(what, m, () => f(door(() => m.x)));
      if (r instanceof OneShotError && !['bad_response', 'unknown_token', 'not_found'].includes(r.code)) told.push(`${what} ${m.at} = ${JSON.stringify(m.now)}: ${r.code}`);
    }
  }
  check(`D1 ${ways} answers with one place that is not as it should be: read, or told as «bad_response»`, raw.length === 0 && ways > 2000 && codes.bad_response! > 800 && codes.fine! > 500 && !told.length, [raw.slice(0, 8), told.slice(0, 8), codes]);
}
{ // the errors themselves
  raw.length = 0; const from = ways, other: string[] = [];
  for (const status of [400, 409, 500, 503]) for (const m of mutants({ error: { code: 'quote_moved', message: 'm', details: { reason: 'later', field: 'x' }, requestId: 'r' } })) {
    const r = await of('error', m, () => door(() => new Response(JSON.stringify(m.x), { status })).tokens());
    if (!(r instanceof OneShotError) || typeof r.message !== 'string' || typeof r.code !== 'string' || (r.requestId !== null && typeof r.requestId !== 'string') || Array.isArray(r.details)) other.push(`${m.at} = ${JSON.stringify(m.now)}`);
  }
  check(`D2 … and ${ways - from} errors of the service that are not in its form: an error all the same, its parts what they should be`, !raw.length && !other.length && ways - from > 300, [raw.slice(0, 5), other.slice(0, 5)]);
}
{ // the whole way
  raw.length = 0; const from = ways, lost: string[] = [], signedFor: string[] = [];
  const run = (over: { quote?: Json; build?: Json; track?: Json }, m: { at: string; now: unknown }, what: string): Promise<unknown> => {
    let signed = false, tracks = 0;
    const shot = door((p) => (p === 'quote' ? 'quote' in over ? over.quote : QUOTE : p === 'swap/build' ? 'build' in over ? over.build : BUILD : 'track' in over && !tracks++ ? over.track : TRACK));
    return of(what, m, () => shot.swap({ ...P, sign: (t) => { signed = true; if (!t.messages.length || typeof t.validUntil !== 'number') signedFor.push(`${what} ${m.at}`); return { boc: 'te6' }; } })).then((r) => {
      if (signed && (r instanceof OneShotError ? r.trackId !== 't1' && !(what === 'build' && r.trackId) : r.status !== 'refunded' && m.at !== 'status')) lost.push(`${what} ${m.at} = ${JSON.stringify(m.now)}: ${r instanceof OneShotError ? `${r.code} ${r.message}` : r.status}`);
      if (!(r instanceof OneShotError)) for (const l of ['en', 'ru'] as const) explain(r, l);
    });
  };
  for (const m of mutants(QUOTE)) await run({ quote: m.x! }, m, 'quote');
  for (const m of mutants(BUILD)) await run({ build: m.x! }, m, 'build');
  for (const m of mutants(TRACK)) if (!(m.at === 'final' && m.now !== true) || ways % 2) await run({ track: m.x! }, m, 'track');
  check(`D3 swap(), ${ways - from} times with one odd place in the quote, the build or the track: no mistake of the language, no wallet asked for a transaction that is none, and after the signature the end or an error with the trackId`, !raw.length && !lost.length && !signedFor.length && ways - from > 1500, [raw.slice(0, 8), lost.slice(0, 8), signedFor.slice(0, 5)]);
}
{ // what cannot be read is left out, the rest is told
  const t = async (o: object): Promise<SwapResult> => (await door((p) => (p === 'quote' ? QUOTE : p === 'swap/build' ? BUILD : { ...(TRACK as object), ...o })).swap({ ...P, sign: () => 'te6' })), a = await t({ received: [{ asset: 'native', amount: '1.5' }, { asset: 'native', symbol: 5, decimals: 'x', amount: '2000000000' }, null, 7], legs: 'none', returned: null, txHash: 5, validUntil: '9', updatedAt: null });
  check('D4 of a track what cannot be read is left out, and the end is told with all the rest', a.status === 'refunded' && !a.ok && JSON.stringify(a.received) === '[{"asset":"native","symbol":null,"decimals":null,"amount":"2000000000"}]' && a.net[0]!.amount === '1900000000' && a.returned.length === 0 && a.track.legs.length === 0 && a.txHash === null && a.track.validUntil === 0 && a.track.updatedAt === 0, a.track);
}
{ // confirm: an object that says neither yes nor what is accepted
  let signed = 0;
  const say = async (x: unknown): Promise<string> => { const e = await door((p) => (p === 'quote' ? QUOTE : p === 'swap/build' ? BUILD : TRACK)).swap({ ...P, confirm: (() => x) as never, sign: () => { signed++; } }).then(() => 'swapped', (x: unknown) => (x instanceof OneShotError ? `${x.code} ${String(x.details.field ?? '')}`.trim() : `raw ${String(x)}`)); return e; };
  const no = await Promise.all([{}, { accept: 'honeypot' }, { accept: null }, { accept: 5 }, { accepted: ['honeypot'] }, []].map(say)), nay = await Promise.all([false, null, undefined, 0, '', 'yes', 1].map(say)), before = signed, yes = await Promise.all([true, { accept: ['honeypot'] }, { accept: [] }, { accept: new Set(['honeypot']) }].map(say));
  check('D5 confirm: an object without a list of risks is a mistake, and told before anything is signed; what is not «yes» is a no', no.every((x) => x === 'invalid_request confirm') && nay.every((x) => x === 'declined') && before === 0 && yes.every((x) => x === 'swapped') && signed === 4, [no, nay, yes]);
}
{ // a wallet that gives back, or throws, whatever it likes
  const say = async (sign: () => unknown): Promise<string> => door((p) => (p === 'quote' ? QUOTE : p === 'swap/build' ? BUILD : TRACK)).swap({ ...P, sign: sign as never }).then((r) => r.status, (x: unknown) => (x instanceof OneShotError ? `${x.code} ${x.trackId}` : `raw ${String(x)}`));
  const back = await Promise.all([{ boc: 5 }, { boc: 5n }, { hash: {} }, { boc: null, hash: 'ab' }, [], 5, 5n, Symbol('x'), new Map()].map((x) => say(() => x))), thrown = await Promise.all([null, undefined, 5, Symbol('x'), Object.create(null), { message: Object.create(null), name: Symbol('y') }].map((x) => say(() => { throw x; })));
  check('D6 whatever a wallet gives back or throws: the chain is asked, and the end is told', [...back, ...thrown].every((x) => x === 'refunded'), [back, thrown]);
  const own = await Promise.all([null, Object.create(null), new TypeError('mine')].map((x) => door((p) => (p === 'quote' ? QUOTE : p === 'swap/build' ? BUILD : TRACK)).swap({ ...P, sign: () => 'te6', onStatus: () => { throw x; } }).catch((e: unknown) => (e instanceof OneShotError ? `${e.code} ${e.trackId}` : 'raw'))));
  const heard = await new OneShot({ retries: 0, onResponse: (r) => { if (r.kind === 'track') throw new TypeError('mine'); }, fetch: async (url) => answer(url.includes('/quote') ? QUOTE : url.endsWith('/build') ? BUILD : TRACK) }).swap({ ...P, sign: () => 'te6' }).catch((e: unknown) => (e instanceof OneShotError ? `${e.code} ${e.trackId}` : 'raw'));
  check('D7 … and what the caller\'s own onStatus or onResponse throws then ends in «aborted» with the trackId', [...own, heard].every((x) => x === 'aborted t1'), [own, heard]);
}
{ // quotes that do not hold together, from a service that lies: nothing is built of them
  const odd = async (q: object, o: Partial<SwapParams> = {}): Promise<string> => { const seen: string[] = []; return door((p) => { seen.push(p); return p === 'quote' ? { ...QUOTE, ...q } : p === 'swap/build' ? BUILD : TRACK; }).swap({ ...P, ...o, sign: () => { seen.push('signed'); } }).then(() => 'swapped', (x: OneShotError) => `${x.code} ${x.message.split(': ')[1] ?? ''}|${seen.join()}`); };
  const l = await Promise.all([odd({ minAmountOut: '90000000000' }), odd({ minAmountOut: '99900000001' }), odd({ minAmountOut: '0' }), odd({ minAmountOut: '0', slippageBps: 10_000 }, { slippageBps: 10_000 }), odd({ slippageBps: 9_999 }, { slippageBps: 300 }), odd({ minAmountOut: '90000000000' }, { confirm: () => true })]);
  check('D8 less at the least than the slippage allows, more than expected, nothing at all, another slippage than asked: nothing is built, with `confirm` or without', JSON.stringify(l) === JSON.stringify(['bad_response it promises less than its slippage allows|quote', 'bad_response it promises more than it expects|quote', 'amount_too_small take more, or a smaller slippage|quote', 'amount_too_small take more, or a smaller slippage|quote', 'bad_response another slippage|quote', 'bad_response it promises less than its slippage allows|quote']), l);
}
{ // the stream: a message with an odd place is no end, and nothing is thrown into the socket
  let bad = 0, n = 0, heard = 0, told = 0; const foreign: unknown[] = [];
  let sock: { on: Record<string, (e: { data?: unknown }) => void> } | null = null;
  class Fake implements SocketLike { readyState = 1; on: Record<string, (e: { data?: unknown }) => void> = {}; constructor() { sock = this; } send(): void { /* heard */ } close(): void { /* gone */ } addEventListener(t: string, f: (e: { data?: unknown }) => void): void { this.on[t] = f; } }
  const w = watch(door(() => QUOTE), { from: COIN, to: GRAM, amount: '5000000000', wallet: ME, slippageBps: 300 }, { WebSocket: Fake as never, onQuote: () => { heard++; }, onError: (e) => { told++; if (!(e instanceof OneShotError) || typeof e.message !== 'string') foreign.push(e); } });
  w.closed.catch((e) => foreign.push(e));
  sock!.on.open!({});
  for (const msg of [{ type: 'quote', id: 0, quote: QUOTE, venues: { venues: [] }, book: null }, { type: 'error', id: 0, error: { code: 'no_route', message: 'm', details: { reason: 'later' }, requestId: 'r' }, retryAfterMs: 5 }, { type: 'still', id: 0, blockTime: 5 }, { type: 'bye', reason: 'restart' }]) for (const m of mutants(msg as unknown as Json)) { n++; try { sock!.on.message!({ data: JSON.stringify(m.x) }); } catch (e) { bad++; foreign.push(String(e)); } }
  const live = w.live; w.close();
  check(`D9 the stream: ${n} messages with one odd place, none ends it, none is thrown into the socket; ${heard} quotes and ${told} errors came through`, !bad && !foreign.length && live && heard > 100 && told > 100, [bad, foreign.slice(0, 5), live, heard, told]);
}
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);

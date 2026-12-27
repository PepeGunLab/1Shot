/* The client, the whole way of a swap, waiting, the stream and a wallet with its own key: against a made-up server, no network. Run: node --import tsx test/client-test.ts */
import { readFileSync } from 'node:fs';
import { inspect } from 'node:util';
import { gunzipSync } from 'node:zlib';
import { Address, beginCell, Cell, loadMessage, storeMessageRelaxed } from '@ton/core';
import { keyPairFromSeed } from '@ton/crypto';
import { WalletContractV4, WalletContractV5R1 } from '@ton/ton';
import { formatAmount, formatGram, formatUnits, GRAM, isRejection, nameOf, OneShot, OneShotError, parseGram, parseUnits, type FetchAnswer, type FetchInit, type Quote, type ResponseInfo, type SwapParams, type Track } from '../src/index.js';
import { Line, Room } from '../src/line.js';
import { watch, type LiveQuote, type SocketLike } from '../src/stream.js';
import { timing } from '../src/swap.js';
import { explain } from '../src/words.js';
import { keyWallet, messagesOf } from '../src/ton.js';
import { parseBoc } from '../src/verify/cell.js';

let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 900) : ''}`); };
const KEY = 'p1s_sk_' + 'S'.repeat(43), COIN = 'EQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCALE', ME = '0:' + '11'.repeat(32);
interface Call { url: URL; init: FetchInit; body: Record<string, unknown> | null }
type Answer = [status: number, body: unknown, headers?: Record<string, string>] | Error | 'silent';
/** a server that answers by `f`; what it was asked is kept */
function server(f: (c: Call, n: number) => Answer) {
  const calls: Call[] = [];
  const fetch = async (url: string, init: FetchInit): Promise<FetchAnswer> => {
    const c: Call = { url: new URL(url), init, body: init.body ? JSON.parse(init.body) : null };
    calls.push(c);
    const a = f(c, calls.length);
    if (a === 'silent') return new Promise((_, no) => init.signal!.addEventListener('abort', () => no(new Error('aborted'))));
    if (a instanceof Error) throw a;
    const h = Object.fromEntries(Object.entries(a[2] ?? {}).map(([k, v]) => [k.toLowerCase(), v]));
    return { status: a[0], headers: { get: (n) => h[n.toLowerCase()] ?? null }, text: async () => (typeof a[1] === 'string' ? a[1] : JSON.stringify(a[1])) };
  };
  return { calls, fetch };
}
const refuse = (status: number, code: string, details?: Record<string, unknown>, headers?: Record<string, string>): Answer => [status, { error: { code, message: code, requestId: 'r_1', ...(details ? { details } : {}) } }, headers];
const thrown = async (f: () => unknown): Promise<OneShotError> => { try { await f(); } catch (e) { return e as OneShotError; } return new OneShotError({ code: 'nothing_thrown', message: '' }); };

/** a quote that answers its question */
const echo = (c: Call): Record<string, unknown> => { const g = (k: string): string | null => c.url.searchParams.get(k), raw = (a: string): string => (a === 'native' || a.includes(':') ? a : Address.parse(a).toRawString()); return { quoteId: 'q', side: g('from') === 'native' ? 'buy' : 'sell', from: { asset: raw(g('from')!) }, to: { asset: raw(g('to')!) }, wallet: g('wallet') && raw(g('wallet')!), slippageBps: Number(g('slippageBps') ?? 100), amountIn: g('amount'), amountOut: '1', minAmountOut: '1', priceImpactBps: 0, route: { kind: 'single', legs: [] }, fees: { platformFeeNano: '0', partnerFeeNano: '0' }, warnings: [], mustAccept: [] }; };
/** a transaction as far as its form goes */
const FORM = { validUntil: 1, messages: [{ address: 'x', amount: '1' }] };

// ── U ──
check('U1 parseUnits: exact both ways', parseGram('12.5') === '12500000000' && parseGram('0.000000001') === '1' && parseUnits('1.50', 6) === '1500000' && parseGram(7n) === '7000000000' && parseUnits('5', 0) === '5' && formatGram('12500000000') === '12.5' && formatGram('1') === '0.000000001' && formatUnits(-1500000n, 6) === '-1.5' && formatUnits('123456789', 9, 2) === '0.12' && formatUnits('-1', 9, 2) === '0' && formatUnits('5', 0) === '5');
{ const bad = [() => parseGram('1.0000000001'), () => parseGram('1e9'), () => parseGram('-1'), () => parseGram(''), () => parseGram(0.1 as never), () => formatGram('1.5'), () => parseUnits('1', -1), () => parseUnits('1' + '0'.repeat(400), 9), () => parseUnits('0.' + '0'.repeat(400), 9), () => parseGram('9'.repeat(1_000_000))].filter((f) => { try { f(); return true; } catch (e) { return !(e instanceof OneShotError); } }); check('U2 what is no amount is refused: too many decimals, 1e9, a minus, nothing, a number, a text without end (and the error is a short one)', bad.length === 0 && (await thrown(() => parseGram('9'.repeat(1_000_000)))).message.length < 200, bad.map(String)); }

check('U3 for a person: cut off, never rounded up, thousands apart; decimals nobody knows are said to be that', JSON.stringify([formatAmount('12500250900000', { symbol: 'NOT', decimals: 9 }), formatAmount('19889999999', 'native'), formatAmount('19889999999', 'TON'), formatAmount('1234', { symbol: null, decimals: 9, friendly: 'EQCYbkfBwma4UAMU2HxWtfmlzJR7ggr_kwljR5or_52c3z404' }), formatAmount('0', { symbol: 'X', decimals: 6 }), formatAmount('5', { asset: 'native' }), formatAmount(-1500000n, { symbol: 'USD₮', decimals: 6 }), formatAmount('12500', { symbol: 'NEW', decimals: null }), formatAmount('1234567891', { symbol: 'X', decimals: 9 }, 2)]).replace(/\u00a0/g, '_')
  === JSON.stringify(['12_500.25_NOT', '19.8899_GRAM', '19.8899_GRAM', '0.000001234_EQCY…z404', '0_X', '0.000000005_GRAM', '-1.5_USD₮', '12500 units of NEW', '1.23_X']), [formatAmount('12500250900000', { symbol: 'NOT', decimals: 9 }), formatAmount('1234', { symbol: null, decimals: 9, friendly: 'EQCYbkfBwma4UAMU2HxWtfmlzJR7ggr_kwljR5or_52c3z404' })]);

// ── C ──
{
  const s = server((c) => [200, c.url.pathname === '/v1/quote' ? echo(c) : c.url.pathname === '/v1/swap/build' ? { wallet: { address: c.body!.wallet }, side: 'buy', amountIn: '1', minAmountOut: '1', trackId: 't1', transaction: FORM } : c.url.pathname.endsWith('/balances') ? { native: '1', [COIN]: null } : { address: COIN, tokens: [], pools: [], status: 'pending', final: false }, { 'RateLimit-Limit': '20', 'RateLimit-Remaining': '19', 'RateLimit-Reset': '1', 'X-Request-Id': 'r_9' }]), seen: ResponseInfo[] = [], shot = new OneShot({ apiKey: KEY, fetch: s.fetch, baseUrl: 'https://x.test/', onResponse: (r) => seen.push(r) });
  await shot.health(); await shot.tokens({ search: '$PEPE & co', limit: 5 }); await shot.token(COIN); await shot.pools({ token: COIN, dex: 'dedust' });
  await shot.quote({ from: GRAM, to: COIN, amount: 10n ** 10n, slippageBps: 50, wallet: ME, exclude: ['moon', 'tonco'], direct: true, maxMessages: 255 }); await shot.quote({ from: GRAM, to: COIN, amount: '1' });
  await shot.venues({ from: GRAM, to: COIN, amount: '5' }); await shot.build('q2.x', { wallet: ME, validForSeconds: 60, accept: ['honeypot'] }); await shot.build({ quoteId: 'q2.y', wallet: ME, warnings: [], side: 'buy', amountIn: '1', minAmountOut: '1' } as unknown as Quote);
  await shot.track('t1.x'); await shot.track('t1.x', { boc: 'te6=' }); await shot.track('t1.x', { hash: 'ab' }); await shot.balances(ME, ['native', COIN]); await shot.latestSwaps();
  const asked = s.calls.map((c) => `${c.init.method} ${c.url.pathname}${c.url.search}${c.body ? ' ' + JSON.stringify(c.body) : ''}`), want = [
    'GET /v1/health', 'GET /v1/tokens?search=%24PEPE%20%26%20co&limit=5', `GET /v1/tokens/${COIN}`, `GET /v1/pools?token=${COIN}&dex=dedust`,
    `GET /v1/quote?from=native&to=${COIN}&amount=10000000000&slippageBps=50&wallet=${encodeURIComponent(ME)}&exclude=moon%2Ctonco&direct=true&maxMessages=255`, `GET /v1/quote?from=native&to=${COIN}&amount=1`, `GET /v1/venues?from=native&to=${COIN}&amount=5`,
    `POST /v1/swap/build {"quoteId":"q2.x","wallet":"${ME}","validForSeconds":60,"accept":["honeypot"]}`, `POST /v1/swap/build {"quoteId":"q2.y","wallet":"${ME}"}`,
    'POST /v1/swap/track {"trackId":"t1.x"}', 'POST /v1/swap/track {"trackId":"t1.x","externalBoc":"te6="}', 'POST /v1/swap/track {"trackId":"t1.x","messageHash":"ab"}', `GET /v1/wallets/${encodeURIComponent(ME)}/balances?assets=native,${COIN}`, 'GET /v1/swaps/latest'];
  check('C1 every call as the contract has it', JSON.stringify(asked) === JSON.stringify(want), asked.filter((x, i) => x !== want[i]));
  check('C2 the key goes in the header, never with health; what the server says of the allowance is kept and told, without a wallet', s.calls[0]!.init.headers.authorization === undefined && s.calls.slice(1).every((c) => c.init.headers.authorization === `Bearer ${KEY}`) && shot.limits.quote?.remaining === 19 && seen.length === 14 && seen[4]!.kind === 'quote' && seen[4]!.requestId === 'r_9' && !JSON.stringify(seen).includes('11111'), seen[4]);
  const said = [JSON.stringify(shot), inspect(shot, { depth: 5, showHidden: true }), String(await thrown(() => new OneShot({ apiKey: KEY, fetch: async () => { throw new Error('x'); }, retries: 0 }).tokens()))].join('\n');
  check('C3 the key is in no text of the object or of an error', !said.includes('SSSS'), said.slice(0, 300));
  check('C4 amounts: a number, zero, a fraction refused before anything is asked', (await Promise.all([1.5, 0, 10].map((a) => thrown(() => shot.quote({ from: GRAM, to: COIN, amount: a as never }))))).every((e) => e.code === 'invalid_request') && (await thrown(() => shot.quote({ from: GRAM, to: COIN, amount: '0' }))).code === 'invalid_request' && s.calls.length === 14);
}
{
  const A = JSON.parse(readFileSync(new URL('../../fixtures/answers.json', import.meta.url), 'utf8')) as Record<string, { answer: unknown }>, seen: ResponseInfo[] = [];
  const s = server((c) => [200, A[c.url.pathname === '/v1/stats' ? 'stats' : c.url.pathname === '/v1/coins' ? 'coins' : 'coin']!.answer, { 'RateLimit-Limit': '10', 'RateLimit-Remaining': '9', 'RateLimit-Reset': '1' }]), shot = new OneShot({ apiKey: KEY, fetch: s.fetch, onResponse: (r) => { seen.push(r); } });
  const st = await shot.stats(), all = await shot.coins(), one = await shot.coin(' jury '), none = await thrown(() => shot.coin(' '));
  check('C10 what is open to everybody is asked without the key: how much is traded, the coins with a page, one of them by its name', JSON.stringify(s.calls.map((c) => `${c.init.method} ${c.url.pathname}`)) === JSON.stringify(['GET /v1/stats', 'GET /v1/coins', 'GET /v1/coins/jury'])
    && s.calls.every((c) => c.init.headers.authorization === undefined) && JSON.stringify(seen.map((r) => [r.kind, r.path])) === JSON.stringify([['stats', '/v1/stats'], ['coins', '/v1/coins'], ['coins', '/v1/coins/{name}']]) && shot.limits.stats?.limit === 10 && none.code === 'invalid_request');
  const day = Object.values(st.views.all.days)[0]!;
  check('C11 … and what they say', st.views.bot.all.n > 0 && day.length === 3 && day[0] > 0 && st.views.all.venues[0]![2] >= st.views.all.venues[1]![2] && all.coins[0]!.name === 'gram' && all.coins[0]!.address === '' && one.symbol === 'JURY' && one.decimals === 9 && one.raw.startsWith('-1:') && one.check.verdict === 'ok' && one.pools.length > 0
    && one.chart.h[0]! > 1_700_000_000 && formatAmount(one.supply!, one) === '2\u00a0000\u00a0000\u00a0JURY', [day, st.views.all.venues, one.symbol, formatAmount(one.supply!, one)]);
  const bad = await Promise.all([[{ views: {} }, 'stats'], [{ coins: [{ symbol: 'X' }] }, 'coins'], [{ name: 'x', symbol: 'X', decimals: 300, raw: '0:1' }, 'coin'], [{ name: 'x', symbol: 'X', decimals: 9 }, 'coin']].map(([a, k]) => thrown(() => { const o = new OneShot({ fetch: server(() => [200, a]).fetch }); return k === 'stats' ? o.stats() : k === 'coins' ? o.coins() : o.coin('x'); })));
  check('C12 … one that is not the API\'s is told as that', bad.every((x) => x.code === 'bad_response'), bad.map((x) => x.message));
}
{
  const g = globalThis as { window?: unknown; document?: unknown; WorkerGlobalScope?: unknown };
  g.window = {}; g.document = {};
  const no = await thrown(() => new OneShot({ apiKey: KEY })), own = await thrown(() => new OneShot({ apiKey: KEY, dangerouslyAllowBrowser: true })), pub = await thrown(() => new OneShot({ apiKey: 'p1s_pk_x' }));
  delete g.window; delete g.document;
  check('C5 a secret key in a browser: refused, unless the caller says he knows; a publishable one: fine', no.code === 'unsafe_key' && own.code === 'nothing_thrown' && pub.code === 'nothing_thrown');
  const was = Object.getOwnPropertyDescriptor(globalThis, 'navigator'), as = async (userAgent: string | undefined, worker = true): Promise<string> => { Object.defineProperty(globalThis, 'navigator', { value: { userAgent }, configurable: true }); if (worker) g.WorkerGlobalScope = class {}; const e = await thrown(() => new OneShot({ apiKey: KEY })); delete g.WorkerGlobalScope; return e.code; };
  const page = await as('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15'), servers = [await as('Cloudflare-Workers'), await as('Deno/2.5.0'), await as(undefined), await as('Node.js/24', false), await as('Mozilla/5.0 (a server that says so of itself)', false)];
  if (was) Object.defineProperty(globalThis, 'navigator', was); else delete (globalThis as { navigator?: unknown }).navigator;
  check('C9 … and so in a browser\'s worker, a service worker too; a server\'s own worker (Cloudflare, Deno) is a server', page === 'unsafe_key' && servers.every((x) => x === 'nothing_thrown'), [page, servers]);
}
{
  const s = server((c) => { const n = Number(c.url.searchParams.get('cursor') ?? 0); return [200, { tokens: [{ address: 'a', symbol: `T${n}` }, { address: 'b', symbol: `U${n}` }], nextCursor: n < 2 ? String(n + 1) : null }]; }), got: string[] = [];
  for await (const t of new OneShot({ fetch: s.fetch }).allTokens({ search: 'x' })) got.push(t.symbol!);
  check('C6 allTokens: page after page, a hundred at once', got.join() === 'T0,U0,T1,U1,T2,U2' && s.calls.every((c) => c.url.searchParams.get('limit') === '100' && c.url.searchParams.get('search') === 'x'));
  const w = server((c) => { const l = c.url.searchParams.get('addresses')!.split(','); return [200, { tokens: l.filter((x) => x !== 'a7').map((address) => ({ address })), nextCursor: null, gramUsd: l.length }]; }), by = new OneShot({ fetch: w.fetch }), many = Array.from({ length: 250 }, (_x, i) => `a${i}`);
  const none = await by.tokensByAddress([]), before = w.calls.length, few = await by.tokensByAddress(['a1', 'a7', 'a3']), lot = await by.tokensByAddress(many);
  check('C8 tokensByAddress: none asked for, none given, and nobody is asked; a list by the hundred, one answer; nothing else stands in the question', none.tokens.length === 0 && none.nextCursor === null && before === 0 && few.tokens.map((x) => x.address).join() === 'a1,a3' && few.gramUsd === 3
    && lot.tokens.length === 249 && lot.tokens[248]!.address === 'a249' && w.calls.length === 4 && w.calls.every((c) => [...c.url.searchParams.keys()].join() === 'addresses') && w.calls.map((c) => c.url.searchParams.get('addresses')!.split(',').length).join() === '3,100,100,50', w.calls.map((c) => c.url.search.slice(0, 60)));
  const d = server(() => [200, { address: COIN, decimals: 6 }]), shot = new OneShot({ fetch: d.fetch });
  check('C7 amount(): the coin\'s decimals asked once, GRAM\'s never', (await shot.amount(COIN, '1.5')) === '1500000' && (await shot.amount(COIN, '2')) === '2000000' && (await shot.amount(GRAM, '2')) === '2000000000' && d.calls.length === 1);
}
{
  const s = server((_c, n) => (n === 1 ? refuse(429, 'rate_limited', undefined, { 'Retry-After': '0' }) : n === 2 ? new Error('reset') : [200, { tokens: [] }])), t0 = Date.now();
  await new OneShot({ fetch: s.fetch, maxWaitMs: 20 }).tokens();
  check('E1 429 and a lost connection: asked again, then answered', s.calls.length === 3 && Date.now() - t0 < 2000);
  const e2 = server(() => refuse(503, 'unavailable', { reason: 'later' }, { 'Retry-After': '1' })), x = await thrown(() => new OneShot({ fetch: e2.fetch, retries: 1, maxWaitMs: 5 }).tokens());
  check('E2 503 again and again: told with its reason, its number and how long to wait', x.code === 'unavailable' && x.reason === 'later' && x.status === 503 && x.retryAfter === 1 && x.requestId === 'r_1' && x.retryable && !x.requote && e2.calls.length === 2, x);
  const e3 = server(() => refuse(409, 'quote_moved', { amountOut: '5' })), y = await thrown(() => new OneShot({ fetch: e3.fetch }).build('q', { wallet: ME }));
  check('E3 what asking again does not mend is told at once', y.code === 'quote_moved' && y.requote && !y.retryable && e3.calls.length === 1 && y.details.amountOut === '5');
  const html = await thrown(() => new OneShot({ fetch: server(() => [502, '<html>']).fetch, retries: 0 }).tokens()), odd = await thrown(() => new OneShot({ fetch: server(() => [200, 'null']).fetch }).tokens()), slow = await thrown(() => new OneShot({ fetch: server(() => 'silent').fetch, timeoutMs: 30, retries: 0 }).tokens());
  check('E4 a proxy\'s page, an answer that is nothing, silence', html.code === 'unavailable' && odd.code === 'bad_response' && slow.code === 'network_error' && /30 ms/.test(slow.message), [html, odd, slow].map((z) => z.message));
  const ac = new AbortController(), q = thrown(() => new OneShot({ fetch: server(() => 'silent').fetch }).tokens({}, { signal: ac.signal }));
  setTimeout(() => ac.abort(), 20);
  check('E5 stopped by the caller\'s signal: at once, not asked again', (await q).code === 'aborted');
}

// ── S: the whole way ──
interface Case { name: string; ask: { side: 'buy' | 'sell'; wallet: string; master: string; amountIn: string; minOut: string; slippageBps: number; fees: { nano: string }[]; maxMessages: number; now: number }; request: { validUntil: number; messages: { address: string; amount: string; payload?: string }[] }; reads: { accounts: Record<string, { code: string; data: string } | null>; wallets: Record<string, string>; held: Record<string, string> }; altered: { name: string; request: never }[]; also?: { request: { validUntil: number; messages: { address: string; amount: string; payload?: string }[] }; impactBps: number }[] }
const V = JSON.parse(gunzipSync(readFileSync(new URL('../../vectors/verify.json.gz', import.meta.url))).toString('utf8')) as { codes: Record<string, string>; cases: Case[]; unlocks: { ask: { wallet: string; master: string }; request: Case['request'] }[] };
const one = V.cases.find((c) => c.ask.side === 'buy' && c.ask.fees.length === 1 && !('cutBps' in c.ask && c.ask.cutBps))!;
const now = Math.floor(Date.now() / 1000);
const quote = (o: Record<string, unknown> = {}): Record<string, unknown> => ({
  quoteId: 'q1', expiresAt: now + 30, side: 'buy', wallet: one.ask.wallet, from: { asset: 'native', symbol: 'GRAM', decimals: 9 }, to: { asset: one.ask.master, symbol: 'X', decimals: 9 }, amountIn: one.ask.amountIn, amountOut: one.ask.minOut, minAmountOut: one.ask.minOut,
  slippageBps: one.ask.slippageBps, priceImpactBps: 0, route: { kind: 'single', legs: [{ dex: 'stonfi' }] }, fees: { platformFeeNano: one.ask.fees[0]!.nano, partnerFeeNano: '0', how: 'separate-message' }, mustAccept: [], warnings: [], ...o,
});
const build = (request: unknown = one.request, o: Record<string, unknown> = {}): Record<string, unknown> => ({ trackId: 't1', buildId: 'b1', wallet: { address: one.ask.wallet }, side: 'buy', amountIn: one.ask.amountIn, minAmountOut: one.ask.minOut, transaction: request, ...o });
const track = (status: string, o: Record<string, unknown> = {}): Record<string, unknown> => ({ status, final: !['pending'].includes(status), received: status === 'success' ? [{ asset: one.ask.master, amount: '7' }] : [], returned: [], legs: [{ status }], txHash: status === 'pending' ? null : 'aa', validUntil: now + 100, updatedAt: now, ...o });
const P = { from: GRAM, to: one.ask.master, amount: one.ask.amountIn, wallet: one.ask.wallet, slippageBps: one.ask.slippageBps, maxMessages: one.ask.maxMessages };
/** a door with a script: answers for quotes, builds and tracks in their order, the last one again and again */
function door(o: { quotes?: Answer[]; builds?: Answer[]; tracks?: Answer[] }) {
  const n = { quote: 0, build: 0, track: 0 }, at = (l: Answer[], i: number): Answer => l[Math.min(i, l.length - 1)]!;
  return server((c) => (c.url.pathname === '/v1/quote' ? at(o.quotes ?? [[200, quote()]], n.quote++) : c.url.pathname === '/v1/swap/build' ? at(o.builds ?? [[200, build()]], n.build++) : at(o.tracks ?? [[200, track('success')]], n.track++)));
}
const paths = (s: { calls: Call[] }): string => s.calls.map((c) => c.url.pathname.split('/').pop()).join();
const go = async (s: ReturnType<typeof door>, o: Partial<SwapParams> = {}) => { const signed: unknown[] = []; const r = await new OneShot({ fetch: s.fetch, maxWaitMs: 1 }).swap({ ...P, verify: false, sign: (t) => { signed.push(t); return { boc: 'te6signed' }; }, ...o }).catch((e: OneShotError) => e); return { r, signed }; };
{
  const s = door({ tracks: [[200, track('pending')], [200, track('success')]] }), seen: string[] = [], { r, signed } = await go(s, { onStatus: (t) => seen.push(t.status) });
  check('S1 quote, build, signature, the end; the wallet\'s answer goes along; every change is heard once', !(r instanceof Error) && r.ok && r.status === 'success' && r.txHash === 'aa' && r.received[0]!.amount === '7' && signed.length === 1 && paths(s) === 'quote,build,track,track' && s.calls[2]!.body!.externalBoc === 'te6signed' && seen.join() === 'pending,success', { r, p: paths(s), seen });
}
{
  const real = Date.now; Date.now = () => one.ask.now * 1000; // (the recorded build lives in its own time)
  const reads = { account: async (a: string) => { const x = one.reads.accounts[a]; return x ? { code: parseBoc(V.codes[x.code]!), data: parseBoc(x.data) } : null; }, walletOf: async (m: string, o: string) => one.reads.wallets[`${m}|${o}`] ?? null, held: async (w: string) => BigInt(one.reads.held[w]!) };
  const good = await go(door({}), { verify: reads }), bad: string[] = [];
  for (const t of one.altered.slice(0, 40)) { const x = await go(door({ builds: [[200, build(t.request)]] }), { verify: reads }); if (!(x.r instanceof OneShotError) || x.r.code !== 'unverified' || x.signed.length) bad.push(t.name); }
  const deaf = await go(door({}), { verify: { account: () => Promise.reject(Object.assign(new Error('x'), { unread: true })), walletOf: () => Promise.reject(Object.assign(new Error('x'), { unread: true })), held: () => Promise.reject(new Error('x')) } });
  Date.now = real;
  check('S2 a real build is proven and signed; the request that is signed is the one made of the checked parts', !(good.r instanceof Error) && good.r.ok && JSON.stringify((good.signed[0] as { messages: unknown }).messages) === JSON.stringify(one.request.messages), good.r);
  check('S3 forty altered builds: «unverified», and no wallet ever saw them', bad.length === 0, bad);
  check('S4 nobody to ask about the chain: «unverified» too, and said so', deaf.r instanceof OneShotError && deaf.r.code === 'unverified' && deaf.r.details.unread === true && !deaf.signed.length);
}
{
  const no = await go(door({}), { confirm: () => false }), nothing = await go(door({}), { confirm: (() => undefined) as never }), shown = await go(door({ quotes: [[200, quote({ quoteId: null, warnings: ['launchpad'] })]] }));
  check('S5 confirm: no, or nothing said → «declined», nothing built; a quote that is only for showing → «not_buildable»', [no, nothing].every((x) => x.r instanceof OneShotError && x.r.code === 'declined' && !x.signed.length) && shown.r instanceof OneShotError && shown.r.code === 'not_buildable');
  const trap = { quotes: [[200, quote({ mustAccept: ['honeypot'] })] as Answer] }, open = door(trap), a = await go(open), b = door(trap), c = await go(b, { accept: ['honeypot'] }), d = door(trap), e = await go(d, { confirm: (q) => ({ accept: q.mustAccept }) }), f = await go(door(trap), { confirm: () => true });
  check('S6 a risk has to be accepted by its name: in `accept` or by `confirm`; a bare yes is not enough', a.r instanceof OneShotError && a.r.code === 'risk_not_accepted' && paths(open) === 'quote' && !(c.r instanceof Error) && JSON.stringify(b.calls[1]!.body!.accept) === '["honeypot"]' && !(e.r instanceof Error) && f.r instanceof OneShotError && f.r.code === 'risk_not_accepted');
}
{
  const less = quote({ quoteId: 'q2', minAmountOut: (BigInt(one.ask.minOut) - 1n).toString() }), same = quote({ quoteId: 'q3' }), moved = refuse(409, 'quote_moved');
  const a = door({ quotes: [[200, quote()], [200, same]], builds: [refuse(410, 'quote_expired'), [200, build()]] }), ra = await go(a);
  check('S7 the quote is over: a new one of the same worth is taken without a word', !(ra.r instanceof Error) && paths(a) === 'quote,build,quote,build,track' && a.calls[3]!.body!.quoteId === 'q3', ra.r);
  const b = door({ quotes: [[200, quote()], [200, less]], builds: [moved, [200, build()]] }), rb = await go(b);
  check('S8 a worse one: never silently → «price_moved» with the new quote', rb.r instanceof OneShotError && rb.r.code === 'price_moved' && (rb.r.details.quote as Quote).quoteId === 'q2' && !rb.signed.length);
  const asked: string[] = [], said: string[][] = [], other = quote({ quoteId: 'q2', amountOut: '160000000000', minAmountOut: '155200000000' }), first = quote({ amountOut: '200000000000', minAmountOut: '194000000000' }), c = door({ quotes: [[200, first], [200, other], [200, quote({ quoteId: 'q3', amountOut: '150000000000', minAmountOut: '145500000000' })]], builds: [moved, moved, [200, build(one.request, { minAmountOut: '145500000000' })]] });
  const rc = await go(c, { confirm: (q, before) => { asked.push(`${before ? before.quoteId : 'none'}→${q.quoteId}`); said.push(explain(q, 'en', before)); return true; } });
  check('S9 … with `confirm`: the person is asked again, and is told of the quote he saw last: the second screen does not look like the first', !(rc.r instanceof Error) && asked.join() === 'none→q1,q1→q2,q2→q3' && said[0]!.length === 0 && said[1]![0] === 'The price has changed: 160\u00a0X instead of 200\u00a0X.' && said[2]![0] === 'The price has changed: 150\u00a0X instead of 160\u00a0X.', [asked, said, String(rc.r)]);
  const d = await go(door({}), { minAmountOut: BigInt(one.ask.minOut) + 1n }), e = door({ builds: [moved] }), re = await go(e);
  check('S10 less than the caller\'s own least: not even built; a price that never stands still: given up after three', d.r instanceof OneShotError && d.r.code === 'price_moved' && re.r instanceof OneShotError && re.r.code === 'quote_moved' && paths(e) === 'quote,build,quote,build,quote,build,quote,build', paths(e));
  const far = (bps: number, o: Record<string, unknown> = {}): Answer => [200, quote({ priceImpactBps: bps, ...o })], is = (x: { r: unknown; signed: unknown[] }, id = 'q1'): boolean => x.r instanceof OneShotError && x.r.code === 'high_impact' && (x.r.details.quote as Quote).quoteId === id && !x.signed.length;
  const f = door({ quotes: [far(1501)] }), over = await go(f), just = await go(door({ quotes: [far(1500)] })), named = await go(door({ quotes: [far(4000)] }), { maxImpactBps: 4000 }), low = await go(door({ quotes: [far(301)] }), { maxImpactBps: 300, confirm: () => true }), person = await go(door({ quotes: [far(6000)] }), { confirm: () => true });
  const later = await go(door({ quotes: [far(10), far(5000, { quoteId: 'q3' })], builds: [moved, [200, build()]] }));
  check('I1 a swap that moves the price far: 15 % is the most nobody has to be asked for; a limit of one\'s own; with `confirm` the person decides; a renewed quote is looked at as well', is(over) && paths(f) === 'quote' && /15\.01 %, more than 15 %/.test((over.r as Error).message) && [just, named, person].every((x) => !(x.r instanceof Error)) && is(low) && is(later, 'q3'), [over.r, just.r, named.r, low.r, person.r, later.r].map((x) => (x instanceof OneShotError ? x.code : 'ok')));
  const odd = await Promise.all([NaN, -1, 'x'].map(async (n) => { const s = door({}), x = await go(s, { maxImpactBps: n as number }); return x.r instanceof OneShotError && x.r.code === 'invalid_request' && !s.calls.length; }));
  { // a renewed quote that promises no less, but moves the price further than he saw, is shown again: the check lets the parts of a split stand as far apart as the quote says
    const c = V.cases.find((x) => x.also && x.ask.fees.length === 1 && x.ask.side === 'buy')!, also = c.also![0]!, real = Date.now; Date.now = () => c.ask.now * 1000;
    const of = (bps: number, id = 'q1') => quote({ quoteId: id, wallet: c.ask.wallet, to: { asset: c.ask.master, symbol: 'X', decimals: 9, check: { verdict: 'ok', buyTaxBps: (c.ask as { cutBps?: number }).cutBps ?? 0, sellTaxBps: 0 } }, amountIn: c.ask.amountIn, amountOut: c.ask.minOut, minAmountOut: c.ask.minOut, slippageBps: c.ask.slippageBps, fees: { platformFeeNano: c.ask.fees[0]!.nano, partnerFeeNano: '0', how: 'separate-message' }, priceImpactBps: bps });
    const reads = { account: async (a: string) => { const x = c.reads.accounts[a]; return x ? { code: parseBoc(V.codes[x.code]!), data: parseBoc(x.data) } : null; }, walletOf: async (m: string, o: string) => c.reads.wallets[`${m}|${o}`] ?? null, held: async (w: string) => BigInt(c.reads.held[w]!) };
    const asked: string[] = [], yes = (q: Quote): boolean => { asked.push(q.quoteId!); return true; }, run = async (first: number, then: number, confirm: SwapParams['confirm'] = yes) => { asked.length = 0; const x = await go(door({ quotes: [[200, of(first)], [200, of(then, 'q2')]], builds: [moved, [200, build(also.request, { wallet: { address: c.ask.wallet }, amountIn: c.ask.amountIn, minAmountOut: c.ask.minOut })]] }), { to: c.ask.master, amount: c.ask.amountIn, wallet: c.ask.wallet, slippageBps: c.ask.slippageBps, maxMessages: c.ask.maxMessages, confirm, verify: reads }); return { ...x, asked: asked.join() }; };
    const n = also.impactBps, far = await run(100, 9000), no = await run(100, 9000, (q) => { asked.push(q.quoteId!); return q.quoteId === 'q1'; }), near = await run(n - 100, n), alone = await run(100, n, null as never), lie = await run(n - 100, n - 1); Date.now = real;
    const end = (x: typeof far): string => `${x.r instanceof OneShotError ? x.r.code : 'ok'} ${x.signed.length} ${x.asked}`;
    check('I3 a renewed quote that promises no less but moves the price a per cent further is shown again; a little further, or with nobody to ask, it is not; its parts never stand further apart than it says', [far, no, near, alone, lie].map(end).join(' | ') === 'ok 1 q1,q2 | declined 0 q1,q2 | ok 1 q1 | ok 1  | unverified 0 q1', [far, no, near, alone, lie].map(end));
  }
  check('I2 a limit that is none is said to be none, before anything is asked', odd.every(Boolean), odd);
}
{
  class UserRejectsError extends Error { constructor() { super('Reject request'); this.name = 'UserRejectsError'; } }
  const s = door({}), a = await go(s, { sign: () => { throw new UserRejectsError(); } });
  check('S11 the wallet says no: «rejected», nothing is tracked', a.r instanceof OneShotError && a.r.code === 'rejected' && paths(s) === 'quote,build');
  const heard: unknown[] = [], lost = new Error('bridge closed'), b = await go(door({}), { sign: () => { throw lost; }, onSignError: (e) => heard.push(e) }), c = await go(door({ tracks: [[200, track('expired')]] }), { sign: async () => { throw lost; } }), fine = await go(door({}));
  check('S12 a lost answer is not a no: the chain is asked. The wallet\'s own error is never thrown: it stands beside the end, whatever that is', !(b.r instanceof Error) && b.r.ok && b.r.signError === lost && heard[0] === lost && !(c.r instanceof Error) && c.r.status === 'expired' && !c.r.ok && c.r.signError === lost && explain(c.r)[0] === 'The wallet did not confirm the swap, and nothing was sent.' && !(fine.r instanceof Error) && fine.r.signError === null, [String(c.r)]);
  const sent = new OneShotError({ code: 'send_failed', message: 'no server took it', details: { boc: 'te6mine' } }), d2 = door({ tracks: [[200, track('expired')]] }), own = await go(d2, { sign: () => { throw sent; } }), slow = await go(door({ tracks: [[200, track('expired')]] }), { sign: () => { throw Object.assign(new Error('nobody pressed anything'), { name: 'TimeoutError' }); } });
  check('S16 … nor what a wallet of one\'s own could not send, nor a time limit of the caller\'s own', !(own.r instanceof Error) && own.r.status === 'expired' && own.r.signError === sent && d2.calls[2]!.body!.externalBoc === 'te6mine' && /The network did not take the message/.test(explain(own.r)[0]!) && !(slow.r instanceof Error) && slow.r.status === 'expired', [String(own.r), String(slow.r)]);
  const mine = await go(door({}), { sign: () => { throw lost; }, onSignError: () => { throw new Error('my own bug'); } });
  check('S17 a mistake in the caller\'s own onSignError comes after the signature: it names the swap', mine.r instanceof OneShotError && mine.r.code === 'aborted' && mine.r.trackId === 't1' && /onSignError: my own bug/.test(mine.r.message), String(mine.r));
  const kinds = await Promise.all((['te6abc', 'ab'.repeat(32), { boc: 'x' }, { hash: 'y' }, undefined] as const).map(async (x) => { const d = door({}); await go(d, { sign: () => x as never }); const { trackId: _t, ...y } = d.calls[2]!.body!; return JSON.stringify(y); }));
  check('S13 whatever the wallet gives back: a BoC, a hash, an object, nothing', kinds.join('|') === '{"externalBoc":"te6abc"}|{"messageHash":"' + 'ab'.repeat(32) + '"}|{"externalBoc":"x"}|{"messageHash":"y"}|{}', kinds);
  const back = await go(door({ tracks: [[200, track('refunded', { returned: [{ asset: 'native', amount: '9' }] })]] }));
  check('S14 an end that is not success is a result, not an error', !(back.r instanceof Error) && !back.r.ok && back.r.status === 'refunded' && back.r.returned[0]!.amount === '9');
}
{
  const s = server((c, n) => (n === 1 ? refuse(500, 'internal') : 'externalBoc' in c.body! ? refuse(400, 'invalid_request', { field: 'externalBoc' }) : [200, track(n < 5 ? 'pending' : 'success')])), t = await new OneShot({ fetch: s.fetch }).wait('t9', { boc: 'te6', everyMs: 1 });
  check('W1 a server that fails on the wallet\'s answer: asked without it, then with it again; one that cannot read it: never with it again', t.status === 'success' && s.calls.map((c) => ('externalBoc' in c.body! ? 'boc' : 'bare')).join() === 'boc,bare,boc,bare,bare', s.calls.map((c) => c.body));
  const no = await thrown(() => new OneShot({ fetch: door({ tracks: [refuse(400, 'invalid_request', { field: 'trackId' })] }).fetch }).wait('nonsense', { everyMs: 1 })), un = await thrown(() => new OneShot({ fetch: door({ tracks: [refuse(401, 'unauthorized')] }).fetch }).wait('t', { everyMs: 1 }));
  check('W2 what waiting cannot mend is told: a track id that is none, a key that is none', no.code === 'invalid_request' && un.code === 'unauthorized');
  const ac = new AbortController(), w = thrown(() => new OneShot({ fetch: door({ tracks: [[200, track('pending')]] }).fetch }).wait('t7', { signal: ac.signal }));
  setTimeout(() => ac.abort(), 30);
  const x = await w;
  check('W3 stopped: at once, and the error carries the id to go on with', x.code === 'aborted' && x.details.trackId === 't7');
  const real = Date.now; let skip = 0; Date.now = () => real() + skip;
  const l = await thrown(() => new OneShot({ fetch: server((_c, n) => { if (n > 2) skip = 3_600_000; return refuse(500, 'internal'); }).fetch }).wait('t8', { everyMs: 1 }));
  Date.now = real;
  check('W4 a server that never comes back: given up long after the swap\'s own time, with the id', l.code === 'track_lost' && l.details.trackId === 't8', l);
}

{
  const kept: string[] = [], a = await go(door({}), { beforeSign: ({ build: b }) => { kept.push(b.trackId); } }), s = door({}), b = await go(s, { beforeSign: async () => { throw new Error('the disk is full'); } });
  check('S15 before the signature: the place to keep the id; what is thrown there stops the swap, nothing is signed', kept.join() === 't1' && !(a.r instanceof Error) && a.r.ok && b.r instanceof Error && b.r.message === 'the disk is full' && !b.signed.length && paths(s) === 'quote,build', [kept, b.signed.length, paths(s)]);
}

// ── N: whose no is a no ──
{
  const err = (name: string, message: string, o: object = {}): Error => Object.assign(new Error(message), { name }, o), no = [err('UserRejectsError', 'x'), err('Error', 'Reject request'), err('TonConnectUIError', 'Wallet declined the request'), err('Error', 'Canceled by the user'), { code: 300 }, 'user cancelled'],
    unsure = [err('CanceledError', 'canceled', { code: 'ERR_CANCELED' }), err('AbortError', 'The user aborted a request.'), err('AxiosError', 'Request canceled'), err('Error', 'inbound external message rejected by transaction: exitcode=33'), err('TypeError', 'Failed to fetch'), err('TimeoutError', 'user rejected? no: time out'), new Error('bridge closed'), null];
  check('N1 a wallet\'s no is one; the network\'s and a server\'s words are none', no.every(isRejection) && !unsure.some(isRejection), [no.map(isRejection), unsure.map(isRejection)]);
  const shown = await go(door({ quotes: [[200, quote()], [200, quote({ quoteId: null })]], builds: [refuse(409, 'quote_moved')] })), odd = await thrown(() => new OneShot({ fetch: server((c) => [200, { ...echo(c), amountIn: '1e3' }]).fetch }).quote({ from: GRAM, to: COIN, amount: '1000' }));
  check('N2 a new quote that nothing can be built from says so; an amount that is no whole number is no answer', shown.r instanceof OneShotError && shown.r.code === 'not_buildable' && odd.code === 'bad_response', [shown.r, odd]);
}

// ── O: Blum's coins are opened first; about one's own key ──
{
  const asked = V.unlocks[0]!, soon = { trackId: 'u1', transaction: { ...asked.request, validUntil: now + 100 } }, signed: unknown[] = [], ends = ['pending', 'success'], s = server((c) => (c.url.pathname.endsWith('/unlock') ? [200, c.body!.token === 'EQfree' ? { locked: false, transaction: null, trackId: null } : { locked: true, ...soon }] : [200, track(ends.shift() ?? 'success', { received: [] })])), shot = new OneShot({ fetch: s.fetch });
  const t = await shot.unlock({ token: asked.ask.master, wallet: asked.ask.wallet, sign: (x) => { signed.push(x); return { boc: 'te6signed' }; }, verify: false }), none = await shot.unlock({ token: 'EQfree', wallet: asked.ask.wallet, sign: () => { throw new Error('asked to sign'); } });
  check('O1 asked for, signed, followed; nothing locked: nothing is signed', t?.status === 'success' && signed.length === 1 && none === null && paths(s) === 'unlock,track,track,unlock' && s.calls[1]!.body!.trackId === 'u1' && s.calls[1]!.body!.externalBoc === 'te6signed' && JSON.stringify(s.calls[0]!.body) === JSON.stringify({ wallet: asked.ask.wallet, token: asked.ask.master }), [t, paths(s)]);
  const thief = await thrown(() => shot.unlock({ token: asked.ask.master, wallet: asked.ask.wallet, sign: (x) => { signed.push(x); }, verify: { account: async () => null, walletOf: async () => null, held: async () => 0n } }));
  check('O2 a word that the chain does not bear out is not signed', thief.code === 'unverified' && signed.length === 1, thief);
  const me = server(() => [200, { kind: 'free', limits: { quote: { limit: 5, windowSeconds: 2.5 } }, fee: { platformBps: 10, partnerBps: 0, partnerFeeTo: null }, used: { today: 3 } }]), m = await new OneShot({ fetch: me.fetch, apiKey: KEY }).me();
  check('O3 about one\'s own key', m.kind === 'free' && m.limits.quote.limit === 5 && m.used?.today === 3 && me.calls[0]!.url.pathname === '/v1/me' && me.calls[0]!.init.headers.authorization === `Bearer ${KEY}`);
}

// ── F: an answer has to fit its question ──
{
  const asked = { from: GRAM, to: COIN, amount: '1000', wallet: ME, slippageBps: 50 }, lie = async (o: Record<string, unknown>, p: Record<string, unknown> = {}): Promise<string> => { const e = await thrown(() => new OneShot({ fetch: server((c) => [200, { ...echo(c), ...o }]).fetch }).quote({ ...asked, ...p } as never)); return `${e.code}: ${e.message.split(': ')[1] ?? ''}`; };
  const other = '0:' + '77'.repeat(32), said = await Promise.all([lie({ to: { asset: other } }), lie({ side: 'sell' }), lie({ from: { asset: other } }), lie({ wallet: other }), lie({ wallet: null }), lie({ slippageBps: 300 }), lie({ amountIn: '100000' }), lie({ amountIn: '900' }), lie({ slippageBps: 300 }, { slippageBps: undefined })]);
  check('F1 a quote for another coin, side, wallet, slippage, for more or for less than was asked: never handed on', said.every((x) => x.startsWith('bad_response')) && said.map((x) => x.split(': ')[1]).join() === 'another coin,another coin,another coin,another wallet,another wallet,another slippage,more than the amount asked,another amount,another slippage', said);
  check('F2 less than asked is fine when it says why; the same coin in another spelling is the same', (await lie({ amountIn: '900', warnings: ['amount_clamped'] })).startsWith('nothing_thrown') && (await lie({}, { to: Address.parse(COIN).toString({ bounceable: false }) })).startsWith('nothing_thrown') && (await lie({}, { to: Address.parse(COIN).toRawString() })).startsWith('nothing_thrown'));
  // the way it would hurt: a server that answers for another trade and builds it honestly
  const trick = async (o: Partial<SwapParams>) => { const x = await go(door({}), o); return x.r instanceof OneShotError && x.r.code === 'bad_response' && !x.signed.length; };
  check('F3 swap(): another coin, a hundredth of the GRAM, a slippage of one basis point, another wallet: nothing is built, nothing signed', (await Promise.all([trick({ to: other }), trick({ amount: BigInt(one.ask.amountIn) / 100n }), trick({ slippageBps: 1 }), trick({ wallet: ME })])).every(Boolean));
  const b = async (o: Record<string, unknown>): Promise<boolean> => { const x = await go(door({ builds: [[200, build(one.request, o)]] })); return x.r instanceof OneShotError && x.r.code === 'bad_response' && !x.signed.length; };
  check('F4 a build for another wallet, side or amount, or one that promises less than its quote', (await Promise.all([b({ wallet: { address: ME } }), b({ side: 'sell' }), b({ amountIn: '1' }), b({ minAmountOut: '1' })])).every(Boolean));
  const id = await thrown(() => new OneShot({ fetch: door({ builds: [[200, build(one.request, { wallet: { address: ME } })]] }).fetch }).build('q1', { wallet: one.ask.wallet }));
  check('F5 a build asked for by the id alone: its wallet at least', id.code === 'bad_response');
}

// ── T: a coin by its ticker, GRAM by its names, one place in the queue ──
{
  const l = [{ address: '0:' + 'a1'.repeat(32), symbol: 'JURY', decimals: 9 }, { address: '0:' + 'a2'.repeat(32), symbol: 'USD₮', decimals: 6 }, { address: '0:' + 'a3'.repeat(32), symbol: 'jury', decimals: 9 }];
  const s = server((c) => (c.url.pathname === '/v1/tokens' ? [200, { tokens: l, nextCursor: null }] : c.url.pathname.endsWith(encodeURIComponent(ME)) ? refuse(404, 'not_found') : [200, { address: COIN, symbol: 'X' }])), shot = new OneShot({ fetch: s.fetch }), found = [(await shot.find('$Jury')).address, (await shot.find('usdt')).address, (await shot.find(COIN)).address, (await shot.find(' ton')).address];
  const no = await thrown(() => shot.find('JUR')), none = await thrown(() => shot.find(ME)), empty = await thrown(() => shot.find('  ')), signs = await Promise.all(['$', '$$', ' $$$ ', '$ $'].map((x) => thrown(() => shot.find(x))));
  check('T1 find: exactly this ticker, the deepest of them, in any case; or the coin at an address; «TON» is GRAM itself, never a token that calls itself so. A ticker that is only close is no hit: said, with the close ones', found.join() === [l[0]!.address, l[1]!.address, COIN, 'native'].join() && s.calls.length === 3 + 2 && s.calls[0]!.url.searchParams.get('search') === 'Jury' && no.code === 'unknown_token' && no.message === 'there is no token JUR; close ones: JURY, USD₮, jury' && (no.details.close as string[]).length === 3 && none.code === 'unknown_token' && empty.code === 'invalid_request' && signs.every((x) => x.code === 'invalid_request' && x.details.field === 'text') && explain(no, 'ru')[0] === 'Токена JUR нет. Похожие: JURY, USD₮, jury.', [found, no.message, none.code]);
  const g = server((c) => [200, c.url.pathname === '/v1/quote' ? echo(c) : c.url.pathname.includes('balances') ? { native: '5', [COIN]: '7' } : {}]), gs = new OneShot({ fetch: g.fetch }); await gs.quote({ from: 'Gram', to: COIN, amount: '1' }); await gs.venues({ from: COIN, to: ' ton ', amount: '1' }); const b = await gs.balances(ME, ['GRAM', COIN]);
  check('T2 GRAM and TON in letters are the network\'s own coin wherever a coin is asked for', g.calls[0]!.url.searchParams.get('from') === 'native' && g.calls[1]!.url.searchParams.get('to') === 'native' && g.calls[2]!.url.searchParams.get('assets') === `native,${COIN}` && b.GRAM === '5' && b[COIN] === '7' && Object.keys(b).length === 2 && (await gs.decimals('TON')) === 9);
  let left = 1; const q = server((c) => [200, c.url.pathname === '/v1/quote' ? echo(c) : {}, { 'RateLimit-Limit': '5', 'RateLimit-Remaining': String(Math.max(0, left--)), 'RateLimit-Reset': '1' }]), qs = new OneShot({ fetch: q.fetch }), t0 = Date.now(), at: number[] = [];
  for (let i = 0; i < 4; i++) { await qs.quote({ from: GRAM, to: COIN, amount: '1' }); at.push(Date.now() - t0); }
  check('T3 nothing left of the allowance: the next request waits for one place, not for a refusal; another kind does not', at[1]! < 180 && at[2]! >= 180 && at[3]! >= 380 && at[3]! < 1500 && qs.limits.quote!.remaining === 0 && qs.limits.quote!.at > t0, at);
}

// ── Q: a wallet that says nothing ──
{
  const was = { ...timing }; Object.assign(timing, { silentMs: 15, besideMs: 5 }); const never = (): Promise<never> => new Promise(() => undefined), go1 = (tracks: Answer[], o: Partial<SwapParams> = {}) => { const s = door({ tracks }), seen: string[] = []; return go(s, { sign: never, onStatus: (t) => seen.push(`${t.status}${t.txHash ? '+' : ''}`), ...o }).then((x) => ({ ...x, s, seen })); };
  const pending = track('pending'), there = track('pending', { txHash: 'bb' });
  const a = await go1([[200, pending], [200, pending], [200, there], [200, track('success')]]), b = await go1([[200, pending], [200, track('expired')]]), c = await go1([refuse(503, 'unavailable'), [200, track('success')]]);
  check('Q1 a wallet that never answers: the chain is asked beside it; found there → the end; its time over → «expired»; every change is heard once', !(a.r instanceof Error) && a.r.ok && a.seen.join() === 'pending+,success+' && !(b.r instanceof Error) && b.r.status === 'expired' && b.seen.join() === 'expired+' && !(c.r instanceof Error) && c.r.ok && a.s.calls.slice(2).every((x) => !x.body!.externalBoc), [a.seen, b.seen]);
  const ac = new AbortController(); setTimeout(() => ac.abort(), 25); const d = await go1([[200, pending]], { signal: ac.signal }), n = d.s.calls.length; await new Promise((r) => setTimeout(r, 40));
  check('Q2 stopped by the caller while the wallet says nothing: at once, with the id, and nothing is asked any more', d.r instanceof OneShotError && d.r.code === 'aborted' && d.r.trackId === 't1' && d.s.calls.length === n);
  // (the wallet answers once the chain has been asked twice beside it, and the chain knows of the swap only from that answer on: whichever of the two is quicker on the day, the story is the same)
  { let twice!: () => void; const askedTwice = new Promise<void>((r) => { twice = r; }), n = { beside: 0 }, s = server((c) => { const k = c.url.pathname.split('/').pop(); if (k === 'quote') return [200, quote()]; if (k === 'build') return [200, build()]; if (c.body!.externalBoc === 'te6late') return [200, track('success')]; if (++n.beside === 2) twice(); return [200, pending]; });
    const slow = await go(s, { sign: async () => { await askedTwice; return { boc: 'te6late' }; } }), last = s.calls.at(-1)!.body!;
    check('Q3 a slow one: from its answer on the way is the usual one, with what it signed', !(slow.r instanceof Error) && slow.r.ok && last.externalBoc === 'te6late' && s.calls.slice(2, -1).every((x) => !x.body!.externalBoc) && n.beside >= 2, [String(slow.r), n]); }
  const key = await go1([refuse(403, 'forbidden', { reason: 'scope' })], { sign: async () => ({ boc: 'te6' }) }), mine = await go1([[200, pending]], { sign: async () => ({ boc: 'te6' }), onStatus: () => { throw new Error('my bug'); } });
  check('Q4 after the signature every error names the swap: a key that may not ask, an error of the caller\'s own onStatus; `explain` says to look in the wallet', [key, mine].every((x) => x.r instanceof OneShotError && x.r.trackId === 't1' && /Look in the wallet/.test(explain(x.r)[0]!)) && (key.r as OneShotError).code === 'forbidden' && (mine.r as OneShotError).code === 'aborted' && /my bug/.test((mine.r as Error).message), [key.r, mine.r].map(String));
  Object.assign(timing, was);
  const no = await go(door({}), { sign: () => { throw new OneShotError({ code: 'rejected', message: 'no' }); } });
  check('Q5 a «no» of the caller\'s own making is one: nothing is asked, no id', no.r instanceof OneShotError && no.r.code === 'rejected' && no.r.trackId === null && explain(no.r, 'ru')[0] === 'Отменено в кошельке. Ничего не отправлено.');
}
{
  const s = door({ builds: [refuse(503, 'unavailable', { reason: 'build-check' }), [200, build()]] }), a = await go(s);
  check('B1 the service\'s own last check did not pass: the same build is not asked again, a new quote is', !(a.r instanceof Error) && paths(s) === 'quote,build,quote,build,track', paths(s));
  const gram = { asset: 'native', symbol: 'GRAM', decimals: 9, amount: '20000000000', exact: true }, x = { asset: one.ask.master, symbol: 'X', decimals: 9, amount: '7', exact: true }, fees = { platformFeeNano: '20000000', partnerFeeNano: '100000000', how: 'separate-message' };
  const sale = await go(door({ quotes: [[200, quote({ side: 'sell', from: { asset: one.ask.master, symbol: 'X', decimals: 9 }, to: { asset: 'native', symbol: 'GRAM', decimals: 9 }, fees })]], builds: [[200, build(one.request, { side: 'sell' })]], tracks: [[200, track('success', { received: [gram] })]] }), { from: one.ask.master, to: GRAM }), buy = await go(door({ quotes: [[200, quote({ fees })]], tracks: [[200, track('success', { received: [x] })]] }));
  check('B2 what the wallet has more of: on a sale less both fees, on a purchase what came', !(sale.r instanceof Error) && sale.r.net[0]!.amount === '19880000000' && sale.r.received[0]!.amount === '20000000000' && !(buy.r instanceof Error) && buy.r.net[0]!.amount === '7' && explain(sale.r, 'ru')[0]!.replace(/\u00a0/g, ' ') === 'Готово: 19.88 GRAM. Комиссии уже вычтены, расходы сети нет.' && explain(sale.r.track)[0]!.replace(/\u00a0/g, ' ') === 'Done: 20 GRAM. Neither the fees nor the network\'s cost is taken off.' && explain(buy.r)[0] === 'Done: 0.000000007\u00a0X.', [sale.r, buy.r].map((r) => (r instanceof Error ? r.message : r.net)));
}

// ── L: the stream ──
class Fake implements SocketLike {
  static all: Fake[] = []; readyState = 1; sent: Record<string, unknown>[] = []; closed = false; private f: Record<string, ((e: { data?: unknown }) => void)[]> = {};
  constructor(readonly url: string, readonly o: { headers: Record<string, string> }) { Fake.all.push(this); setTimeout(() => this.fire('open'), 1); }
  addEventListener(t: string, f: (e: { data?: unknown }) => void): void { (this.f[t] ??= []).push(f); }
  fire(t: string, data?: unknown): void { this.f[t]?.forEach((f) => f({ data: data === undefined ? undefined : JSON.stringify(data) })); }
  raw(data: string): void { this.f.message?.forEach((f) => f({ data })); }
  send(d: string): void { this.sent.push(JSON.parse(d)); }
  close(): void { if (!this.closed) { this.closed = true; this.fire('close'); } }
}
/** no socket here */
const Deaf = class { constructor() { throw new Error('no socket here'); } } as never;
const later = (ms: number): Promise<void> => new Promise((r) => setTimeout(r, ms));
{
  const s = server((c) => [200, quote({ quoteId: 'http', amountOut: '5', amountIn: c.url.searchParams.get('amount') })]), got: LiveQuote[] = [], errs: string[] = [], w = watch(new OneShot({ apiKey: KEY, fetch: s.fetch }), P, { onQuote: (q) => got.push(q), onError: (e, ms) => errs.push(`${e.code} ${ms}`), WebSocket: Fake });
  await later(10);
  const a = Fake.all[0]!;
  a.fire('message', { type: 'quote', id: 0, n: 1, quote: quote({ quoteId: 'ws1' }), venues: { v: 1 }, book: null }); w.update({ amount: '77' });
  a.fire('message', { type: 'quote', id: 1, n: 1, quote: quote({ quoteId: 'lie' }) });
  a.fire('message', { type: 'quote', id: 0, n: 2, quote: quote({ quoteId: 'old' }) }); a.fire('message', { type: 'error', id: 1, error: { code: 'no_market', message: 'x' }, retryAfterMs: null }); a.fire('message', { type: 'quote', id: 1, n: 1, quote: quote({ quoteId: 'ws2', amountIn: '77' }) });
  check('L1 the stream: opened with the key in its header, the trade told, an answer to the old one dropped, one for another amount told as an error, an error told', w.live && a.url === 'wss://api.pepegun.app/v1/stream' && a.o.headers.authorization === `Bearer ${KEY}` && a.sent.length === 2 && a.sent[1]!.amount === '77' && a.sent[1]!.id === 1 && got.map((x) => x.quote.quoteId).join() === 'ws1,ws2' && errs.join() === 'bad_response null,no_market null', { sent: a.sent, got: got.length, errs });
  a.close(); await later(10);
  check('L2 the socket is lost: the quotes go on by plain requests', !w.live && got.at(-1)!.quote.quoteId === 'http' && s.calls.length === 1);
  await later(2_200);
  const b = Fake.all[1];
  check('L3 … and a new socket takes over, with the last trade', !!b && w.live && b.sent[0]!.amount === '77');
  w.close(); const n = got.length; b?.fire('message', { type: 'quote', id: 1, n: 9, quote: quote() });
  check('L4 closed: nothing more is told', got.length === n && !!b?.closed);
  const p = watch(new OneShot({ fetch: server((_c, k) => [200, quote({ quoteId: `p${k}`, amountOut: `${1000 + k}` })]).fetch }), P, { WebSocket: Deaf, everyMs: 5 }), ids: string[] = [];
  for await (const q of p) { ids.push(q.quote.quoteId!); if (ids.length === 3) break; }
  check('L5 no socket at all: the same quotes from plain requests, `for await` ends with the loop', ids.join() === 'p1,p2,p3' && !p.live, ids);
}
{ // the service says nothing; and its last word on a trade is no silence
  Fake.all.length = 0;
  const s = server((c) => [200, quote({ quoteId: 'http', amountOut: '5', amountIn: c.url.searchParams.get('amount') })]), got: string[] = [], w = watch(new OneShot({ fetch: s.fetch }), P, { onQuote: (q) => got.push(q.quote.quoteId!), WebSocket: Fake, silenceMs: 60 });
  await later(10); Fake.all[0]!.fire('message', { type: 'quote', id: 0, n: 1, quote: quote({ quoteId: 'ws1' }) }); await later(40); Fake.all[0]!.fire('message', { type: 'still', id: 0, n: 1, blockTime: 5 }); await later(40); const held = w.live; await later(120);
  check('L6 «still» keeps the socket, silence ends it: the quotes go on by plain requests', held && !w.live && got.join() === 'ws1,http' && Fake.all[0]!.closed, [held, got]);
  w.close(); Fake.all.length = 0;
  const z = server((c, k) => (k === 1 ? refuse(422, 'no_market') : [200, quote({ quoteId: 'after', amountIn: c.url.searchParams.get('amount') })])), errs: string[] = [], v = watch(new OneShot({ fetch: z.fetch }), P, { onError: (e, ms) => errs.push(`${e.code} ${ms}`), onQuote: (q) => errs.push(q.quote.quoteId!), WebSocket: Fake, silenceMs: 40 });
  await later(10); Fake.all[0]!.fire('message', { type: 'error', id: 0, error: { code: 'no_market', message: 'x' }, retryAfterMs: null }); await later(150);
  const rests = v.live && z.calls.length === 0 && errs.join() === 'no_market null'; v.update({ amount: '77' });
  check('L7 a last word on a trade: no silence, nothing asked again before another trade', rests && Fake.all[0]!.sent.length === 2, [errs, z.calls.length]);
  v.close();
  const plain = watch(new OneShot({ fetch: z.fetch }), P, { onError: (e, ms) => errs.push(`${e.code} ${ms}`), onQuote: (q) => errs.push(q.quote.quoteId!), WebSocket: Deaf, everyMs: 5 });
  await later(60); const once = z.calls.length === 1; plain.update({ amount: '77' }); await later(20); plain.close();
  { const y = server((c, k) => [200, quote({ quoteId: `s${k}`, amountIn: c.url.searchParams.get('amount'), expiresAt: Math.floor(Date.now() / 1000) + (k < 4 ? 30 : 5), ...(k === 3 ? { amountOut: '9' } : {}) })]), ns: string[] = [], still: number[] = [], k9 = watch(new OneShot({ fetch: y.fetch }), P, { onQuote: (q) => ns.push(`${q.quote.quoteId}#${q.n}`), onStill: () => still.push(1), WebSocket: Deaf, everyMs: 4 }); await later(70); k9.close();
    check('L9 without a socket the same price is no news: only another number, or a quote that is about to end; counted by the library', ns.slice(0, 5).join() === 's1#1,s3#2,s4#3,s5#4,s6#5' && still.length === 1, [ns.slice(0, 6), still.length]); }
  check('L8 … the same without a socket', once && errs.slice(0, 3).join() === 'no_market null,no_market null,after', [once, errs]);
}

// ── K: a wallet whose key is ours ──
{
  const key = keyPairFromSeed(Buffer.alloc(32, 7)), sent: Buffer[] = [], v4 = WalletContractV4.create({ workchain: 0, publicKey: key.publicKey }), v5 = WalletContractV5R1.create({ workchain: 0, publicKey: key.publicKey });
  let seqno = 5; const client = { sendFile: async (b: Buffer) => { sent.push(b); setTimeout(() => { seqno++; }, 200); }, isContractDeployed: async () => true, runMethod: async () => ({ stack: { readNumber: () => seqno } }) };
  const a = keyWallet({ contract: v4 as never, secretKey: key.secretKey, client }), b = keyWallet({ contract: v5 as never, secretKey: key.secretKey, client });
  const t = { ...one.request, from: v4.address.toRawString(), validUntil: now + 100 }, [x, y] = await Promise.all([a.sign(t), a.sign(t)]);
  const m = loadMessage(Cell.fromBase64(x.boc!).beginParse()), s = (boc: string): number => { const c = loadMessage(Cell.fromBase64(boc).beginParse()).body.beginParse(); c.skip(512 + 32 + 32); return c.loadUint(32); };
  check('K1 v4: one external to the wallet with every message in it; two at once take two numbers', m.info.type === 'external-in' && m.info.dest.equals(v4.address) && m.body.refs.length === one.request.messages.length && sent.length === 2 && s(x.boc!) === 5 && s(y.boc!) === 6, [s(x.boc!), s(y.boc!)]);
  check('K2 how many messages: four for v4, 255 for W5; the address without a bounce', a.maxMessages === 4 && b.maxMessages === 255 && a.wallet === v4.address.toString({ bounceable: false }));
  const ms = messagesOf(one.request);
  check('K3 the messages: the bounce of each address, the amount, the body to the last bit', ms.every((z, i) => { const f = Address.parseFriendly(one.request.messages[i]!.address); return z.info.type === 'internal' && z.info.dest.equals(f.address) && z.info.bounce === f.isBounceable && z.info.value.coins.toString() === one.request.messages[i]!.amount && z.body.equals(Cell.fromBase64(one.request.messages[i]!.payload!)); }));
}
{
  const key = keyPairFromSeed(Buffer.alloc(32, 9)), v5 = WalletContractV5R1.create({ workchain: 0, publicKey: key.publicKey }), many = V.cases.find((c) => c.request.messages.length > 2)!.request, t = { ...many, from: v5.address.toString(), validUntil: now + 100 };
  let fails = 0, dead = false; const sent: string[] = [], client = { sendFile: async (b: Buffer) => { sent.push(b.toString('base64')); if (fails-- > 0) throw new Error('inbound external message rejected by transaction: exitcode=33'); }, isContractDeployed: async () => { if (dead) throw new Error('Request failed with status code 500'); return true; }, runMethod: async () => ({ stack: { readNumber: () => 5 + sent.length } }) };
  const mine = keyWallet({ contract: v5 as never, secretKey: key.secretKey, client }), out = (boc: string): Cell[] => { const l: Cell[] = []; for (let c = loadMessage(Cell.fromBase64(boc).beginParse()).body.refs[0]!; c.refs.length; c = c.refs[0]!) l.unshift(c.refs[1]!); return l; };
  const x = await mine.sign(t), want = messagesOf(t).map((m) => beginCell().store(storeMessageRelaxed(m)).endCell());
  check('K4 W5: the messages leave in the order of the transaction, whichever way @ton/ton lays the list', want.length > 2 && out(x.boc!).length === want.length && out(x.boc!).every((c, i) => c.equals(want[i]!)));
  fails = 1; const again = await mine.sign(t);
  check('K5 a server that fails: the same bytes again', sent.length === 3 && sent[1] === sent[2] && again.boc === sent[2]);
  const params = { from: GRAM, to: one.ask.master, amount: one.ask.amountIn, slippageBps: one.ask.slippageBps, verify: false as const, wallet: one.ask.wallet }, soon = { ...one.request, from: undefined, validUntil: now + 100 };
  fails = 9; const s1 = door({ builds: [[200, build(soon)]] }), told: unknown[] = [], r = await new OneShot({ fetch: s1.fetch }).swap({ ...params, sign: mine.sign, onSignError: (e) => told.push(e) });
  check('K6 «rejected» in a server\'s words is not the wallet\'s no: the chain is asked with what was signed, and there it is', s1.calls.find((c) => c.url.pathname.endsWith('/track'))!.body!.externalBoc === sent.at(-1) && r.ok && told.length === 1 && (told[0] as OneShotError).code === 'send_failed' && /exitcode=33/.test((told[0] as OneShotError).message));
  dead = true; const s2 = door({ builds: [[200, build(soon)]] }), e = await thrown(() => new OneShot({ fetch: s2.fetch }).swap({ ...params, sign: mine.sign }));
  check('K7 the wallet cannot be read: told at once, nothing was signed and the chain is not asked', e.code === 'network_error' && !s2.calls.some((c) => c.url.pathname.endsWith('/track')), e);
  const v4 = keyWallet({ contract: WalletContractV4.create({ workchain: 0, publicKey: key.publicKey }) as never, secretKey: key.secretKey, client }), f = await thrown(() => v4.sign({ ...t, from: undefined, messages: [...t.messages, ...t.messages] }));
  check('K8 more messages than the wallet signs at once', f.code === 'wallet_message_limit');
  dead = false; const n0 = sent.length, strange = await thrown(() => mine.sign({ ...t, from: ME })), old = await thrown(() => mine.sign({ ...t, validUntil: now - 1 }));
  check('K9 another wallet\'s transaction, one whose time is over: nothing signed, nothing sent', strange.code === 'invalid_request' && old.code === 'quote_expired' && sent.length === n0, [strange.code, old.code]);
  const none = await Promise.all([{ address: 'x', amount: '1' }, { ...t.messages[0]!, amount: '-1' }, { ...t.messages[0]!, payload: 'no bag' }].map((m) => thrown(() => mine.sign({ ...t, from: undefined, messages: [m] }))));
  check('K13 messages that are none: said to be that, nothing signed, and the next one does not wait for them', none.every((e) => e.code === 'invalid_request' && /not a transaction that can be signed/.test(e.message)) && sent.length === n0, none.map(String));
}
{ // the 24 words: whatever stands between them does not matter, a word too few or a mistyped one is refused, and the address is the one the other two libraries make of them
  const W = JSON.parse(readFileSync(new URL('../../vectors/wallets.json', import.meta.url), 'utf8')) as { words: string; refused: { name: string; words: string; why: string }[]; taken: string[]; signed: { version: 'v5r1' | 'v4r2'; address: string }[] }, at = (v: string): string => Address.parse(W.signed.find((x) => x.version === v)!.address).toString({ bounceable: false }), words = W.words.split(' ');
  const said = await Promise.all([keyWallet({ words: W.words }), keyWallet({ words: `  ${words.join('  ').toUpperCase()}\n` }), keyWallet({ words }), keyWallet({ words: W.words, version: 'v4r2' })]);
  check('K10 a wallet of 24 words: the same one from a text with double spaces, from large letters and from a list; W5 and v4', said.slice(0, 3).every((x) => x.wallet === at('v5r1') && x.maxMessages === 255) && said[3]!.wallet === at('v4r2') && said[3]!.maxMessages === 4 && said[0]!.wallet.startsWith('UQ'), said.map((x) => x.wallet));
  const no = await Promise.all(['', undefined as never, 5 as never, [null, 5] as never].map((w) => thrown(() => keyWallet({ words: w })))), other = await thrown(() => keyWallet({ words: W.words, version: 'v3' as never })), odd = await thrown(() => keyWallet({ words: W.words, tonCenterKey: 'x' } as never));
  const wrong = await Promise.all(W.refused.flatMap((x) => [x.words, x.words.split(' ')].map(async (w) => { const e = await thrown(() => keyWallet({ words: w })); return e.code === 'invalid_request' && e.details.field === 'words' && e.message === x.why && !JSON.stringify(e).includes('miss') ? '' : `${x.name}: ${String(e)}`; }))), right = await Promise.all(W.taken.map(async (w) => (await keyWallet({ words: w })).wallet));
  check(`K12 the phrases of sdk/vectors: ${W.refused.length} are refused, in the same words as in Python and Go: the number of the word that is none, never the word (four of them would have opened another wallet); ${W.taken.length} ways to write the right one`, wrong.every((x) => !x) && W.refused.length >= 19 && right.every((x) => x === at('v5r1')), wrong.filter(Boolean));
  check('K11 nothing at all, or something else than words: refused; a version, an option nobody knows', no.every((e) => e.code === 'invalid_request' && e.details.field === 'words' && /24 words/.test(e.message)) && other.details.field === 'version' && odd.details.field === 'tonCenterKey', [...no, other, odd].map(String));
}

// ── A: what is asked for is looked through before anything goes out ──
{
  const s = door({}), shot = new OneShot({ fetch: s.fetch }), T = { from: GRAM, to: COIN, amount: '1000' }, sign = (): undefined => undefined, word = async (f: () => unknown): Promise<string> => { const e = await thrown(f); return `${e.code}:${String(e.details.field)}`; };
  const odd = [await word(() => new OneShot({ apikey: 'x' } as never)), await word(() => shot.quote({ ...T, slippage: 1 } as never)), await word(() => shot.venues({ ...T, wallet: ME } as never)), await word(() => shot.build('q', { wallet: ME, acept: [] } as never)), await word(() => shot.swap({ ...P, sign, minOut: '5' } as never)), await word(() => shot.swap({ ...P, sign, maxImpact: 1 } as never)), await word(() => shot.unlock({ token: COIN, wallet: ME, sign, onstatus: sign } as never)), await word(() => watch(shot, { ...T, slipageBps: 5 } as never)), await word(() => watch(shot, T, { websocket: 1 } as never))];
  check('A1 a name nobody knows is told, never passed over: a misspelt guard is no guard', odd.join() === ['apikey', 'slippage', 'wallet', 'acept', 'minOut', 'maxImpact', 'onstatus', 'slipageBps', 'websocket'].map((x) => `invalid_request:${x}`).join() && s.calls.length === 0 && /minAmountOut/.test((await thrown(() => shot.swap({ ...P, sign, minOut: '5' } as never))).message), odd);
  const bad = ['', 'x', COIN.slice(0, -1) + 'F', undefined, null, 'kQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCLlO'], said: OneShotError[] = [];
  for (const wallet of bad as string[]) said.push(await thrown(() => shot.swap({ ...P, wallet, sign })), await thrown(() => shot.unlock({ token: COIN, wallet, sign })), await thrown(() => shot.balances(wallet, [GRAM])), await thrown(() => shot.unlockTransaction(wallet, COIN)), ...(wallet === undefined ? [] : [await thrown(() => shot.quote({ ...T, wallet })), await thrown(() => watch(shot, { ...T, wallet }))]), ...(wallet == null ? [] : [await thrown(() => shot.build('q', { wallet }))]));
  check('A2 a wallet that is empty, or no address of the main network: refused at once by its name, before anything is asked, and never as a fault of the coin; the address is not repeated', said.length > 30 && said.every((e) => e.code === 'invalid_request' && e.details.field === 'wallet' && !e.message.includes('SCALF')) && s.calls.length === 0, [said.length, said.find((e) => e.details.field !== 'wallet')]);
  const rest = await Promise.all([word(() => shot.swap({ ...P } as never)), word(() => shot.swap({ ...P, sign, minAmountOut: '1.5' })), word(() => shot.quote({ ...T, amount: '0' })), word(() => shot.unlock({ token: COIN, wallet: ME } as never))]);
  check('A3 nobody signs, a least amount that is none, a zero: the same', rest.join() === 'invalid_request:sign,invalid_request:minAmountOut,invalid_request:amount,invalid_request:sign' && s.calls.length === 0, rest);
}

// ── G: many at once wait for each other ──
{ // the line by itself, on a clock of our own
  const room = new Room(), l = new Line(room), me = Array.from({ length: 10 }, () => l.join()), gone = me.slice(0, 5).map((m) => l.go(m, 0)!);
  // five were counted, their answers come back in another order; five were refused
  l.back(gone[4]!); l.hear(gone[4]!, { limit: 5, remaining: 0, reset: 3 }, 100); l.back(gone[0]!); l.hear(gone[0]!, { limit: 5, remaining: 4, reset: 1 }, 110);
  const known = l.go(me[5]!, 200) === null && l.due(me[5]!, 200) === 500 && l.due(me[7]!, 200) === 1_700 && l.go(me[6]!, 800) === null; // (3 s for five places: one every 600 ms; an older word that four are left says nothing new)
  const sixth = l.go(me[5]!, 700)!; l.back(sixth); l.refused(750, 1_000); l.rejoin(me[5]!);
  const waits = l.due(me[5]!, 750) === 1_000 && l.go(me[6]!, 5_000) === null && l.go(me[5]!, 1_749) === null && l.go(me[5]!, 1_750) !== null;
  check('G1 a line: nothing left → one place after another; refused → the whole line stands still, and the one that was refused goes first; an older answer does not undo a newer one', known && waits, [known, waits]);
  const r2 = new Room(), a = new Line(r2), b = new Line(r2), x = [a.join(), a.join(), a.join()], y = b.join(), go3 = [a.go(x[0]!, 0)!, a.go(x[1]!, 0)!, a.go(x[2]!, 0)!];
  a.back(go3[2]!); r2.busy(0); a.back(go3[1]!); r2.busy(0); const one1 = b.go(y, 10) === null; a.back(go3[0]!); const free = b.go(y, 20) !== null; a.rejoin(x[1]!); const held = a.go(x[1]!, 30) === null, later1 = a.go(x[1]!, 60_001) !== null;
  check('G2 «too much at once»: no more on their way than the service took, quotes and builds together; forgotten after a minute', one1 && free && held && later1, [one1, free, held, later1]);
}
/** the service's own rule (its rateLimit.ts), with a free key's numbers: so many a second, so many in a row, one quote or build worked on at a time, and that takes a moment */
function freeKey(planMs: number) {
  const rates: Record<string, [rps: number, burst: number]> = { quote: [2, 5], build: [1, 2], track: [1, 4] }, buckets = new Map<string, { left: number; at: number }>(), busy = { plans: 0, small: 0 }, refused: Record<string, number> = {}, calls: Call[] = [];
  const fetch = async (url: string, init: FetchInit): Promise<FetchAnswer> => {
    const c: Call = { url: new URL(url), init, body: init.body ? JSON.parse(init.body) : null }, k = c.url.pathname.split('/').pop()!, [rps, burst] = rates[k]!, now = performance.now(), b = buckets.get(k) ?? { left: burst, at: now }, room = k === 'track' ? 'small' : 'plans';
    calls.push(c); buckets.set(k, b); b.left = Math.min(burst, b.left + ((now - b.at) / 1000) * rps); b.at = now;
    const say = (status: number, body: unknown, more: Record<string, string> = {}): FetchAnswer => { const h: Record<string, string> = { 'ratelimit-limit': String(burst), 'ratelimit-remaining': String(Math.floor(b.left)), 'ratelimit-reset': String(Math.ceil((burst - b.left) / rps)), ...more }; return { status, headers: { get: (n) => h[n] ?? null }, text: async () => JSON.stringify(body) }; };
    const no = (status: number, code: string, details?: object): FetchAnswer => { refused[`${k} ${status}`] = (refused[`${k} ${status}`] ?? 0) + 1; return say(status, { error: { code, message: code, details } }, { 'retry-after': '1' }); };
    if (b.left < 1) return no(429, 'rate_limited');
    b.left--; if (busy[room] >= 1) return no(503, 'unavailable', { reason: 'busy' });
    const head = say(200, null); busy[room]++; await later(room === 'plans' ? planMs : 5); busy[room]--;
    const body = k === 'quote' ? { ...echo(c), quoteId: `q${c.url.searchParams.get('amount')}`, fees: { platformFeeNano: '1', partnerFeeNano: '0' } } : k === 'build' ? { ...build(one.request, { trackId: `t-${c.body!.quoteId}`, wallet: { address: ME }, amountIn: String(c.body!.quoteId).slice(1), minAmountOut: '1' }) } : track('success');
    return { ...head, text: async () => JSON.stringify(body) };
  };
  return { fetch, refused, calls };
}
{
  const a = freeKey(120), b = freeKey(120), t0 = Date.now(), prices = new OneShot({ fetch: a.fetch }), swaps = new OneShot({ fetch: b.fetch });
  const [p10, s10] = await Promise.all([
    Promise.all(Array.from({ length: 10 }, (_x, i) => prices.quote({ from: GRAM, to: COIN, amount: String(1000 + i) }).then((q) => q.amountIn, (e: OneShotError) => e.code))).then((l) => ({ l, ms: Date.now() - t0 })),
    Promise.all(Array.from({ length: 10 }, (_x, i) => swaps.swap({ from: GRAM, to: COIN, amount: String(2000 + i), wallet: ME, verify: false, sign: () => 'te6signed' }).then((r) => r.status, (e: OneShotError) => e.code))).then((l) => ({ l, ms: Date.now() - t0 })),
  ]);
  check('G3 a free key (2 prices a second, 5 in a row, one worked on at a time): ten prices at once all come, none of them told to try again', p10.l.join() === Array.from({ length: 10 }, (_x, i) => 1000 + i).join() && p10.ms < 20_000, [p10, a.refused]);
  check('G4 … and ten swaps at once (1 build a second, 2 in a row) all end', s10.l.every((x) => x === 'success') && s10.ms < 45_000, [s10, b.refused]);
  check('G5 the line learns: after the first burst hardly anything is refused any more', (a.refused['quote 429'] ?? 0) + (a.refused['quote 503'] ?? 0) <= 12 && a.calls.length <= 24, [a.refused, b.refused, a.calls.length]);
  console.log(`      ten prices in ${(p10.ms / 1000).toFixed(1)} s, refused on the way ${JSON.stringify(a.refused)}; ten swaps in ${(s10.ms / 1000).toFixed(1)} s, ${JSON.stringify(b.refused)}`);
}
{
  const s = server(() => refuse(429, 'rate_limited', undefined, { 'Retry-After': '40', 'RateLimit-Limit': '5', 'RateLimit-Remaining': '0', 'RateLimit-Reset': '3' })), t0 = Date.now(), shot = new OneShot({ fetch: s.fetch }), x = await thrown(() => shot.tokens()), y = await thrown(() => shot.latestSwaps());
  check('G6 a turn that would come after its patience is not waited for: the refusal at once; whoever comes after it hears how long', x.code === 'rate_limited' && x.status === 429 && x.retryAfter === 40 && y.code === 'rate_limited' && y.status === 0 && y.retryAfter! >= 39 && y.retryable && s.calls.length === 1 && Date.now() - t0 < 1_000, [x, y].map(String));
  const none = server((_c, n) => (n === 1 ? refuse(429, 'rate_limited', undefined, { 'Retry-After': '1' }) : [200, {}])), z = await thrown(() => new OneShot({ fetch: none.fetch, patienceMs: 0 }).tokens()), half = server(() => refuse(503, 'unavailable', { reason: 'busy' }, { 'Retry-After': '1' })), t1 = Date.now(), w = await thrown(() => new OneShot({ fetch: half.fetch, patienceMs: 1_500, retries: 0 }).tokens());
  check('G7 patience is an option: 0 waits for nothing; used up, the refusal is told as it was', z.code === 'rate_limited' && none.calls.length === 1 && w.code === 'unavailable' && w.reason === 'busy' && half.calls.length === 2 && Date.now() - t1 < 1_450, [String(z), String(w), half.calls.length]);
  const ac = new AbortController(), q = server(() => refuse(429, 'rate_limited', undefined, { 'Retry-After': '9' })), qs = new OneShot({ fetch: q.fetch }), many = [1, 2, 3].map(() => thrown(() => qs.tokens({}, { signal: ac.signal }))); setTimeout(() => ac.abort(), 30); const gone = await Promise.all(many);
  check('G8 stopped while it stands in line: at once', gone.every((e) => e.code === 'aborted'), gone.map(String));
}

// ── L: a watch that cannot be killed without a word ──
{
  Fake.all.length = 0;
  const s = server((c) => [200, quote({ quoteId: 'http', amountIn: c.url.searchParams.get('amount') })]), shot = new OneShot({ fetch: s.fetch }), zero = await Promise.all([parseGram('0'), '1.5', 5 as never].map((amount) => thrown(() => watch(shot, { ...P, amount }, { WebSocket: Fake }))));
  check('L10 a typed «0» is thrown at whoever says it, before a socket is opened', zero.every((e) => e.code === 'invalid_request' && e.details.field === 'amount') && Fake.all.length === 0, zero.map(String));
  const got: string[] = [], w = watch(shot, P, { onQuote: (q) => got.push(q.quote.quoteId!), WebSocket: Fake }); await later(10); const a = Fake.all[0]!;
  a.fire('message', { type: 'quote', id: 0, n: 1, quote: quote({ quoteId: 'ws1' }) });
  const said = [await thrown(() => w.update({ amount: parseGram('0') })), await thrown(() => w.update({ wallet: '' })), await thrown(() => w.update({ amuont: '5' } as never))], still = a.sent.length;
  a.fire('message', { type: 'quote', id: 0, n: 2, quote: quote({ quoteId: 'ws2', amountOut: '7' }) }); w.update({ amount: '77' }); a.fire('message', { type: 'quote', id: 1, n: 1, quote: quote({ quoteId: 'ws3', amountIn: '77' }) });
  check('L11 … and so is one in update(): nothing is changed, the watch goes on with the last good trade', said.map((e) => e.details.field).join() === 'amount,wallet,amuont' && still === 1 && got.join() === 'ws1,ws2,ws3' && a.sent[1]!.amount === '77', [said.map(String), got]);
  w.close(); const late = await thrown(() => w.update({ amount: '5' })), it = w[Symbol.asyncIterator](), end = await it.next();
  check('L12 closed: `live` is false, update() says that it is closed, a reader is let go', w.live === false && late.code === 'closed' && late.name === 'OneShotError' && end.done === true && explain(late, 'ru')[0] === 'Эта живая цена уже выключена.', [w.live, String(late), end]);
  await w.closed;
  const both = watch(shot, P, { WebSocket: Fake }), i1 = both[Symbol.asyncIterator](), i2 = both[Symbol.asyncIterator](), waits = [i1.next(), i2.next(), i1.next()]; both.close();
  check('L13 … every reader, however many wait', (await Promise.all(waits)).every((x) => x.done === true));
}
{
  Fake.all.length = 0;
  const s = server(() => refuse(422, 'no_market')), shot = new OneShot({ fetch: s.fetch }), loud: unknown[] = [], hear = (e: unknown): void => { loud.push(e); }; process.on('unhandledRejection', hear);
  /** what a loop over it ends with */ const loop = async (w: AsyncIterable<LiveQuote>): Promise<unknown> => { try { for await (const _q of w) { /* read */ } } catch (e) { return e; } return 'closed'; }, mine = new Error('a mistake in my own function');
  const boom = (): never => { throw mine; }, last = { type: 'error', id: 0, error: { code: 'no_market', message: 'x' }, retryAfterMs: null };
  const run = async (o: Parameters<typeof watch>[2], what: object): Promise<unknown> => { const w = watch(shot, P, { ...o, WebSocket: Fake }), l = loop(w); await later(5); const f = Fake.all.at(-1)!; f.fire('message', what); const e = await Promise.race([l, later(1_000).then(() => 'waits for ever')]), after = await thrown(() => w.update({ amount: '5' })); return f.closed && !w.live && after.code === 'closed' && (e === mine ? after.cause === mine : true) ? e : ['not over', e, w.live]; };
  const ends = [await run({ onError: boom }, last), await run({ onQuote: boom }, { type: 'quote', id: 0, n: 1, quote: quote() }), await run({ onStill: boom }, { type: 'still', id: 0, n: 1, blockTime: 5 })];
  check('L14 a mistake in the caller\'s own onError, onQuote or onStill: nothing is thrown into the socket, and the loop ends with that very error', ends.every((e) => e === mine) && loud.length === 0, [ends.map(String), loud.map(String)]);
  const mute = await run({}, last) as OneShotError, plain = await Promise.race([loop(watch(shot, P, { WebSocket: Deaf })), later(1_000).then(() => 'waits for ever')]) as OneShotError;
  check('L15 without onError the last word on a trade ends the loop: nobody else would hear it', mute.code === 'no_market' && plain.code === 'no_market', [String(mute), String(plain)]);
  const w = watch(shot, P, { onError: boom, WebSocket: Fake }); await later(5); const seen = w.closed.then(() => 'closed', (e: unknown) => e); Fake.all.at(-1)!.fire('message', last);
  const heard = (await seen) === mine; await later(5); const quietly = loud.length === 0; const lone = watch(shot, P, { onError: boom, WebSocket: Fake }); await later(5); Fake.all.at(-1)!.fire('message', last); await later(10);
  check('L16 without a loop `closed` tells it; and where nobody looks it is an unhandled rejection, not silence', heard && quietly && loud.length === 1 && loud[0] === mine && !lone.live, [heard, quietly, loud.map(String)]);
  process.off('unhandledRejection', hear);
  const typed = watch(shot, P, { onError: () => undefined, WebSocket: Fake }); await later(5); const f = Fake.all.at(-1)!; for (const odd of ['null', '5', '[]', '{', '{"type":"quote","id":0,"quote":{}}', '{"type":"quote","id":0,"quote":{"side":"buy","amountIn":"1"}}']) f.raw(odd);
  check('L17 a message of another form is no end', typed.live); typed.close();
}
const _t: Track | null = null; void _t;
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);

import { rawAddress } from './address.js';
import { known, names, refuse, trade, walletOf } from './asked.js';
import { unlike, whole } from './fit.js';
import { OneShotError } from './errors.js';
import { Line, Room } from './line.js';
import { balancesOf, buildOf, coinOf, coinsOf, isObject, poolsOf, quoteOf, statsOf, tokenOf, tokensOf, trackOf, unlockOf } from './shape.js';
import { runSwap, runUnlock, runWait, type SwapParams, type UnlockParams, type UnlockResult, type SwapResult, type WaitOptions } from './swap.js';
import { amountText, assetOf, GRAM, GRAM_DECIMALS, isAddress, nameOf, parseUnits, tickerOf, wordOf } from './units.js';
import type { Balances, Build, BuildOptions, CoinPage, Coins, Health, LatestSwaps, Me, Pool, PoolPage, PoolsParams, Quote, QuoteParams, Signed, Stats, Token, TokenPage, TokensParams, Track, Unlock, Venues, VenuesParams } from './types.js';

export const VERSION = '1.1.0';
export const BASE_URL = 'https://api.pepegun.app';

export interface FetchInit { method: string; headers: Record<string, string>; body?: string; signal?: AbortSignal; /** a redirect is not followed, so that a key stays where it was sent: a fetch of your own has to keep to it */ redirect?: 'manual' }
export interface FetchAnswer { status: number; headers: { get(name: string): string | null }; text(): Promise<string>; redirected?: boolean }
export type FetchLike = (url: string, init: FetchInit) => Promise<FetchAnswer>;

/** what the server said of a request's allowance, `at` (ms, this machine's clock): `limit` in a row, `remaining` of them left, all of them again after `reset` seconds */
export interface Limits { limit: number; remaining: number; reset: number; at: number }
export type RequestKind = 'health' | 'catalog' | 'quote' | 'venues' | 'build' | 'track' | 'balances' | 'latest' | 'stats' | 'coins';
export interface ResponseInfo { kind: RequestKind; method: 'GET' | 'POST'; /** as the API describes it, without an address in it: '/v1/wallets/{address}/balances' */ path: string; status: number; ms: number; /** 0 the first time, then 1, 2 … */ attempt: number; requestId: string | null; limits: Limits | null }

export interface OneShotOptions {
  /** `p1s_sk_…` on your server, `p1s_pk_…` in a page */
  apiKey?: string;
  baseUrl?: string;
  /** for one attempt; 10 000 */
  timeoutMs?: number;
  /** how many times a request is asked again after a lost connection, or when the service cannot answer now (503); 2 */
  retries?: number;
  /** the longest wait before that, whatever the server says; 5 000 */
  maxWaitMs?: number;
  /** Many at once wait for each other instead of failing: how long one request may stand in the line of its kind when the key's limit is used up; 30 000. A turn that would come later is not waited for: `rate_limited`,
   *  at once. 0: no waiting */
  patienceMs?: number;
  /** your own fetch: a proxy, a test */
  fetch?: FetchLike;
  /** after every answer, for your own metrics; no key and no wallet in it */
  onResponse?: (r: ResponseInfo) => void;
  /** a secret key in a browser is everybody's key: refused unless you say so here (an extension of your own, Electron) */
  dangerouslyAllowBrowser?: boolean;
}
export interface RequestOptions { signal?: AbortSignal }
const OPTIONS = names<OneShotOptions>({ apiKey: 1, baseUrl: 1, timeoutMs: 1, retries: 1, maxWaitMs: 1, patienceMs: 1, fetch: 1, onResponse: 1, dangerouslyAllowBrowser: 1 });
const BUILD = names<BuildOptions>({ wallet: 1, validForSeconds: 1, accept: 1 }), VENUES = names<VenuesParams>({ from: 1, to: 1, amount: 1, maxMessages: 1 });
/** what the service counts together: the latest swaps are its catalog's; quotes, tables and builds are worked on in the same few places, its small questions in others */
/** open to everybody: asked without the key, and counted by the address they come from */
const OPEN: ReadonlySet<RequestKind> = new Set<RequestKind>(['health', 'stats', 'coins']);
const classOf = (k: RequestKind): RequestKind => (k === 'latest' ? 'catalog' : k), roomOf = (k: RequestKind): string => (k === 'quote' || k === 'venues' || k === 'build' ? 'plans' : OPEN.has(k) ? k : 'small');
/** (never goes back, and does not stand still when somebody sets the computer's clock) */
const clock = (): number => performance.now();

const e = (v: string): string => encodeURIComponent(v);
function query(p: Record<string, string | number | boolean | undefined>): string {
  const l = Object.entries(p).filter(([, v]) => v !== undefined && v !== '').map(([k, v]) => `${k}=${e(String(v))}`);
  return l.length ? `?${l.join('&')}` : '';
}
const pattern = (path: string): string => path.replace(/\?.*$/, '').replace(/^(\/v1\/(?:tokens|wallets)\/)[^/]+/, '$1{address}').replace(/^(\/v1\/coins\/)[^/]+/, '$1{name}');
/** a page, or a worker of one: every browser calls itself Mozilla. (Servers have workers as well, Cloudflare's and Deno's, and those have names of their own) */
const inBrowser = (): boolean => {
  const g = globalThis as { window?: unknown; document?: unknown; WorkerGlobalScope?: unknown; navigator?: { userAgent?: unknown } };
  return (typeof g.window !== 'undefined' && typeof g.document !== 'undefined') || (typeof g.WorkerGlobalScope === 'function' && /^Mozilla\//.test(String(g.navigator?.userAgent ?? '')));
};
/** in whose hands a key would be then */
const elsewhere = (location: string | null): string => { let to = ''; try { const u = new URL(location ?? ''); if (/^https?:$/.test(u.protocol)) to = ` to ${u.origin}`; } catch { /* a path, or nothing */ } return `the address answers with a redirect${to}, and none is followed, so that a key stays where it was sent: look at \`baseUrl\``; };
/** waits, and throws the moment `signal` says stop */
export function pause(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((ok, no) => {
    if (signal?.aborted) { no(stopped()); return; }
    const t = setTimeout(() => { signal?.removeEventListener('abort', off); ok(); }, ms), off = (): void => { clearTimeout(t); no(stopped()); };
    signal?.addEventListener('abort', off, { once: true });
  });
}
export const stopped = (details?: Record<string, unknown>): OneShotError => new OneShotError({ code: 'aborted', message: 'stopped by the caller', details });

/**
 * The 1Shot API.
 *
 *     const shot = new OneShot({ apiKey: process.env.ONESHOT_KEY });
 *     const coin = await shot.find('NOT');
 *     const quote = await shot.quote({ from: GRAM, to: coin.address, amount: parseGram('10') });
 *     const result = await shot.swap({ from: GRAM, to: coin.address, amount: parseGram('10'), wallet, sign });
 *
 * Every method may be called at any time and from many places at once; asking again is always safe, nothing here moves a coin without the wallet's signature.
 */
export class OneShot {
  /** the allowance as the last answer of each kind told it */
  readonly limits: Partial<Record<RequestKind, Limits>> = {};
  readonly #key: string | undefined;
  readonly #base: string;
  readonly #o: Required<Pick<OneShotOptions, 'timeoutMs' | 'retries' | 'maxWaitMs' | 'patienceMs'>> & Pick<OneShotOptions, 'onResponse'>;
  readonly #fetch: FetchLike;
  readonly #decimals = new Map<string, number>();
  readonly #lines = new Map<string, Line>();
  readonly #rooms = new Map<string, Room>();

  constructor(o: OneShotOptions = {}) {
    known('new OneShot()', o, OPTIONS);
    if (o.apiKey?.startsWith('p1s_sk_') && inBrowser() && !o.dangerouslyAllowBrowser) {
      throw new OneShotError({ code: 'unsafe_key', message: 'a secret key (p1s_sk_…) in a browser is everybody\'s key: use a publishable one (p1s_pk_…), or call from your server' });
    }
    const f = o.fetch ?? (globalThis as { fetch?: FetchLike }).fetch;
    if (!f) throw new Error('no fetch here: Node 18 or newer, or pass your own `fetch`');
    this.#key = o.apiKey;
    this.#base = (o.baseUrl ?? BASE_URL).replace(/\/+$/, '');
    this.#fetch = o.fetch ?? ((url, init) => f(url, init)); // (a browser's fetch wants to be called on the window)
    this.#o = { timeoutMs: o.timeoutMs ?? 10_000, retries: Math.max(0, o.retries ?? 2), maxWaitMs: o.maxWaitMs ?? 5_000, patienceMs: o.patienceMs ?? 30_000, onResponse: o.onResponse };
  }

  health(o?: RequestOptions): Promise<Health> { return this.#ask('health', 'GET', '/v1/health', undefined, o); }

  /** coins with a market, the deepest first; `search` takes a ticker, a name, an address or a link with one */
  tokens(p: TokensParams = {}, o?: RequestOptions): Promise<TokenPage> { return this.#ask('catalog', 'GET', `/v1/tokens${query({ search: p.search, limit: p.limit, cursor: p.cursor })}`, undefined, o, tokensOf); }
  /** all of them, page after page: `for await (const t of shot.allTokens({ search: 'pepe' }))` */
  async *allTokens(p: Omit<TokensParams, 'cursor'> = {}, o?: RequestOptions): AsyncGenerator<Token, void, undefined> {
    for (let cursor: string | undefined; ;) { const x = await this.tokens({ limit: 100, ...p, cursor }, o); yield* x.tokens; if (!x.nextCursor) return; cursor = x.nextCursor; }
  }
  token(address: string, o?: RequestOptions): Promise<Token> { return this.#ask('catalog', 'GET', `/v1/tokens/${e(address)}`, undefined, o, tokenOf); }
  /**
   * The coins at these addresses: a wallet's coins with their prices in one question (`worthGram` says what a balance is worth). Find each by its `address`: they come in the service's own order, and one that is not among them has
   * no market that a swap could use.
   * As many as you like: they are asked by the hundred. No addresses, no coins.
   */
  async tokensByAddress(addresses: readonly string[], o?: RequestOptions): Promise<TokenPage> {
    const all: TokenPage = { tokens: [], nextCursor: null, gramUsd: null };
    for (let i = 0; i < addresses.length; i += 100) { const x = await this.#ask('catalog', 'GET', `/v1/tokens${query({ addresses: addresses.slice(i, i + 100).join(',') })}`, undefined, o, tokensOf); all.tokens.push(...x.tokens); all.gramUsd = x.gramUsd; }
    return all;
  }
  /**
   * The one coin a person means: with exactly this ticker (any case, '₮' = 'T'), the deepest of them; or the one at this address. Nobody has it: 'unknown_token', with the close ones in `details.close`.
   * 'GRAM' and 'TON' are the network's own coin, `address` 'native', and never a token that calls itself so. Show the address all the same: anybody may give a coin any ticker (`symbolCount`, `imitates`).
   */
  async find(text: string, o?: RequestOptions): Promise<Token> {
    const t = String(text).trim(), none = (close: string[]): OneShotError => new OneShotError({ code: 'unknown_token', message: `there is no token ${wordOf(t)}${close.length ? `; close ones: ${close.map((s) => nameOf({ symbol: s })).join(', ')}` : ''}`, details: { text: t, close } });
    if (assetOf(t) === GRAM) return { address: GRAM, friendly: GRAM, symbol: 'GRAM', name: 'GRAM', decimals: GRAM_DECIMALS, gramLiquidityNano: '0', poolCount: 0, check: { verdict: 'ok', buyTaxBps: 0, sellTaxBps: 0 }, priceGram: 1, supply: null, image: null, symbolRank: 1, symbolCount: 1, imitates: null, flags: { mintable: null, adminRevoked: null, walletStandard: null } };
    if (/^[$\s]*$/.test(t)) refuse('text', 'which coin? A ticker or an address');
    if (isAddress(t)) return this.token(t, o).catch((x: unknown) => { throw x instanceof OneShotError && x.code === 'not_found' ? none([]) : x; });
    const l = (await this.tokens({ search: t.replace(/^\$/, ''), limit: 20 }, o)).tokens, hit = l.find((x) => tickerOf(x.symbol) === tickerOf(t));
    if (!hit) throw none([...new Set(l.map((x) => x.symbol).filter((x): x is string => !!x))].slice(0, 5));
    return hit;
  }

  /** pools with their reserves and fees, the deepest first (with a key only) */
  pools(p: PoolsParams = {}, o?: RequestOptions): Promise<PoolPage> { return this.#ask('catalog', 'GET', `/v1/pools${query({ token: p.token, dex: p.dex, limit: p.limit, cursor: p.cursor })}`, undefined, o, poolsOf); }
  async *allPools(p: Omit<PoolsParams, 'cursor'> = {}, o?: RequestOptions): AsyncGenerator<Pool, void, undefined> {
    for (let cursor: string | undefined; ;) { const x = await this.pools({ limit: 100, ...p, cursor }, o); yield* x.pools; if (!x.nextCursor) return; cursor = x.nextCursor; }
  }

  /** the best route for this very amount, over all exchanges at once. With `wallet` it can be built from for about half a minute */
  async quote(asked: QuoteParams, o?: RequestOptions): Promise<Quote> {
    const p = trade('quote()', asked), q = await this.#ask('quote', 'GET', `/v1/quote${query({ from: p.from, to: p.to, amount: p.amount, slippageBps: p.slippageBps, wallet: p.wallet, exclude: p.exclude?.join(','), direct: p.direct ? true : undefined, maxMessages: p.maxMessages })}`, undefined, o, quoteOf);
    const other = unlike(q, p);
    if (other) throw new OneShotError({ code: 'bad_response', status: 200, message: `the quote is not the one asked for: ${other}`, details: { quote: q } });
    return q;
  }
  /** what each exchange's best single pool gives for the same trade, beside the route */
  async venues(p: VenuesParams, o?: RequestOptions): Promise<Venues> { known('venues()', p, VENUES); return this.#ask('venues', 'GET', `/v1/venues${query({ from: assetOf(p.from), to: assetOf(p.to), amount: amountText(p.amount), maxMessages: p.maxMessages })}`, undefined, o); }

  /** the transaction for a quote: `transaction` is what TonConnect's `sendTransaction` takes. It never promises less than the quote did */
  async build(quote: Quote | string, p: BuildOptions = {}, o?: RequestOptions): Promise<Build> {
    known('build()', p, BUILD);
    if (quote === null || quote === undefined || (typeof quote !== 'string' && quote.quoteId && !(whole(quote.amountIn) && whole(quote.minAmountOut)))) refuse('quote', 'a build of which quote? One that `quote()` gave, or its `quoteId`');
    const quoteId = typeof quote === 'string' ? quote : quote.quoteId, wallet = p.wallet ?? (typeof quote === 'string' ? undefined : quote.wallet ?? undefined);
    if (!quoteId) throw new OneShotError({ code: 'not_buildable', message: typeof quote !== 'string' && quote.wallet ? 'this coin is only shown yet: its trades are not built here' : 'this quote was made without `wallet`, for showing alone: ask again with it', details: { warnings: typeof quote === 'string' ? [] : quote.warnings } });
    const b = await this.#ask('build', 'POST', '/v1/swap/build', { quoteId, wallet: walletOf(wallet), ...(p.validForSeconds !== undefined ? { validForSeconds: p.validForSeconds } : {}), ...(p.accept?.length ? { accept: [...p.accept] } : {}) }, o, buildOf);
    const other = rawAddress(b.wallet.address) !== rawAddress(wallet) ? 'another wallet' : !whole(b.amountIn) || !whole(b.minAmountOut) ? 'an amount that is no whole number' : typeof quote === 'string' ? '' : b.side !== quote.side || b.amountIn !== quote.amountIn ? 'another trade' : BigInt(b.minAmountOut) < BigInt(quote.minAmountOut) ? 'less is promised' : '';
    if (other) throw new OneShotError({ code: 'bad_response', status: 200, message: `the build is not the quote's: ${other}` });
    return b;
  }

  /** what became of a swap, as the chain tells it now. `signed`: what the wallet gave back, if it did */
  async track(swap: Build | string, signed: Signed = {}, o?: RequestOptions): Promise<Track> {
    const trackId = typeof swap === 'string' ? swap : swap.trackId;
    return this.#ask('track', 'POST', '/v1/swap/track', { trackId, ...(signed.boc ? { externalBoc: signed.boc } : signed.hash ? { messageHash: signed.hash } : {}) }, o, trackOf);
  }
  /** asks until the end: `await shot.wait(build, { boc })`. Also for a swap signed before your program was started anew: `shot.wait(trackId)` */
  wait(swap: Build | string, o: WaitOptions = {}): Promise<Track> { return runWait(this, swap, o); }

  /** the whole way: quote, your confirmation, build, a check of every message against the chain, the wallet's signature, the end. See SwapParams */
  swap(p: SwapParams): Promise<SwapResult> { return runSwap(this, p); }

  /** Coins bought on Blum's launchpad are locked in the wallet that bought them: a sale of them answers `wallet_locked` until their owner has said once that they may leave it. This is that one word, the whole way:
   *  asked for, checked against the chain, signed, followed to its end. null: nothing was locked */
  unlock(p: UnlockParams): Promise<UnlockResult | null> { return runUnlock(this, p); }
  /** … and only the transaction for it */
  async unlockTransaction(wallet: string, token: string, o?: RequestOptions): Promise<Unlock> { return this.#ask('build', 'POST', '/v1/swap/unlock', { wallet: walletOf(wallet), token }, o, unlockOf); }

  /** about your own key: how often it may ask, which fees its swaps carry, how much it asked today */
  me(o?: RequestOptions): Promise<Me> { return this.#ask('catalog', 'GET', '/v1/me', undefined, o); }

  /** up to five balances of a wallet, read from the chain now */
  async balances(wallet: string, assets: readonly string[], o?: RequestOptions): Promise<Balances> {
    const b = await this.#ask('balances', 'GET', `/v1/wallets/${e(walletOf(wallet))}/balances?assets=${[...new Set(assets.map(assetOf))].map(e).join(',')}`, undefined, o, balancesOf);
    if (!(GRAM in b)) return b;
    const { [GRAM]: gram, ...rest } = b; // (GRAM under the very words it was asked with)
    return { ...rest, ...Object.fromEntries(assets.filter((a) => assetOf(a) === GRAM).map((a) => [a, gram!])) };
  }
  /** a few of the latest swaps, rounded, without a wallet or a transaction */
  latestSwaps(o?: RequestOptions): Promise<LatestSwaps> { return this.#ask('latest', 'GET', '/v1/swaps/latest', undefined, o); }

  /** how much people trade through PepeGun: by day, by exchange, by the way of trading (what pepegun.app/stats shows). Needs no key */
  stats(o?: RequestOptions): Promise<Stats> { return this.#ask('stats', 'GET', '/v1/stats', undefined, o, statsOf); }
  /** every coin with a page of its own on pepegun.app, the deepest first. Needs no key */
  coins(o?: RequestOptions): Promise<Coins> { return this.#ask('coins', 'GET', '/v1/coins', undefined, o, coinsOf); }
  /** What stands on the page of a coin: its price, its highest, a chart, its pools, its links. By its name there (`pepegun.app/token/{name}`) or by its address; a coin without a page is `not_found`. Needs no key */
  async coin(name: string, o?: RequestOptions): Promise<CoinPage> {
    if (typeof name !== 'string' || !name.trim()) refuse('name', 'which coin? Its name on pepegun.app, or its address');
    return this.#ask('coins', 'GET', `/v1/coins/${e(name.trim())}`, undefined, o, coinOf);
  }

  /** how many decimals a coin has; asked once */
  async decimals(asset: string, o?: RequestOptions): Promise<number> {
    if (assetOf(asset) === GRAM) return GRAM_DECIMALS;
    const known = this.#decimals.get(asset);
    if (known !== undefined) return known;
    const d = (await this.token(asset, o)).decimals;
    if (d === null || d === undefined) throw new OneShotError({ code: 'not_found', message: 'nobody knows how many decimals this coin has: name the amount in its smallest unit', details: { asset } });
    this.#decimals.set(asset, d);
    return d;
  }
  /** '12.5' of a coin in its smallest unit: `await shot.amount(coin, '12.5')` */
  async amount(asset: string, text: string, o?: RequestOptions): Promise<string> { return parseUnits(text, await this.decimals(asset, o)); }

  /** (a key must not end up in a log by accident) */
  toJSON(): Record<string, unknown> { return { baseUrl: this.#base, key: this.#key ? `${this.#key.slice(0, 7)}…` : null }; }

  /** the stream's opening (stream.ts): where, and with what */
  openStream(): { url: string; headers: Record<string, string> } { return { url: `${this.#base.replace(/^http/, 'ws')}/v1/stream`, headers: this.#key ? { authorization: `Bearer ${this.#key}` } : {} }; }

  /** `read`: what of the answer has to be there, and as what (shape.ts); a word of it: what is not */
  async #ask<T>(kind: RequestKind, method: 'GET' | 'POST', path: string, body: unknown, o?: RequestOptions, read?: (x: T) => T | string): Promise<T> {
    const headers: Record<string, string> = { accept: 'application/json' };
    if (this.#key && !OPEN.has(kind)) headers.authorization = `Bearer ${this.#key}`;
    if (body !== undefined) headers['content-type'] = 'application/json';
    if (!inBrowser()) headers['user-agent'] = `pepegun-1shot-js/${VERSION}`;
    const text = body === undefined ? undefined : JSON.stringify(body), line = this.#line(kind), since = clock(), me = line.join();
    let failed = 0, refusal: OneShotError | null = null;
    try {
      for (let attempt = 0; ; attempt++) {
        const n = await this.#turn(line, me, since, refusal, o?.signal);
        try { return await this.#once<T>(kind, method, path, headers, text, attempt, line, n, o?.signal, read); }
        catch (x) {
          if (!(x instanceof OneShotError)) throw x; // (a mistake in the caller's own `onResponse`)
          const err = x, busy = err.code === 'unavailable' && err.reason === 'busy';
          if (err.code === 'rate_limited' || busy) { // (too many: the line waits, and this one goes first when it moves again)
            line.refused(clock(), (err.retryAfter ?? 1) * 1_000);
            if (busy) line.room.busy(clock());
            refusal = err;
          } else {
            if (!err.retryable || failed >= this.#o.retries) throw err;
            await pause(Math.min(err.retryAfter !== null ? err.retryAfter * 1_000 : 300 * 2 ** failed, this.#o.maxWaitMs), o?.signal);
            failed++;
          }
          line.rejoin(me);
        }
      }
    } finally { line.leave(me); }
  }
  /** the line for requests of this kind, and the room it shares with others */
  #line(kind: RequestKind): Line {
    const k = classOf(kind), r = roomOf(k);
    let line = this.#lines.get(k), room = this.#rooms.get(r);
    if (!room) this.#rooms.set(r, (room = new Room()));
    if (!line) this.#lines.set(k, (line = new Line(room)));
    return line;
  }
  /** waits until it is its turn. One that would come later than its patience lasts is told so now */
  async #turn(line: Line, me: number, since: number, refusal: OneShotError | null, signal?: AbortSignal): Promise<number> {
    for (;;) {
      if (signal?.aborted) throw stopped();
      const now = clock(), n = line.go(me, now);
      if (n !== null) return n;
      const due = line.due(me, now);
      if (now + due - since > this.#o.patienceMs) throw refusal ?? new OneShotError({ code: 'rate_limited', message: `too many requests at once for this key: the turn of this one would come in ${Math.ceil(due / 1_000)} s`, retryAfter: Math.max(1, Math.ceil(due / 1_000)) });
      await pause(Math.max(due, line.tick(me)), signal);
    }
  }
  async #once<T>(kind: RequestKind, method: 'GET' | 'POST', path: string, headers: Record<string, string>, body: string | undefined, attempt: number, line: Line, n: number, signal?: AbortSignal, read?: (x: T) => T | string): Promise<T> {
    const ac = new AbortController(), t0 = Date.now(), stop = (): void => ac.abort(), t = setTimeout(stop, this.#o.timeoutMs);
    signal?.addEventListener('abort', stop, { once: true });
    let r: FetchAnswer, text: string;
    try { r = await this.#fetch(this.#base + path, { method, headers, ...(body !== undefined ? { body } : {}), signal: ac.signal, redirect: 'manual' }); text = await r.text(); }
    catch (cause) {
      if (signal?.aborted) throw stopped();
      this.#o.onResponse?.({ kind, method, path: pattern(path), status: 0, ms: Date.now() - t0, attempt, requestId: null, limits: null });
      throw new OneShotError({ code: 'network_error', message: ac.signal.aborted ? `no answer within ${this.#o.timeoutMs} ms` : 'no connection', cause });
    } finally { clearTimeout(t); signal?.removeEventListener('abort', stop); line.back(n); }
    const h = (n: string): string | null => r.headers.get(n), num = (n: string): number | null => { const v = h(n); return v !== null && /^\d+$/.test(v) ? Number(v) : null; };
    const requestId = h('x-request-id'), [limit, remaining, reset] = [num('ratelimit-limit'), num('ratelimit-remaining'), num('ratelimit-reset')], limits = limit !== null && remaining !== null && reset !== null ? { limit, remaining, reset, at: Date.now() } : null;
    if (limits) { this.limits[kind] = limits; line.hear(n, limits, clock()); }
    this.#o.onResponse?.({ kind, method, path: pattern(path), status: r.status, ms: Date.now() - t0, attempt, requestId, limits });
    // (a browser tells of a redirect with the status 0 and nothing else)
    if (r.redirected || r.status === 0 || (r.status >= 300 && r.status < 400)) throw new OneShotError({ code: 'bad_response', status: r.status, message: elsewhere(h('location')), requestId });
    let json: unknown;
    try { json = JSON.parse(text); } catch { json = undefined; }
    if (r.status >= 200 && r.status < 300) {
      const got = isObject(json) ? (read ? read(json as T) : (json as T)) : '';
      if (typeof got === 'string') throw new OneShotError({ code: 'bad_response', status: r.status, message: `an answer that is not the API's${got ? `: ${got}` : ''}`, requestId });
      return got;
    }
    const x = (json as { error?: Record<string, unknown> } | undefined)?.error, retryAfter = num('retry-after');
    if (typeof x?.code !== 'string') throw new OneShotError({ code: r.status === 429 ? 'rate_limited' : r.status >= 502 && r.status <= 504 ? 'unavailable' : 'bad_response', status: r.status, message: `HTTP ${r.status}, and not from the API itself`, requestId, retryAfter });
    throw new OneShotError({ code: x.code, status: r.status, message: typeof x.message === 'string' ? x.message : x.code, details: isObject(x.details) ? x.details : null, requestId: typeof x.requestId === 'string' ? x.requestId : requestId, retryAfter });
  }
}
